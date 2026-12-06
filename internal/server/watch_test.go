package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// touch sets the modification time of path to a fixed base plus n seconds, so
// that a rewrite is seen as a change whatever the clock granularity.
func touch(t *testing.T, path string, n int) {
	t.Helper()
	m := time.Date(2026, 1, 1, 0, 0, n, 0, time.UTC)
	if err := os.Chtimes(path, m, m); err != nil {
		t.Fatal(err)
	}
}

func entryOf(t *testing.T, r *Registry, name string) *Entry {
	t.Helper()
	for _, e := range r.List() {
		if e.Name == name {
			return e
		}
	}
	return nil
}

func TestWatchNewFileOnceStable(t *testing.T) {
	dir := t.TempDir()
	full := copyPlan(t, "lab/panel1/row_serial.sqlplan", t.TempDir(), "x.sqlplan")
	path := filepath.Join(dir, "new.sqlplan")
	half := len(full) / 2
	if err := os.WriteFile(path, full[:half], 0o600); err != nil {
		t.Fatal(err)
	}
	touch(t, path, 0)
	r := newFolderRegistry(t)
	w := NewWatcher(r, dir)
	w.Poll()
	if n := len(r.List()); n != 0 {
		t.Fatalf("after the first pass: %d entries, want 0", n)
	}
	if err := os.WriteFile(path, full, 0o600); err != nil {
		t.Fatal(err)
	}
	touch(t, path, 1)
	w.Poll()
	if n := len(r.List()); n != 0 {
		t.Fatalf("size and time differ from the previous pass: %d entries, want 0", n)
	}
	w.Poll()
	l := r.List()
	if len(l) != 1 {
		t.Fatalf("after two identical passes: %d entries, want 1", len(l))
	}
	if l[0].Err != "" || l[0].Plan == nil {
		t.Errorf("entry: Err %q, Plan %v", l[0].Err, l[0].Plan)
	}
	w.Poll()
	w.Poll()
	if n := len(r.List()); n != 1 {
		t.Errorf("later passes: %d entries, want 1", n)
	}
}

func TestWatchChangedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.sqlplan")
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	touch(t, path, 0)
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(r, dir)
	w.Poll()
	w.Poll()
	if e := entryOf(t, r, "a.sqlplan"); e == nil || e.Changed {
		t.Fatalf("untouched file: entry %v, want loaded and not Changed", e)
	}
	copyPlan(t, "lab/panel1/row_par16.sqlplan", dir, "a.sqlplan")
	touch(t, path, 5)
	w.Poll()
	if e := entryOf(t, r, "a.sqlplan"); e.Changed {
		t.Fatal("Changed after one pass: the file was not yet stable")
	}
	w.Poll()
	if e := entryOf(t, r, "a.sqlplan"); !e.Changed {
		t.Fatal("rewritten file not marked Changed")
	}
}

func TestWatchDeletedFile(t *testing.T) {
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(r, dir)
	w.Poll()
	if e := entryOf(t, r, "a.sqlplan"); e.Missing {
		t.Fatal("Missing before the delete")
	}
	if err := os.Remove(filepath.Join(dir, "a.sqlplan")); err != nil {
		t.Fatal(err)
	}
	w.Poll()
	if e := entryOf(t, r, "a.sqlplan"); !e.Missing {
		t.Fatal("deleted file not marked Missing")
	}
	// The file comes back: two passes, as for any file that changed.
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	touch(t, filepath.Join(dir, "a.sqlplan"), 3)
	w.Poll()
	w.Poll()
	if e := entryOf(t, r, "a.sqlplan"); e.Missing || !e.Changed {
		t.Fatalf("restored file: Missing %v, Changed %v, want false and true after two passes", e.Missing, e.Changed)
	}
}

func TestWatchClosedStaysClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.sqlplan")
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	touch(t, path, 0)
	r := newFolderRegistry(t)
	got, _, err := r.AddFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(r, dir)
	w.Poll()
	w.Poll()
	if !r.Remove(got[0].ID) {
		t.Fatal("Remove: unknown ID")
	}
	w.Poll()
	w.Poll()
	if n := len(r.List()); n != 0 {
		t.Fatalf("closed plan, file untouched: %d entries after two passes, want 0", n)
	}
	// Rewritten after the close: it comes back.
	copyPlan(t, "lab/panel1/row_par16.sqlplan", dir, "a.sqlplan")
	touch(t, path, 5)
	w.Poll()
	w.Poll()
	if n := len(r.List()); n != 1 {
		t.Fatalf("rewritten after the close: %d entries, want 1", n)
	}
	// Closed again, then the file leaves and returns unchanged: it comes back.
	r.Remove(r.List()[0].ID)
	w.Poll()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	w.Poll()
	copyPlan(t, "lab/panel1/row_par16.sqlplan", dir, "a.sqlplan")
	touch(t, path, 5)
	w.Poll()
	w.Poll()
	if n := len(r.List()); n != 1 {
		t.Fatalf("left and came back: %d entries, want 1", n)
	}
}

func TestPollCompanion(t *testing.T) {
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	sqlPath := filepath.Join(dir, "a.sql")
	lone := filepath.Join(dir, "lone.sql")
	for _, p := range []string{sqlPath, lone} {
		if err := os.WriteFile(p, []byte("SELECT 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		touch(t, p, 0)
	}
	r := newFolderRegistry(t)
	w := NewWatcher(r, dir)
	for range 3 {
		w.Poll()
	}
	l := r.List()
	if len(l) != 1 || l[0].Name != "a.sqlplan" {
		t.Fatalf("%d entries, want only a.sqlplan (a .sql alone is never added)", len(l))
	}
	if l[0].Changed || len(l[0].Companion) == 0 {
		t.Fatalf("Changed %v, companion bytes %d: want not Changed and a companion", l[0].Changed, len(l[0].Companion))
	}
	if err := os.WriteFile(sqlPath, []byte("SELECT 2, 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	touch(t, sqlPath, 7)
	w.Poll()
	w.Poll()
	if e := entryOf(t, r, "a.sqlplan"); !e.Changed {
		t.Fatal("rewritten companion did not mark its plan Changed")
	}
	if len(r.List()) != 1 {
		t.Fatal("a .sql file was added")
	}
}

func TestPollNotLoadedNotRetried(t *testing.T) {
	dir := t.TempDir()
	data := copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	old := MaxHeldBytes
	MaxHeldBytes = int64(len(data) / 2)
	t.Cleanup(func() { MaxHeldBytes = old })
	r := newFolderRegistry(t)
	w := NewWatcher(r, dir)
	w.Poll()
	w.Poll()
	e := entryOf(t, r, "a.sqlplan")
	if e == nil || !e.NotLoaded {
		t.Fatalf("entry %v, want NotLoaded", e)
	}
	MaxHeldBytes = old // room now: a retry would load it
	w.Poll()
	w.Poll()
	if e := entryOf(t, r, "a.sqlplan"); !e.NotLoaded || len(r.List()) != 1 {
		t.Errorf("NotLoaded entry was retried: NotLoaded %v, %d entries", e.NotLoaded, len(r.List()))
	}
}

func TestRunWatcher(t *testing.T) {
	dir := t.TempDir()
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	r := newFolderRegistry(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		NewWatcher(r, dir).Run(ctx, 20*time.Millisecond)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(r.List()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(r.List()) != 1 {
		t.Fatal("Run did not poll: the plan was not added")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop with its context")
	}
}

// TestHarmWatchSkipsLink: a link in a watched folder is never listed.
func TestHarmWatchSkipsLink(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "out.sqlplan")
	secretPlan(t, outside)
	dir := t.TempDir()
	symlink(t, outside, filepath.Join(dir, "x.sqlplan"))
	r := newFolderRegistry(t)
	w := NewWatcher(r, dir)
	w.Poll()
	w.Poll()
	if entryOf(t, r, "x.sqlplan") != nil || holdsSecret(r) {
		t.Errorf("the watcher listed a link: %d entries", len(r.List()))
	}
}
