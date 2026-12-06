//go:build unix

package textout

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// mkfifo makes a FIFO at path and reports true.
func mkfifo(t *testing.T, path string) bool {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	return true
}

// unblockFIFO opens the FIFO at path for reading and writing, which
// releases an open blocked on it.
func unblockFIFO(path string) {
	if f, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
		f.Close()
	}
}

// TestHarmOpenInSwapCompanion: a companion swapped for a FIFO after its
// check (lstatIn faked to report a regular file of the folder) is not
// read: CompanionIn returns no companion and no error within 1 s.
func TestHarmOpenInSwapCompanion(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "decoy.sqlplan"), []byte("decoy"), 0o600); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "p.sql")
	mkfifo(t, fifo)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	decoy, err := root.Lstat("decoy.sqlplan")
	if err != nil {
		t.Fatal(err)
	}
	old := lstatIn
	t.Cleanup(func() { lstatIn = old })
	lstatIn = func(root *os.Root, name string) (os.FileInfo, error) {
		if name == "p.sql" {
			return decoy, nil
		}
		return old(root, name)
	}
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		data, err := CompanionIn(root, "p.sqlplan", filepath.Join(dir, "p.sqlplan"))
		done <- result{data, err}
	}()
	select {
	case res := <-done:
		if res.data != nil || res.err != nil {
			t.Errorf("CompanionIn of a FIFO companion: %q, %v; want no companion and no error", res.data, res.err)
		}
	case <-time.After(time.Second):
		unblockFIFO(fifo)
		t.Fatal("CompanionIn of a FIFO companion did not return within 1 s")
	}
}
