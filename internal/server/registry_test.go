package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/probe"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// TestMain makes the test binary the child process of probe.Check, for the
// tests that set textout.Admit: the child runs this package's Extra.
func TestMain(m *testing.M) {
	probe.ChildMain()
	os.Exit(m.Run())
}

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
	r := newFolderRegistry(t)
	got, _, err := r.AddFolder(dir)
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
	r := newFolderRegistry(t)
	got, _, err := r.AddFolder(dir)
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

	r := newFolderRegistry(t)
	got, _, err := r.AddFolder(dir)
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

// tinyPlan is a 72-byte showplan with no statement: it parses fast, so a
// held set of tens of thousands of them stays small and cheap to build.
const tinyPlan = "<ShowPlanXML><BatchSequence><Batch/></BatchSequence></ShowPlanXML>      "

// setMaxEntries sets MaxEntries for the test and restores it afterwards.
func setMaxEntries(t *testing.T, n int) {
	t.Helper()
	old := MaxEntries
	MaxEntries = n
	t.Cleanup(func() { MaxEntries = old })
}

// walkHeld is the held byte total of r computed afresh from its entries.
func walkHeld(r *Registry) int64 {
	var total int64
	for _, e := range r.byID {
		total += e.held()
	}
	return total
}

// TestHarmHeldTotalsLinear: adding a folder to a registry that already holds
// 60,000 entries costs about what it costs on an empty one, and the running
// total of held bytes matches a fresh walk after a removal and a reload.
func TestHarmHeldTotalsLinear(t *testing.T) {
	if len(tinyPlan) != 72 {
		t.Fatalf("tinyPlan is %d bytes, want 72", len(tinyPlan))
	}
	setMaxEntries(t, 100_000)
	dir := t.TempDir()
	for i := range 200 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%03d.sqlplan", i)), []byte(tinyPlan), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	addFolder := func(r *Registry) time.Duration {
		start := time.Now()
		got, skipped, err := r.AddFolder(dir)
		took := time.Since(start)
		if err != nil || len(got) != 200 || skipped != 0 {
			t.Fatalf("AddFolder: %d entries, %d skipped, %v; want 200, 0, nil", len(got), skipped, err)
		}
		return took
	}
	base := addFolder(newFolderRegistry(t))

	full := newFolderRegistry(t)
	for range 60_000 {
		if _, err := full.AddUpload("u.sqlplan", []byte(tinyPlan), nil); err != nil {
			t.Fatal(err)
		}
	}
	took := addFolder(full)
	t.Logf("AddFolder of 200 plans: %v on an empty registry, %v beside 60,000 entries", base, took)
	if took > 3*base {
		t.Errorf("AddFolder beside 60,000 entries took %v, over 3 times the %v on an empty registry", took, base)
	}

	l := full.List()
	if !full.Remove(l[0].ID) {
		t.Fatal("Remove: unknown ID")
	}
	if err := full.Reload(l[len(l)-1].ID); err != nil {
		t.Fatal(err)
	}
	if err := full.Reload(l[1].ID); err != nil {
		t.Fatal(err)
	}
	full.mu.Lock()
	running, walked := full.heldBytes, walkHeld(full)
	full.mu.Unlock()
	if running != walked {
		t.Errorf("running total %d bytes, a fresh walk gives %d", running, walked)
	}
	if want := int64(60_000-1+200) * 72; walked != want {
		t.Errorf("held %d bytes, want %d", walked, want)
	}
}

// TestHarmUploadsLinear: an upload costs the same whatever the number of
// entries already held.
func TestHarmUploadsLinear(t *testing.T) {
	setMaxEntries(t, 100_000)
	r := NewRegistry("")
	var first, last time.Duration
	for i := range 20_000 {
		start := time.Now()
		if _, err := r.AddUpload("u.sqlplan", []byte(tinyPlan), nil); err != nil {
			t.Fatal(err)
		}
		d := time.Since(start)
		switch {
		case i < 1_000:
			first += d
		case i >= 19_000:
			last += d
		}
	}
	t.Logf("first 1,000 uploads %v, last 1,000 %v", first, last)
	if last > 3*first {
		t.Errorf("last 1,000 uploads took %v, over 3 times the first 1,000 (%v)", last, first)
	}
}

