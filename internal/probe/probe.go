// Package probe loads each plan first in a child process, held under its
// own time and memory limits, before the tool loads it. Loading is
// deterministic, so a plan whose load, outputs and per-request passes
// finished in the child within those limits costs the tool no more than
// that when it does the same work; a plan that does not finish is refused
// without the tool ever holding it.
//
// The child is the tool's own binary, started with SPA_PROBE_CHILD set:
// main (and the TestMain of every test package whose tests set
// textout.Admit to Check) calls ChildMain first, which runs the child and
// exits when that variable is set.
package probe

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"sync"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/memguard"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// ErrRefused is wrapped by every refusal of Check.
var ErrRefused = errors.New("plan refused")

// ChildCeilingMB is the memory ceiling of the child, in MiB: 3/5 of the
// tool's ceiling C, which main sets from C at start (at least 76, since C
// is at least 128 MiB). Measured in a simulated child on the 1.0 passes, a
// single statement of 54,000 Table Scans with 7 thread counters (60 MB)
// peaked at 886 to 918 MiB and, under the soft limit of a 1,536 MiB child,
// at 1,286 MiB; a 64 MiB file of that shape would reach about 1,370 MiB.
// With C = 3 GiB, 3C/5 is 1,843 MiB, which leaves about a quarter of room.
// Test binaries, which never run main, get that value from MemoryCeiling.
var ChildCeilingMB = int(memguard.MemoryCeiling >> 20 * 3 / 5)

// Timeout bounds the child's work. A legitimate 64 MB plan of 127,340
// one-operator statements measured about 29 s of child work on the 1.0
// passes once batchText is linear; the time depends on the machine while
// the work does not. On expiry the child is killed and the plan refused.
// It is a variable so that tests can lower it.
var Timeout = 120 * time.Second

// childGrace is how long the child outlives Timeout before its own timer
// stops it, so that a child whose parent died runs at most that much
// longer.
const childGrace = 5 * time.Second

// MaxNameBytes bounds the name the child accepts in its frame: names are
// file paths, a few hundred bytes at most.
const MaxNameBytes = 4 << 10

// maxEngineBytes bounds the engine the child accepts in its frame: the
// engines are short words ("sqlserver", "postgres").
const maxEngineBytes = 64

// outputCap is what Check keeps of the child's standard output and error;
// the rest is discarded, so the child never blocks on a full pipe. The
// child prints one line of two numbers, or one message.
const outputCap = 64 << 10

// noChildTimer turns off the child's own timer. It is false in production;
// the tests of this package set it so that a child is stopped only by the
// parent's kill, which a test can then see.
var noChildTimer bool

// ChildName is the child's argv[0], what ps lists for it. The child runs
// the tool's own binary, by the path /proc/self/exe on Linux, which ps
// would show as is.
const ChildName = "sql-plan-analyzer (probe)"

// Environment of the child.
const (
	childEnv   = "SPA_PROBE_CHILD"
	ceilingEnv = "SPA_PROBE_CEILING_MB"
	timeoutEnv = "SPA_PROBE_TIMEOUT_MS"
)

// The bounds of SPA_PROBE_CEILING_MB in the child. They are not those of
// SPA_MEMORY_CEILING_MB: the child's ceiling is 3/5 of the tool's, so it
// can be under 128 MiB, and tests give it 128.
const (
	minChildCeilingMB = 16
	maxChildCeilingMB = 1 << 20
)

// Exit statuses of the child: 3 for its memory ceiling, as the tool's own;
// 4 for its own timer, when the parent did not kill it first.
const (
	childExitCeiling = 3
	childExitTimer   = 4
)

// Extra runs, in the child, the per-request passes the server runs on a
// plan (set by internal/server in an init function), so that a pass that
// would be slow or large on a crafted plan is bounded by the child's
// limits before the server ever runs it. raw is the plan's bytes.
var Extra func(p *plan.Plan, raw []byte)

// Reserve reads the tool's memory now and its ceiling: by default the
// watchdog's sample and ceiling (0 when the watchdog is not running, which
// skips the check). It is a variable so that tests can set what it reads.
var Reserve = func() (held, ceiling uint64) {
	return memguard.Sample(), memguard.Ceiling()
}

// refusal is a refusal of Check: its message, wrapping ErrRefused.
type refusal struct{ msg string }

func (r *refusal) Error() string { return r.msg }
func (r *refusal) Unwrap() error { return ErrRefused }

func refuse(format string, args ...any) error {
	return &refusal{fmt.Sprintf(format, args...)}
}

