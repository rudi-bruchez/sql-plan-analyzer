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
	if n := strings.Count(out.String(), "replaced by a link"); n != 1 {
		t.Errorf("stderr says the link %d times, want once: %q", n, out)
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
