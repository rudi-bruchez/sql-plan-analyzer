//go:build unix

package textout

import (
	"os"
	"syscall"
	"testing"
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
