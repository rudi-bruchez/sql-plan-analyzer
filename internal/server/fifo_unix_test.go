//go:build unix

package server

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestHarmFolderSniffFIFO: the content sniff of a folder file without a
// plan extension that is a FIFO (as a name swapped after the listing would
// be) returns within 1 s, without blocking: it would hold loadSem, and
// every other load with it.
func TestHarmFolderSniffFIFO(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.txt")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	r := newFolderRegistry(t)
	root, err := r.folderRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- r.sniff(root, "x.txt", p) }()
	select {
	case ok := <-done:
		if ok {
			t.Error("sniff of a FIFO reported a plan")
		}
	case <-time.After(time.Second):
		// Release the blocked open, and loadSem with it.
		if f, err := os.OpenFile(p, os.O_RDWR, 0); err == nil {
			f.Close()
		}
		<-done
		t.Fatal("sniff of a FIFO did not return within 1 s")
	}
}
