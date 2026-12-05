package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
)

// copyPlan copies a corpus plan into dir under the name name and returns the
// bytes written.
func copyPlan(t *testing.T, rel, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(testcorpus.Path(t, rel))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRegistryCompanion(t *testing.T) {
	src := testcorpus.Path(t, "lab/panel1/long_statement.sqlplan")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	orig, err := textout.LoadBytes(src, data, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/long_statement.sqlplan", dir, "long_statement.sqlplan")
	full := orig.Statements[0].Text + ", 99999)"
	if err := os.WriteFile(filepath.Join(dir, "long_statement.sql"), []byte(full+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry("")
	got, err := r.AddFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(r.List()) != 1 {
		t.Fatalf("AddFolder gave %d entries, List %d, want 1 and 1", len(got), len(r.List()))
	}
	e := got[0]
	if e.Err != "" || e.Plan == nil {
		t.Fatalf("entry: Err %q, Plan %v", e.Err, e.Plan)
	}
	if ts := e.Plan.Statements[0].TextSource; ts != "companion" {
		t.Errorf("TextSource %q, want companion", ts)
	}
	if len(e.Companion) == 0 {
		t.Error("entry holds no companion bytes")
	}
}

func TestRegistryKeepsBrokenEntry(t *testing.T) {
	dir := t.TempDir()
	data := copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a_good.sqlplan")
	if err := os.WriteFile(filepath.Join(dir, "b_broken.sqlplan"), data[:1000], 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry("")
	got, err := r.AddFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d entries, want 2", len(got))
	}
	good, broken := got[0], got[1]
	if good.Name != "a_good.sqlplan" || broken.Name != "b_broken.sqlplan" {
		t.Fatalf("names %q, %q, want a_good.sqlplan, b_broken.sqlplan", good.Name, broken.Name)
	}
	if good.Plan == nil || good.Err != "" {
		t.Errorf("good entry: Plan %v, Err %q", good.Plan, good.Err)
	}
	if broken.Err == "" || broken.Plan != nil {
		t.Errorf("broken entry: Err %q, Plan %v", broken.Err, broken.Plan)
	}
}

func TestRegistrySamePathOnce(t *testing.T) {
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "p.sqlplan")
	path := filepath.Join(dir, "p.sqlplan")
	r := NewRegistry("")
	e1, err := r.AddFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e2, err := r.AddFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if e1.ID != e2.ID {
		t.Errorf("IDs %q and %q, want the same", e1.ID, e2.ID)
	}
	if n := len(r.List()); n != 1 {
		t.Errorf("List has %d entries, want 1", n)
	}
}

func TestRegistryCap(t *testing.T) {
	dir := t.TempDir()
	data := copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "b.sqlplan")
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "c.sqlplan")
	old := MaxHeldBytes
	MaxHeldBytes = int64(2*len(data) + len(data)/2)
	t.Cleanup(func() { MaxHeldBytes = old })

	r := NewRegistry("")
	got, err := r.AddFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("%d entries, want 3", len(got))
	}
	for i, want := range []struct {
		name      string
		notLoaded bool
	}{{"a.sqlplan", false}, {"b.sqlplan", false}, {"c.sqlplan", true}} {
		e := got[i]
		if e.Name != want.name || e.NotLoaded != want.notLoaded {
			t.Errorf("entry %d: %q NotLoaded %v, want %q NotLoaded %v", i, e.Name, e.NotLoaded, want.name, want.notLoaded)
		}
		if !want.notLoaded && e.Plan == nil {
			t.Errorf("entry %d (%s): not parsed", i, e.Name)
		}
		if want.notLoaded && (e.Plan != nil || e.Raw != nil) {
			t.Errorf("entry %d (%s): NotLoaded but holds a plan or bytes", i, e.Name)
		}
	}
	_, err = r.AddUpload("upload.sqlplan", data, nil)
	if err == nil {
		t.Fatal("AddUpload beyond the cap: no error")
	}
	if !strings.Contains(err.Error(), "a.sqlplan") || !strings.Contains(err.Error(), "b.sqlplan") {
		t.Errorf("error %q does not name the plans to close", err)
	}
	if n := len(r.List()); n != 3 {
		t.Errorf("List has %d entries after the refused upload, want 3", n)
	}
}

func TestRegistryPostgresBefore11(t *testing.T) {
	pg := filepath.Join(testcorpus.Dir(t), "..", "postgres", "lab", "pg_loops.json")
	r := NewRegistry("")
	e, err := r.AddFile(pg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.Err, "1.1") {
		t.Errorf("Err %q, want a mention of version 1.1", e.Err)
	}
	if e.Plan != nil {
		t.Error("a PostgreSQL entry has a plan before 1.1")
	}
	if n := len(r.List()); n != 1 {
		t.Errorf("List has %d entries, want 1", n)
	}
}

func TestSubscribeSignals(t *testing.T) {
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "p.sqlplan")
	r := NewRegistry("")
	e, err := r.AddFile(filepath.Join(dir, "p.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}

	// Subscribers come and go on other goroutines while the registry
	// changes; go test -race checks the locking.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, cancel := r.Subscribe()
			r.List()
			cancel()
			cancel()
		}()
	}

	ch, cancel := r.Subscribe()
	defer cancel()
	if !r.Remove(e.ID) {
		t.Fatal("Remove returned false")
	}
	wg.Wait()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("no signal after Remove")
	}
	if r.Remove(e.ID) {
		t.Error("a second Remove of the same ID returned true")
	}
}

// A file deleted from disk keeps the plan held in memory: Reload refuses
// while the file is missing, and the entry keeps its plan and its mark.
func TestReloadKeepsPlanOfMissingFile(t *testing.T) {
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "gone.sqlplan")
	p := filepath.Join(dir, "gone.sqlplan")
	r := NewRegistry("")
	e, err := r.AddFile(p)
	if err != nil || e.Plan == nil {
		t.Fatalf("AddFile: %v, plan %v", err, e.Plan)
	}
	r.MarkChanged(p)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	r.MarkMissing(p)
	err = r.Reload(e.ID)
	if !errors.Is(err, ErrFileMissing) {
		t.Fatalf("Reload of a missing file: %v, want ErrFileMissing", err)
	}
	got, _ := r.Get(e.ID)
	if got.Plan == nil || got.Err != "" || !got.Missing {
		t.Errorf("after the refused reload: plan %v, Err %q, Missing %v; want the plan kept, no error, still missing", got.Plan != nil, got.Err, got.Missing)
	}
}

// An entry's error names the file by its base name: the list shows the
// name already, and the path is in the entry's title.
func TestEntryErrorWithoutPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.sqlplan"), []byte("<ShowPlanXML"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry("")
	broken, _ := r.AddFile(filepath.Join(dir, "broken.sqlplan"))
	absent, _ := r.AddFile(filepath.Join(dir, "absent.sqlplan"))
	for _, e := range []*Entry{broken, absent} {
		if e.Err == "" {
			t.Errorf("%s: no error", e.Name)
			continue
		}
		if strings.Contains(e.Err, dir) {
			t.Errorf("%s: error %q repeats the folder %s", e.Name, e.Err, dir)
		}
	}
}