// Check loads the plan in a child process (the tool's own binary) under
// ChildCeilingMB and Timeout, with the outputs and Extra, and returns the
// plan's weight, the live heap its load took. It refuses the plan when the
// child ran out of time or memory or failed, and when the tool's memory
// plus the child's peak would pass the tool's soft limit (three quarters
// of its ceiling), read again after one debug.FreeOSMemory. A plan that
// does not parse is admitted with weight 1: the tool's own load reports
// the same error. Every refusal wraps ErrRefused.
func Check(name string, data, companion []byte, engine plan.Engine) (int64, error) {
	exe := ""
	if runtime.GOOS == "linux" {
		if _, err := os.Stat("/proc/self/exe"); err == nil {
			// Still runs when the file was replaced or deleted after start.
			exe = "/proc/self/exe"
		}
	}
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return 0, refuse("plan refused: its analysis failed: %v", err)
		}
	}
	timeout, ceilingMB := Timeout, ChildCeilingMB
	ctx, cancel := context.WithTimeout(stopping(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	// The path run stays exe; the name is what ps shows, so a user can
	// tell the child from the tool.
	cmd.Args = []string{ChildName}
	cmd.Env = append(os.Environ(),
		childEnv+"=1",
		ceilingEnv+"="+strconv.Itoa(ceilingMB),
		timeoutEnv+"="+strconv.FormatInt(timeout.Milliseconds(), 10))
	// The frame is streamed to the child's pipe: exec copies it, and a
	// child that exits early ends the copy without an error reaching Wait.
	cmd.Stdin = frame(name, data, companion, engine)
	var stdout, stderr capped
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = childGrace
	err := start(cmd)
	if err == nil {
		if started != nil {
			started(cmd.Process.Pid)
		}
		err = cmd.Wait()
	}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return 0, refuse("plan refused: the tool is stopping")
	case ctx.Err() == context.DeadlineExceeded:
		return 0, refuse("plan refused: its analysis took longer than %d s", int(timeout/time.Second))
	case err == nil:
	default:
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == childExitCeiling {
			return 0, refuse("plan refused: its analysis needed more than %d MiB of memory", ceilingMB)
		}
		msg := firstLine(stderr.buf)
		if msg == "" {
			msg = err.Error()
		}
		return 0, refuse("plan refused: its analysis failed: %s", msg)
	}
	var weight int64
	var peak uint64
	if _, err := fmt.Sscan(string(stdout.buf), &weight, &peak); err != nil || weight < 1 {
		return 0, refuse("plan refused: its analysis failed: unreadable child output %q", firstLine(stdout.buf))
	}
	if tight(peak) {
		// Go keeps freed memory mapped for a while: a tool that just
		// dropped a large plan reads high until it is returned.
		debug.FreeOSMemory()
		if tight(peak) {
			return 0, refuse("plan refused for now: loading it would bring the tool near its memory ceiling")
		}
	}
	return weight, nil
}

// tight reports whether the tool's memory plus peak passes its soft limit,
// three quarters of its ceiling (the limit memguard gives the collector);
// false when the watchdog is not running.
func tight(peak uint64) bool {
	held, ceiling := Reserve()
	if ceiling == 0 {
		return false
	}
	// Compared without a sum, which a peak near the uint64 maximum would
	// overflow.
	soft := ceiling * 3 / 4
	return held > soft || peak > soft-held
}

// started, when set, is called with the child's process ID once it is
// started. It is nil in production; tests use it to watch the child.
var started func(pid int)

// The context every child is started under: Stop cancels it, which kills
// the children in flight and refuses any later Check.
var (
	stopMu     sync.Mutex
	stopCtx    context.Context
	stopCancel context.CancelFunc
)

func init() { resetStop() }

// resetStop gives a fresh stop context (tests call it after Stop).
func resetStop() {
	stopMu.Lock()
	defer stopMu.Unlock()
	stopCtx, stopCancel = context.WithCancel(context.Background())
}

func stopping() context.Context {
	stopMu.Lock()
	defer stopMu.Unlock()
	return stopCtx
}

// Stop kills every child in flight, on every platform, and makes every
// later Check refuse its plan: main calls it when the tool stops, so that
// no child outlives it. On Linux a child is also killed by the kernel when
// the tool dies without calling Stop (startChild).
func Stop() {
	stopMu.Lock()
	defer stopMu.Unlock()
	stopCancel()
}

// frame is the child's input: the engine, the name, the data, each as a
// little-endian uint64 length then its bytes, then one byte, 1 when a
// companion follows as a length and its bytes (so that a nil companion and
// an empty one stay distinct). Nothing is copied: the reader streams the
// caller's slices.
func frame(name string, data, companion []byte, engine plan.Engine) io.Reader {
	length := func(n int) io.Reader {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], uint64(n))
		return bytes.NewReader(b[:])
	}
	parts := []io.Reader{
		length(len(engine)), bytes.NewReader([]byte(engine)),
		length(len(name)), bytes.NewReader([]byte(name)),
		length(len(data)), bytes.NewReader(data),
	}
	if companion == nil {
		parts = append(parts, bytes.NewReader([]byte{0}))
	} else {
		parts = append(parts, bytes.NewReader([]byte{1}), length(len(companion)), bytes.NewReader(companion))
	}
	return io.MultiReader(parts...)
}