// TestHarmParseSerialized: whatever the route, one plan is read and parsed
// at a time.
func TestHarmParseSerialized(t *testing.T) {
	data, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "f.sqlplan")
	r := newFolderRegistry(t)
	got, _, err := r.AddFolder(dir)
	if err != nil || len(got) != 1 {
		t.Fatalf("AddFolder: %d entries, %v", len(got), err)
	}
	folderEntry := got[0]
	up, err := r.AddUpload("u.sqlplan", data, nil)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var holders, maxHolders, loads, maxLoads, hookCalls, loadCalls int
	enter := func(cur, top, calls *int) {
		mu.Lock()
		*cur++
		*calls++
		*top = max(*top, *cur)
		mu.Unlock()
	}
	leave := func(cur *int) {
		mu.Lock()
		*cur--
		mu.Unlock()
	}
	oldHook, oldLoad := loadHook, loadBytes
	t.Cleanup(func() { loadHook, loadBytes = oldHook, oldLoad })
	loadHook = func() {
		enter(&holders, &maxHolders, &hookCalls)
		time.Sleep(50 * time.Millisecond)
		leave(&holders)
	}
	loadBytes = func(name string, data, companion []byte, engine plan.Engine) (*plan.Plan, error) {
		enter(&loads, &maxLoads, &loadCalls)
		defer leave(&loads)
		time.Sleep(50 * time.Millisecond)
		return oldLoad(name, data, companion, engine)
	}

	calls := []func() error{
		func() error { _, err := r.AddUpload("a.sqlplan", data, nil); return err },
		func() error { return r.Reload(up.ID) },
		func() error { return r.Reload(folderEntry.ID) },
		func() error { _, err := r.AddUpload("b.sqlplan", data, nil); return err },
		func() error { return r.Reload(up.ID) },
	}
	var wg sync.WaitGroup
	errs := make([]error, len(calls))
	for i, f := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = f()
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("call %d: %v", i, err)
		}
	}
	if hookCalls < len(calls) || loadCalls < len(calls) {
		t.Fatalf("%d semaphore holds and %d loads, want at least %d of each", hookCalls, loadCalls, len(calls))
	}
	if maxHolders != 1 || maxLoads != 1 {
		t.Errorf("at most %d holders of the semaphore and %d loads at once, want 1 and 1", maxHolders, maxLoads)
	}
}

