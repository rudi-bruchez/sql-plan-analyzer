package memguard

import (
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// checkLimitRestored fails when stop did not put back the soft memory
// limit that was in force before Start.
func checkLimitRestored(t *testing.T, before int64) {
	t.Helper()
	if got := debug.SetMemoryLimit(-1); got != before {
		t.Errorf("memory limit after stop %d, want %d as before Start", got, before)
	}
}

// Holding 128 MiB past a 64 MiB ceiling calls the exit function within a
// second, with a message naming the ceiling and the plan being loaded.
func TestHarmCeilingStops(t *testing.T) {
	before := debug.SetMemoryLimit(-1)
	msgs := make(chan string, 4)
	stop := Start(64<<20, func(msg string) { msgs <- msg })
	defer func() { stop(); checkLimitRestored(t, before) }()
	if Peak() == 0 {
		t.Fatal("Peak is 0 right after Start, want the first sample")
	}
	done := Loading("crafted.sqlplan")
	defer done()
	var keep [][]byte
	for range 128 {
		b := make([]byte, 1<<20)
		for i := range b {
			b[i] = 1
		}
		keep = append(keep, b)
	}
	select {
	case msg := <-msgs:
		if !strings.Contains(msg, "64 MiB") || !strings.Contains(msg, "crafted.sqlplan") {
			t.Errorf("message %q, want it to name 64 MiB and crafted.sqlplan", msg)
		}
	case <-time.After(time.Second):
		t.Errorf("no ceiling stop within 1 s with %d MiB held (sampled %d MiB)", len(keep), Held()>>20)
	}
	runtime.KeepAlive(keep)
}

// 16 MiB under a 1 GiB ceiling never calls the exit function.
func TestHarmCeilingQuiet(t *testing.T) {
	before := debug.SetMemoryLimit(-1)
	msgs := make(chan string, 4)
	stop := Start(1<<30, func(msg string) { msgs <- msg })
	defer func() { stop(); checkLimitRestored(t, before) }()
	var keep [][]byte
	for range 16 {
		b := make([]byte, 1<<20)
		for i := range b {
			b[i] = 1
		}
		keep = append(keep, b)
	}
	select {
	case msg := <-msgs:
		t.Errorf("unexpected ceiling stop: %s", msg)
	case <-time.After(500 * time.Millisecond):
	}
	runtime.KeepAlive(keep)
}