// capped keeps the first outputCap bytes written to it and discards the
// rest, never failing.
type capped struct{ buf []byte }

func (c *capped) Write(p []byte) (int, error) {
	if room := outputCap - len(c.buf); room > 0 {
		c.buf = append(c.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// firstLine is the first line of b, trimmed.
func firstLine(b []byte) string {
	line, _, _ := bytes.Cut(b, []byte("\n"))
	return string(bytes.TrimSpace(line))
}

// ChildMain runs the child and exits when SPA_PROBE_CHILD is set, and
// returns at once otherwise. main calls it first, as does the TestMain of
// every test package whose tests run Check.
func ChildMain() {
	if os.Getenv(childEnv) == "" {
		return
	}
	os.Exit(child(os.Stdin, os.Stdout, os.Stderr))
}

// child is the child process: it reads the frame from in, loads the plan
// under its ceiling, runs the outputs and Extra, and writes the weight and
// its peak to out. It returns the exit status.
func child(in io.Reader, out, errOut io.Writer) int {
	mb, err := strconv.Atoi(os.Getenv(ceilingEnv))
	if err != nil || mb < minChildCeilingMB || mb > maxChildCeilingMB {
		fmt.Fprintln(errOut, "bad probe ceiling")
		return 1
	}
	limit := Timeout
	if ms, err := strconv.ParseInt(os.Getenv(timeoutEnv), 10, 64); err == nil && ms > 0 {
		limit = time.Duration(ms) * time.Millisecond
	}
	if !noChildTimer {
		time.AfterFunc(limit+childGrace, func() {
			fmt.Fprintln(errOut, "probe timer expired")
			os.Exit(childExitTimer)
		})
	}
	stop := memguard.Start(uint64(mb)<<20, func(msg string) {
		fmt.Fprintln(errOut, msg)
		os.Exit(childExitCeiling)
	})
	defer stop()

	engine, name, data, companion, err := readFrame(in)
	if err != nil {
		fmt.Fprintln(errOut, "bad frame:", err)
		return 1
	}
	before := liveHeap()
	p, err := textout.LoadBytes(name, data, companion, engine)
	after := liveHeap()
	// The frame's bytes, counted by MaxHeldBytes, stay alive through both
	// measures so that they are not subtracted from the weight.
	runtime.KeepAlive(data)
	runtime.KeepAlive(companion)
	if err != nil {
		// The parent's own load reports the same error.
		fmt.Fprintln(out, 1, memguard.Peak())
		return 0
	}
	weight := int64(1)
	if after > before {
		weight = int64(after - before)
	}
	// Every row, so that no -top the tool is given does more.
	if err := textout.Text(io.Discard, p, math.MaxInt32); err != nil {
		fmt.Fprintln(errOut, "text output:", err)
		return 1
	}
	if err := textout.JSON(io.Discard, p); err != nil {
		fmt.Fprintln(errOut, "JSON output:", err)
		return 1
	}
	if Extra != nil {
		Extra(p, data)
	}
	fmt.Fprintln(out, weight, memguard.Peak())
	return 0
}

// liveHeap runs a collection and returns the live heap it marked.
func liveHeap() uint64 {
	runtime.GC()
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// readFrame reads the frame Check writes. Each length is checked against
// its limit before anything is allocated.
func readFrame(in io.Reader) (engine plan.Engine, name string, data, companion []byte, err error) {
	field := func(what string, limit uint64) ([]byte, error) {
		var b [8]byte
		if _, err := io.ReadFull(in, b[:]); err != nil {
			return nil, fmt.Errorf("%s length: %w", what, err)
		}
		n := binary.LittleEndian.Uint64(b[:])
		if n > limit {
			return nil, fmt.Errorf("%s of %d bytes, over the %d-byte limit", what, n, limit)
		}
		buf := make([]byte, n) // at most limit, checked above
		if _, err := io.ReadFull(in, buf); err != nil {
			return nil, fmt.Errorf("%s: %w", what, err)
		}
		return buf, nil
	}
	e, err := field("engine", maxEngineBytes)
	if err != nil {
		return
	}
	nm, err := field("name", MaxNameBytes)
	if err != nil {
		return
	}
	if data, err = field("plan", sqlserver.MaxPlanBytes); err != nil {
		return
	}
	var flag [1]byte
	if _, err = io.ReadFull(in, flag[:]); err != nil {
		return
	}
	switch flag[0] {
	case 0:
	case 1:
		if companion, err = field("companion", sqlserver.MaxCompanionBytes); err != nil {
			return
		}
	default:
		err = fmt.Errorf("companion flag %d, want 0 or 1", flag[0])
		return
	}
	// The frame must end here.
	if _, e := io.ReadFull(in, flag[:]); e == nil {
		err = errors.New("bytes after the frame")
		return
	}
	return plan.Engine(e), string(nm), data, companion, nil
}