// TestHarmEntriesCap: the registry lists at most MaxEntries entries; a
// folder past it is cut and the rest counted, an upload or a file past it
// is refused naming the cap, and the watcher adds nothing past it.
func TestHarmEntriesCap(t *testing.T) {
	setMaxEntries(t, 5)
	dir := t.TempDir()
	for i := range 7 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%d.sqlplan", i)), []byte(tinyPlan), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := newFolderRegistry(t)
	got, skipped, err := r.AddFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || skipped != 2 || len(r.List()) != 5 {
		t.Fatalf("AddFolder: %d entries, %d skipped, %d listed; want 5, 2, 5", len(got), skipped, len(r.List()))
	}
	for i, e := range got {
		if want := fmt.Sprintf("p%d.sqlplan", i); e.Name != want {
			t.Errorf("entry %d is %s, want %s", i, e.Name, want)
		}
	}
	_, err = r.AddUpload("u.sqlplan", []byte(tinyPlan), nil)
	if err == nil || !strings.Contains(err.Error(), "5-entry cap") {
		t.Errorf("AddUpload past the cap: %v, want an error naming the 5-entry cap", err)
	}
	other := filepath.Join(t.TempDir(), "x.sqlplan")
	if err := os.WriteFile(other, []byte(tinyPlan), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AddFile(other); err == nil || !strings.Contains(err.Error(), "5-entry cap") {
		t.Errorf("AddFile past the cap: %v, want an error naming the 5-entry cap", err)
	}
	w := NewWatcher(r, dir)
	w.Poll()
	w.Poll()
	w.Poll()
	if n := len(r.List()); n != 5 {
		t.Errorf("after the watcher's passes: %d entries, want 5", n)
	}
}

// TestHarmUploadRouteCompanionLimit: the upload route reads a .sql part
// through the 16 MiB companion limit, not the plan's 64 MiB.
func TestHarmUploadRouteCompanionLimit(t *testing.T) {
	ts := newTestServer(t)
	const boundary = "spa-test-boundary"
	head := "--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"big.sql\"\r\n" +
		"Content-Type: application/octet-stream\r\n\r\n"
	tail := "\r\n--" + boundary + "--\r\n"
	body := io.MultiReader(strings.NewReader(head), io.LimitReader(zeros{}, sqlserver.MaxCompanionBytes+1), strings.NewReader(tail))
	req := httptest.NewRequest("POST", "/api/v1/plans", body)
	req.Host = ts.host
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.Header.Set("X-Spa-Token", ts.token)
	rec := httptest.NewRecorder()
	ts.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "16 MiB") {
		t.Errorf("a .sql part of 16 MiB + 1: status %d, %q; want 413 naming 16 MiB", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
}

// newFolderRegistry returns an empty registry whose folder roots are
// closed when the test ends, before its temporary folders are removed.
func newFolderRegistry(t *testing.T) *Registry {
	t.Helper()
	r := NewRegistry("")
	t.Cleanup(func() { r.Close() })
	return r
}

// symlink makes newname a link to oldname, skipping the test on Windows
// when links need a privilege the account lacks.
func symlink(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

// secretPlan writes to path a valid plan whose statement text holds
// SECRET.
func secretPlan(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.Replace(string(data), `StatementText="`, `StatementText="SECRET `, 1))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// holdsSecret reports whether an entry of r holds SECRET in its bytes, its
// companion or its statement texts.
func holdsSecret(r *Registry) bool {
	for _, e := range r.List() {
		if strings.Contains(string(e.Raw), "SECRET") || strings.Contains(string(e.Companion), "SECRET") {
			return true
		}
		if e.Plan != nil {
			if strings.Contains(e.Plan.CompanionText, "SECRET") {
				return true
			}
			for _, st := range e.Plan.Statements {
				if strings.Contains(st.Text, "SECRET") {
					return true
				}
			}
		}
	}
	return false
}

// TestHarmFolderListingCap: a folder of more than MaxFolderEntries entries
// is refused.
func TestHarmFolderListingCap(t *testing.T) {
	old := textout.MaxFolderEntries
	textout.MaxFolderEntries = 10
	t.Cleanup(func() { textout.MaxFolderEntries = old })
	dir := t.TempDir()
	for i := range 11 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%02d.txt", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := newFolderRegistry(t).AddFolder(dir)
	if err == nil || !strings.Contains(err.Error(), "folder holds more than 10 entries, refused") {
		t.Errorf("AddFolder of 11 entries under a cap of 10: %v, want the refusal", err)
	}
}

// TestHarmFolderSkipsLinkedPlan: a plan file of a folder that is a link to
// a plan outside is not listed.
func TestHarmFolderSkipsLinkedPlan(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "out.sqlplan")
	secretPlan(t, outside)
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	symlink(t, outside, filepath.Join(dir, "x.sqlplan"))
	r := newFolderRegistry(t)
	got, _, err := r.AddFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || entryOf(t, r, "x.sqlplan") != nil || holdsSecret(r) {
		t.Errorf("AddFolder gave %d entries (x.sqlplan listed: %v), want only a.sqlplan", len(got), entryOf(t, r, "x.sqlplan") != nil)
	}
}

// TestHarmFolderSkipsLinkedCompanion: a .sql beside a plan that is a link
// to a file holding SECRET is not read; the plan loads without it.
func TestHarmFolderSkipsLinkedCompanion(t *testing.T) {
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
	copyPlan(t, "lab/panel1/long_statement.sqlplan", dir, "q.sqlplan")
	secret := orig.Statements[0].Text + ", 99999) -- SECRET\n"
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, "secret.txt", filepath.Join(dir, "q.sql"))
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	e := entryOf(t, r, "q.sqlplan")
	if e == nil || e.Err != "" || e.Plan == nil {
		t.Fatalf("entry %+v, want q.sqlplan loaded with no error", e)
	}
	if len(e.Companion) != 0 || holdsSecret(r) {
		t.Errorf("the linked companion was read: %d companion bytes", len(e.Companion))
	}
}

// TestHarmReloadRefusesLinkReplacement: a loaded folder entry whose file
// is replaced by a link to a file outside is missing on reload, and keeps
// the bytes it held.
func TestHarmReloadRefusesLinkReplacement(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "out.sqlplan")
	secretPlan(t, outside)
	dir := t.TempDir()
	raw := copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "q.sqlplan")
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	e := entryOf(t, r, "q.sqlplan")
	if e == nil || e.Plan == nil {
		t.Fatalf("entry %+v, want q.sqlplan loaded", e)
	}
	if err := os.Remove(filepath.Join(dir, "q.sqlplan")); err != nil {
		t.Fatal(err)
	}
	symlink(t, outside, filepath.Join(dir, "q.sqlplan"))
	err := r.Reload(e.ID)
	if !errors.Is(err, ErrFileMissing) {
		t.Errorf("Reload: %v, want ErrFileMissing", err)
	}
	e = entryOf(t, r, "q.sqlplan")
	if !e.Missing || string(e.Raw) != string(raw) || holdsSecret(r) {
		t.Errorf("after Reload: Missing %v, Raw unchanged %v, want true and true", e.Missing, string(e.Raw) == string(raw))
	}
}

