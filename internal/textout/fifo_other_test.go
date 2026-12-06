//go:build !unix

package textout

import "testing"

// mkfifo reports false: there are no FIFOs to make outside Unix.
func mkfifo(t *testing.T, path string) bool {
	t.Log("no FIFO outside Unix: that part is skipped")
	return false
}

func unblockFIFO(path string) {}
