package server

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setWarnOut sends the folder notices of the test to a buffer.
func setWarnOut(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := warnOut
	warnOut = &b
	t.Cleanup(func() { warnOut = old })
	return &b
}

// TestHarmWatchFolderRecreated: a watched folder deleted and created again
// under the same name is read again, its new plan listed within a few
// passes; a watched folder deleted and replaced by a link to another
// folder holding SECRET plans lists and serves nothing of that folder, and
// stderr says so once.
func TestHarmWatchFolderRecreated(t *testing.T) {
	t.Run("recreated", func(t *testing.T) {
		out := setWarnOut(t)
		dir := filepath.Join(t.TempDir(), "plans")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
		r := newFolderRegistry(t)
		if _, _, err := r.AddFolder(dir); err != nil {
			t.Fatal(err)
		}
		w := NewWatcher(r, dir)
		w.Poll()
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		w.Poll()
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "b.sqlplan")
		for i := 0; i < 4 && entryOf(t, r, "b.sqlplan") == nil; i++ {
			w.Poll()
		}
		e := entryOf(t, r, "b.sqlplan")
		if e == nil || e.Plan == nil || e.Err != "" {
			t.Fatalf("b.sqlplan of the recreated folder: %+v, want it listed and loaded; stderr %q", e, out)
		}
		a := entryOf(t, r, "a.sqlplan")
		if a == nil || !a.Missing {
			t.Errorf("a.sqlplan, deleted with the folder: %+v, want it listed Missing", a)
		}
		copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
		if err := r.Reload(a.ID); err != nil {
			t.Errorf("Reload of a.sqlplan written again in the recreated folder: %v", err)
		}
	})
	t.Run("link", func(t *testing.T) {
		out := setWarnOut(t)
		base := t.TempDir()
		dir := filepath.Join(base, "plans")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "q.sqlplan")
		other := filepath.Join(t.TempDir(), "other")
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
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		symlink(t, other, dir)
		for i := 0; i < 4; i++ {
			w.Poll()
		}
		q := entryOf(t, r, "q.sqlplan")
		if q == nil {
			t.Fatal("q.sqlplan is no longer listed")
		}
		if err := r.Reload(q.ID); !errors.Is(err, ErrFileMissing) {
			t.Errorf("Reload of q.sqlplan: %v, want ErrFileMissing", err)
		}
		if holdsSecret(r) || entryOf(t, r, "new.sqlplan") != nil {
			t.Errorf("a plan of the linked folder was read: new.sqlplan listed %v", entryOf(t, r, "new.sqlplan") != nil)
		}
		if n := strings.Count(out.String(), "replaced by a link"); n != 1 {
			t.Errorf("stderr says the link %d times, want once: %q", n, out)
		}
	})
}