// TestHarmFolderReplacedByLink: a folder renamed after AddFolder, with a
// link to another folder holding SECRET plans in its place, redirects
// neither the watcher nor a reload.
func TestHarmFolderReplacedByLink(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "plans")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "q.sqlplan")
	other := filepath.Join(base, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	secretPlan(t, filepath.Join(other, "q.sqlplan"))
	secretPlan(t, filepath.Join(other, "new.sqlplan"))
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(r, dir)
	if err := os.Rename(dir, dir+".old"); err != nil {
		t.Fatal(err)
	}
	symlink(t, other, dir)
	w.Poll()
	w.Poll()
	e := entryOf(t, r, "q.sqlplan")
	if e == nil {
		t.Fatal("q.sqlplan is no longer listed")
	}
	if err := r.Reload(e.ID); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if holdsSecret(r) || entryOf(t, r, "new.sqlplan") != nil {
		t.Errorf("a plan of the linked folder was read: new.sqlplan listed %v", entryOf(t, r, "new.sqlplan") != nil)
	}
}

// TestHarmCommandLineLinkAllowed: a file named on the command line is read
// even when it is a link.
func TestHarmCommandLineLinkAllowed(t *testing.T) {
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "real.sqlplan")
	link := filepath.Join(dir, "link.sqlplan")
	symlink(t, filepath.Join(dir, "real.sqlplan"), link)
	e, err := NewRegistry("").AddFile(link)
	if err != nil || e.Err != "" || e.Plan == nil {
		t.Fatalf("AddFile of a link: %+v, %v; want the plan loaded", e, err)
	}
}

// setAdmit makes every load of the test go through probe.Check first, as
// main does.
func setAdmit(t *testing.T) {
	t.Helper()
	old := textout.Admit
	textout.Admit = probe.Check
	t.Cleanup(func() { textout.Admit = old })
}

// setMaxHeldWeight sets MaxHeldWeight for the test.
func setMaxHeldWeight(t *testing.T, n int64) {
	t.Helper()
	old := MaxHeldWeight
	MaxHeldWeight = n
	t.Cleanup(func() { MaxHeldWeight = old })
}

// TestHarmProbeAdmitsLarge: the 50 MB plan built from the corpus is
// admitted by the child, which runs this package's Extra, with a weight of
// at least 32 MiB; the check and a local load take under 40 s together.
func TestHarmProbeAdmitsLarge(t *testing.T) {
	data := testplans.Plan50MB(t)
	t.Logf("plan of %d bytes", len(data))
	var w int64
	var err, lerr error
	testplans.WithinTime(t, 40*time.Second, func() {
		w, err = probe.Check("big.sqlplan", data, nil, plan.EngineSQLServer)
		if err == nil {
			_, lerr = textout.LoadBytes("big.sqlplan", data, nil, plan.EngineSQLServer)
		}
	})
	if err != nil {
		t.Fatalf("Check: %v, want admitted", err)
	}
	if lerr != nil {
		t.Fatalf("local load: %v", lerr)
	}
	t.Logf("weight %.1f MiB", float64(w)/(1<<20))
	if w < 32<<20 {
		t.Errorf("weight %d (%.1f MiB), want at least 32 MiB", w, float64(w)/(1<<20))
	}
}

