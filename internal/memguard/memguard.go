// Package memguard stops the process before a plan exhausts the machine's
// memory. A watchdog goroutine samples the memory the Go runtime maps every
// 20 ms and calls an exit function once it passes a ceiling, naming what
// was being loaded at the time.
package memguard

import (
	"fmt"
	"io"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"sync"
	"time"
)

// MemoryCeiling is the default ceiling on the memory the runtime maps.
// Synthetic plans denser than any real one, such as 30 attributes on every
// RelOp, parse at about 24 times their size, so a held set of them can
// reach the ceiling while every limit accepts each file; real plans
// measured 8.5 times. A 50 MB legitimate plan built from corpus plans
// measured 352 to 415 MB RSS with -format text (and 878 MB for a 54 MB plan
// with -format json on the 1.0 encoder, which holds the whole document); a
// held 128 MiB of legitimate plans is about 1.1 GB at 8.5 times, plus one
// parse. 3 GiB stays above all of these and under the free memory of the
// 30 GB machine they were measured on.
const MemoryCeiling = 3 << 30

// The bounds of SPA_MEMORY_CEILING_MB. Under MinCeilingMB a plan cannot be
// loaded at all; MaxCeilingMB (1 TiB) is a bound on typing mistakes, under
// which no product of the ceiling overflows.
const (
	MinCeilingMB = 128
	MaxCeilingMB = 1 << 20
)

// CeilingEnv names the environment variable that replaces the memory
// ceiling, in MiB (tests, and users on small machines).
const CeilingEnv = "SPA_MEMORY_CEILING_MB"

// CeilingFromEnv returns the memory ceiling: SPA_MEMORY_CEILING_MB in MiB
// when it is an integer from MinCeilingMB to MaxCeilingMB, otherwise
// MemoryCeiling, with a warning on warn unless the variable is empty.
func CeilingFromEnv(getenv func(string) string, warn io.Writer) uint64 {
	v := getenv(CeilingEnv)
	if v == "" {
		return MemoryCeiling
	}
	mb, err := strconv.ParseUint(v, 10, 64)
	if err != nil || mb < MinCeilingMB || mb > MaxCeilingMB {
		fmt.Fprintf(warn, "%s=%q ignored: want an integer from %d to %d (MiB); the ceiling stays %s\n",
			CeilingEnv, v, MinCeilingMB, MaxCeilingMB, FormatSize(MemoryCeiling))
		return MemoryCeiling
	}
	return mb << 20
}

// interval is the time between two samples of the watchdog.
const interval = 20 * time.Millisecond

const (
	metricTotal    = "/memory/classes/total:bytes"
	metricReleased = "/memory/classes/heap/released:bytes"
)

// idle is what Current reports when no plan is being loaded.
const idle = "processing with the plans already loaded"

var (
	mu      sync.Mutex
	ceiling uint64
	held    uint64
	peak    uint64
	current string
)

// read returns all the memory the Go runtime maps, stacks included, less
// what it returned to the system.
func read() uint64 {
	s := []metrics.Sample{{Name: metricTotal}, {Name: metricReleased}}
	metrics.Read(s)
	total, released := s[0].Value.Uint64(), s[1].Value.Uint64()
	if released > total {
		return 0
	}
	return total - released
}

// Sample reads the memory now, records it as Held (and as Peak when it is
// the highest since Start) and returns it.
func Sample() uint64 {
	v := read()
	mu.Lock()
	held = v
	if v > peak {
		peak = v
	}
	mu.Unlock()
	return v
}

// Held is the last sampled value.
func Held() uint64 {
	mu.Lock()
	defer mu.Unlock()
	return held
}

// Peak is the highest sampled value since Start.
func Peak() uint64 {
	mu.Lock()
	defer mu.Unlock()
	return peak
}

// Ceiling is the ceiling given to Start, or 0 when the watchdog is not
// running.
func Ceiling() uint64 {
	mu.Lock()
	defer mu.Unlock()
	return ceiling
}

// Loading records that the plan name is being loaded, for the message of a
// ceiling stop. Calls nest: done restores the name current before.
func Loading(name string) (done func()) {
	mu.Lock()
	prev := current
	current = "loading plan " + name
	mu.Unlock()
	return func() {
		mu.Lock()
		current = prev
		mu.Unlock()
	}
}

// Current says what is being loaded, or that the plans already held, not a
// parse, filled the memory.
func Current() string {
	mu.Lock()
	defer mu.Unlock()
	if current == "" {
		return idle
	}
	return current
}

// FormatSize writes n bytes in GiB when it is a whole number of them, in
// MiB otherwise ("3 GiB", "64 MiB").
func FormatSize(n uint64) string {
	if n%(1<<30) == 0 {
		return fmt.Sprintf("%d GiB", n>>30)
	}
	return fmt.Sprintf("%d MiB", n>>20)
}

// Start takes one sample at once, so that Peak is never 0, then starts the
// watchdog: past c, it calls exit once with a message naming the ceiling
// and Current. It also sets the garbage collector's soft limit to three
// quarters of c, so that it works harder before the ceiling. stop ends the
// watchdog and restores the previous soft limit.
func Start(c uint64, exit func(msg string)) (stop func()) {
	mu.Lock()
	ceiling, held, peak = c, 0, 0
	mu.Unlock()
	// c is at most 1,048,576 MiB (MaxCeilingMB), so the conversion cannot
	// overflow.
	prevLimit := debug.SetMemoryLimit(int64(c * 3 / 4))
	Sample()
	quit := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(interval)
		defer t.Stop()
		fired := false
		for {
			select {
			case <-quit:
				return
			case <-t.C:
			}
			if v := Sample(); v > c && !fired {
				fired = true
				exit("memory ceiling of " + FormatSize(c) + " passed while " + Current() + ": the plan is refused and the tool stops")
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(quit)
			wg.Wait()
			debug.SetMemoryLimit(prevLimit)
			mu.Lock()
			ceiling = 0
			mu.Unlock()
		})
	}
}