// TestHarmFolderParentReplacedByLink: a parent directory of the folder
// replaced by a link to another directory, where the same subfolder name
// holds SECRET plans, redirects neither the watcher nor a reload, and
// stderr says so once.
func TestHarmFolderParentReplacedByLink(t *testing.T) {
	out := setWarnOut(t)
	base := t.TempDir()
	parent := filepath.Join(base, "P")
	dir := filepath.Join(parent, "sub")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "q.sqlplan")
	other := filepath.Join(base, "Q")
	if err := os.MkdirAll(filepath.Join(other, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	secretPlan(t, filepath.Join(other, "sub", "q.sqlplan"))
	secretPlan(t, filepath.Join(other, "sub", "new.sqlplan"))
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(r, dir)
	w.Poll()
	if err := os.Rename(parent, parent+".old"); err != nil {
		t.Fatal(err)
	}
	symlink(t, other, parent)
	// The folder itself is deleted in the old place and created again
	// there, so only the resolved path tells the two apart.
	if err := os.RemoveAll(parent + ".old"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		w.Poll()
	}
	if e := entryOf(t, r, "q.sqlplan"); e != nil {
		_ = r.Reload(e.ID)
	}
	if holdsSecret(r) || entryOf(t, r, "new.sqlplan") != nil {
		t.Errorf("a plan of the linked directory was read: new.sqlplan listed %v", entryOf(t, r, "new.sqlplan") != nil)
	}
	if n := strings.Count(out.String(), "no longer leads to the folder first opened"); n != 1 {
		t.Errorf("stderr says the folder moved %d times, want once: %q", n, out)
	}
}

// TestHarmFolderParentSwappedInWindow: the parent is swapped for a link
// between the check of the folder and its opening again, the folder having
// moved to the link's target so that a path based open would find the very
// folder just checked. The walk follows no link, so it is refused.
func TestHarmFolderParentSwappedInWindow(t *testing.T) {
	out := setWarnOut(t)
	base := t.TempDir()
	parent := filepath.Join(base, "P")
	dir := filepath.Join(parent, "sub")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "q.sqlplan")
	other := filepath.Join(base, "Q")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(r, dir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	secretPlan(t, filepath.Join(dir, "new.sqlplan"))
	var swapped int
	beforeReopen = func() {
		swapped++
		if err := os.Rename(dir, filepath.Join(other, "sub")); err != nil {
			t.Error(err)
			return
		}
		if err := os.Remove(parent); err != nil {
			t.Error(err)
			return
		}
		symlink(t, other, parent)
	}
	t.Cleanup(func() { beforeReopen = nil })
	for i := 0; i < 4; i++ {
		w.Poll()
	}
	if swapped == 0 {
		t.Fatal("the window was never reached")
	}
	if holdsSecret(r) || entryOf(t, r, "new.sqlplan") != nil {
		t.Errorf("a plan was read through the parent link: new.sqlplan listed %v", entryOf(t, r, "new.sqlplan") != nil)
	}
	if n := strings.Count(out.String(), "no longer leads to the folder first opened"); n != 1 {
		t.Errorf("stderr says the folder moved %d times, want once: %q", n, out)
	}
}

// TestHarmFolderUnresolvedNeverReopened: when the path cannot be resolved
// at the first open (a junction in a parent directory on Windows), the
// folder still opens and is read, but is not opened again once recreated.
func TestHarmFolderUnresolvedNeverReopened(t *testing.T) {
	out := setWarnOut(t)
	old := evalSymlinks
	evalSymlinks = func(string) (string, error) { return "", errors.New("not a directory") }
	t.Cleanup(func() { evalSymlinks = old })
	dir := filepath.Join(t.TempDir(), "plans")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatalf("AddFolder: %v, want the folder opened", err)
	}
	if e := entryOf(t, r, "a.sqlplan"); e == nil || e.Plan == nil {
		t.Fatalf("a.sqlplan: %+v, want it loaded", e)
	}
	w := NewWatcher(r, dir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "b.sqlplan")
	for i := 0; i < 4; i++ {
		w.Poll()
	}
	if entryOf(t, r, "b.sqlplan") != nil {
		t.Error("b.sqlplan of the recreated folder was read, want the folder not opened again")
	}
	if n := strings.Count(out.String(), "no longer leads to the folder first opened"); n != 1 {
		t.Errorf("stderr says the folder moved %d times, want once: %q", n, out)
	}
}

// TestHarmCommandLineLinkReplacedByDirectory: a folder first named through
// a link, the link then replaced by a real directory, is not read again,
// and stderr does not claim a link.
func TestHarmCommandLineLinkReplacedByDirectory(t *testing.T) {
	out := setWarnOut(t)
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	copyPlan(t, "lab/panel1/row_serial.sqlplan", real, "a.sqlplan")
	dir := filepath.Join(base, "L")
	symlink(t, real, dir)
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(r, dir)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "b.sqlplan")
	for i := 0; i < 4; i++ {
		w.Poll()
	}
	if entryOf(t, r, "b.sqlplan") != nil {
		t.Error("b.sqlplan of the new directory was read")
	}
	if strings.Contains(out.String(), "replaced by a link") || strings.Count(out.String(), "no longer leads") != 1 {
		t.Errorf("stderr %q, want the moved notice once and no link notice", out)
	}
}

// TestHarmFolderParentLinkAtStartKept: a folder first opened through a
// path whose parent is a link is read again after it is deleted and
// created again under the real target: the path it resolved to at the
// first open is what is compared, not the presence of a link.
func TestHarmFolderParentLinkAtStartKept(t *testing.T) {
	out := setWarnOut(t)
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	symlink(t, real, link)
	dir := filepath.Join(link, "sub")
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "a.sqlplan")
	r := newFolderRegistry(t)
	if _, _, err := r.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(r, dir)
	w.Poll()
	if err := os.RemoveAll(filepath.Join(real, "sub")); err != nil {
		t.Fatal(err)
	}
	w.Poll()
	if err := os.Mkdir(filepath.Join(real, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	copyPlan(t, "lab/panel1/row_serial.sqlplan", dir, "b.sqlplan")
	for i := 0; i < 4 && entryOf(t, r, "b.sqlplan") == nil; i++ {
		w.Poll()
	}
	e := entryOf(t, r, "b.sqlplan")
	if e == nil || e.Plan == nil || e.Err != "" {
		t.Fatalf("b.sqlplan of the recreated folder: %+v, want it listed and loaded; stderr %q", e, out)
	}
	if strings.Contains(out.String(), "replaced by a link") {
		t.Errorf("stderr warns of a link: %q", out)
	}
}