// TestHarmProbeFolderEntry: a folder holding a valid plan and the slow
// plan, with a 1 s Timeout: AddFolder returns, the valid plan is loaded,
// the slow one carries the refusal, and the plan list answers 200.
func TestHarmProbeFolderEntry(t *testing.T) {
	setAdmit(t)
	old := probe.Timeout
	probe.Timeout = time.Second
	t.Cleanup(func() { probe.Timeout = old })
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_par.sqlplan", dir, "row_par.sqlplan")
	if err := os.WriteFile(filepath.Join(dir, "slow.sqlplan"), testplans.SlowPlan(), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	byName := map[string]*Entry{}
	for _, e := range r.List() {
		byName[e.Name] = e
	}
	if e := byName["row_par.sqlplan"]; e == nil || e.Plan == nil || e.Err != "" {
		t.Errorf("row_par.sqlplan: entry %v, want loaded", e != nil && e.Plan != nil)
	}
	if e := byName["slow.sqlplan"]; e == nil || e.Plan != nil || !strings.Contains(e.Err, "took longer than 1 s") {
		if e == nil {
			t.Fatal("slow.sqlplan: no entry")
		}
		t.Errorf("slow.sqlplan: loaded %v, error %q; want the refusal naming 1 s", e.Plan != nil, e.Err)
	}
	s, err := New(r, LoadSettings(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	host := strings.TrimPrefix(u, "http://")
	host = host[:strings.Index(host, "/")]
	req := httptest.NewRequest("GET", "/api/v1/plans", nil)
	req.Host = host
	req.Header.Set("X-Spa-Token", s.token)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("GET /api/v1/plans: %d, want 200", rec.Code)
	}
}

// TestHarmHeldWeightCap: with MaxHeldWeight at 80 MiB, a folder of four
// copies of the expression plan of 1,500 (about 35 MiB of weight each)
// holds two loaded and two NotLoaded.
func TestHarmHeldWeightCap(t *testing.T) {
	setAdmit(t)
	setMaxHeldWeight(t, 80<<20)
	dir := t.TempDir()
	data := testplans.ExpressionPlan(1500)
	for i := range 4 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("e%d.sqlplan", i)), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	loaded, notLoaded := 0, 0
	for _, e := range r.List() {
		switch {
		case e.Plan != nil:
			loaded++
		case e.NotLoaded:
			notLoaded++
		default:
			t.Errorf("%s: neither loaded nor NotLoaded: %q", e.Name, e.Err)
		}
	}
	if loaded != 2 || notLoaded != 2 {
		t.Errorf("%d loaded, %d NotLoaded; want 2 and 2", loaded, notLoaded)
	}
}

// TestHarmHeldWeightCapUpload: with MaxHeldWeight at 80 MiB, the third
// upload of the expression plan of 1,500 is refused with an error naming
// both caps.
func TestHarmHeldWeightCapUpload(t *testing.T) {
	setAdmit(t)
	setMaxHeldWeight(t, 80<<20)
	data := testplans.ExpressionPlan(1500)
	r := NewRegistry("")
	for i := range 2 {
		if _, err := r.AddUpload(fmt.Sprintf("e%d.sqlplan", i), data, nil); err != nil {
			t.Fatalf("upload %d: %v", i+1, err)
		}
	}
	_, err := r.AddUpload("e2.sqlplan", data, nil)
	if err == nil || !strings.Contains(err.Error(), "128 MiB of files") || !strings.Contains(err.Error(), "80 MiB of memory") {
		t.Errorf("third upload: %v, want an error naming both caps", err)
	}
}

// TestHarmExtraSet: the package sets probe.Extra, so that the child runs
// the per-request passes of the server.
func TestHarmExtraSet(t *testing.T) {
	if probe.Extra == nil {
		t.Error("probe.Extra is nil after the package's init")
	}
}
