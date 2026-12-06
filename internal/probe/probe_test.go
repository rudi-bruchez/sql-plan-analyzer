package probe

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// TestMain makes the test binary the child process: Check starts the
// binary it runs in. Extra is a stub that sleeps 3 s on a plan whose first
// statement text is SLEEP, so that a test can see the child run it.
func TestMain(m *testing.M) {
	Extra = func(p *plan.Plan, raw []byte) {
		if len(p.Statements) > 0 && p.Statements[0].Text == "SLEEP" {
			time.Sleep(3 * time.Second)
		}
	}
	// A child of these tests is stopped only by its parent's kill, so
	// that the tests see that kill.
	noChildTimer = true
	ChildMain()
	if os.Getenv(testParentEnv) != "" {
		testParent()
	}
	os.Exit(m.Run())
}

// testParentEnv makes the test binary act as a tool that starts a child on
// the slow plan and dies, without calling Stop, once the child runs.
const testParentEnv = "SPA_PROBE_TEST_PARENT"

// testParent is that tool: it prints the child's process ID and exits.
func testParent() {
	Timeout = time.Minute
	started = func(pid int) {
		fmt.Println(pid)
		// Die once the child has read its frame and is at work: dying
		// earlier would end the child through its truncated input.
		go func() {
			time.Sleep(time.Second)
			os.Exit(0)
		}()
	}
	Check("slow.sqlplan", testplans.SlowPlan(), nil, plan.EngineSQLServer)
	os.Exit(1)
}

// setTimeout sets Timeout for the test.
func setTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := Timeout
	Timeout = d
	t.Cleanup(func() { Timeout = old })
}

// setChildCeiling sets ChildCeilingMB for the test.
func setChildCeiling(t *testing.T, mb int) {
	t.Helper()
	old := ChildCeilingMB
	ChildCeilingMB = mb
	t.Cleanup(func() { ChildCeilingMB = old })
}

// setReserve sets Reserve for the test.
func setReserve(t *testing.T, f func() (uint64, uint64)) {
	t.Helper()
	old := Reserve
	Reserve = f
	t.Cleanup(func() { Reserve = old })
}

// TestHarmProbeAdmitsCorpus: ten corpus plans, chosen evenly through the
// sorted list, are admitted with a weight above 0.
func TestHarmProbeAdmitsCorpus(t *testing.T) {
	files := testcorpus.Files(t)
	step := len(files) / 10
	for i := range 10 {
		f := files[i*step]
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		w, err := Check(f, data, nil, plan.EngineSQLServer)
		if err != nil || w <= 0 {
			t.Errorf("%s: weight %d, error %v; want admitted with a weight above 0", f, w, err)
		}
	}
}

// TestHarmProbeTimeout: with a 1 s Timeout, the slow plan is refused with
// an error naming 1 s, within 5 s: the child, which ignores its own timer
// in these tests, is killed by Check.
func TestHarmProbeTimeout(t *testing.T) {
	setTimeout(t, time.Second)
	data := testplans.SlowPlan()
	var err error
	// Under Timeout plus childGrace, and the child ignores its own timer
	// (TestMain): only Check's kill can meet this bound.
	testplans.WithinTime(t, 5*time.Second, func() {
		_, err = Check("slow.sqlplan", data, nil, plan.EngineSQLServer)
	})
	if err == nil {
		t.Fatal("input admitted: check its shape")
	}
	if !strings.Contains(err.Error(), "1 s") || !errors.Is(err, ErrRefused) {
		t.Errorf("error %q, want a refusal naming 1 s", err)
	}
}

// TestHarmProbeMemory: with a child ceiling of 128 MiB, the slow plan,
// whose load alone passes it, is refused with an error naming 128 MiB.
func TestHarmProbeMemory(t *testing.T) {
	setChildCeiling(t, 128)
	_, err := Check("slow.sqlplan", testplans.SlowPlan(), nil, plan.EngineSQLServer)
	if err == nil {
		t.Fatal("input admitted: check its shape")
	}
	if !strings.Contains(err.Error(), "128 MiB") || !errors.Is(err, ErrRefused) {
		t.Errorf("error %q, want a refusal naming 128 MiB", err)
	}
}

// TestHarmProbeParseError: a plan that does not parse is admitted by the
// child (weight 1), so that the parent's own load reports the parse error,
// not a refusal.
func TestHarmProbeParseError(t *testing.T) {
	data := []byte("not xml")
	if _, err := Check("x.sqlplan", data, nil, plan.EngineSQLServer); err != nil {
		t.Fatalf("Check on a plan that does not parse: %v, want nil", err)
	}
	old := textout.Admit
	t.Cleanup(func() { textout.Admit = old })
	called := false
	textout.Admit = func(name string, data, companion []byte, engine plan.Engine) (int64, error) {
		called = true
		return Check(name, data, companion, engine)
	}
	_, err := textout.LoadBytes("x.sqlplan", data, nil, plan.EngineSQLServer)
	if !called {
		t.Error("LoadBytes did not call Admit")
	}
	if err == nil || errors.Is(err, ErrRefused) {
		t.Errorf("LoadBytes: %v, want the parse error", err)
	}
}

// TestHarmProbeReserve: under a 1 GiB ceiling (soft limit 768 MiB), the
// expression plan of 1,500 is refused while the parent holds 740 MiB, and
// admitted when it holds nothing, or when it reads 740 MiB first and
// nothing after its FreeOSMemory retry.
func TestHarmProbeReserve(t *testing.T) {
	data := testplans.ExpressionPlan(1500)
	const ceiling = 1 << 30
	setReserve(t, func() (uint64, uint64) { return 740 << 20, ceiling })
	if _, err := Check("e.sqlplan", data, nil, plan.EngineSQLServer); err == nil || !strings.Contains(err.Error(), "near its memory ceiling") || !errors.Is(err, ErrRefused) {
		t.Errorf("740 MiB held: %v, want a refusal naming near its memory ceiling", err)
	}
	setReserve(t, func() (uint64, uint64) { return 0, ceiling })
	if _, err := Check("e.sqlplan", data, nil, plan.EngineSQLServer); err != nil {
		t.Errorf("nothing held: %v, want admitted", err)
	}
	calls := 0
	setReserve(t, func() (uint64, uint64) {
		calls++
		if calls == 1 {
			return 740 << 20, ceiling
		}
		return 0, ceiling
	})
	if _, err := Check("e.sqlplan", data, nil, plan.EngineSQLServer); err != nil {
		t.Errorf("740 MiB held, then nothing after the retry: %v, want admitted", err)
	}
}

// TestHarmProbeWeight: the weight of the expression plan of 1,500, about
// 35 MiB, is between 30 and 40 MiB.
func TestHarmProbeWeight(t *testing.T) {
	w, err := Check("e.sqlplan", testplans.ExpressionPlan(1500), nil, plan.EngineSQLServer)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("weight %.2f MiB", float64(w)/(1<<20))
	if w < 30<<20 || w > 40<<20 {
		t.Errorf("weight %d (%.2f MiB), want between 30 and 40 MiB", w, float64(w)/(1<<20))
	}
}

// TestHarmExtraCovers: the child runs Extra. The stub sleeps 3 s on a plan
// whose first statement is SLEEP, so with a 1 s Timeout that plan is
// refused, while the same plan with another text is admitted.
func TestHarmExtraCovers(t *testing.T) {
	setTimeout(t, time.Second)
	data := testplans.Showplan(strings.Replace(testplans.Stmt(testplans.TableScan(0)), `StatementText="SELECT 1"`, `StatementText="SLEEP"`, 1))
	if !bytes.Contains(data, []byte(`"SLEEP"`)) {
		t.Fatal("the plan does not hold SLEEP")
	}
	if _, err := Check("sleep.sqlplan", data, nil, plan.EngineSQLServer); err == nil || !errors.Is(err, ErrRefused) {
		t.Errorf("SLEEP plan: %v, want refused (the child runs Extra)", err)
	}
	other := bytes.Replace(data, []byte(`"SLEEP"`), []byte(`"WAKE"`), 1)
	if _, err := Check("wake.sqlplan", other, nil, plan.EngineSQLServer); err != nil {
		t.Errorf("same plan without SLEEP: %v, want admitted", err)
	}
}

// TestHarmProbeReserveOverflow: a child peak near the uint64 maximum does
// not wrap around the sum with the tool's memory and pass the check.
func TestHarmProbeReserveOverflow(t *testing.T) {
	setReserve(t, func() (uint64, uint64) { return 5, 1 << 30 })
	if !tight(math.MaxUint64) {
		t.Error("peak 18446744073709551615 with 5 bytes held: not tight, want tight")
	}
	if tight(1 << 20) {
		t.Error("peak 1 MiB with 5 bytes held under 1 GiB: tight, want room")
	}
}

// TestHarmProbeFrameStrict: the child accepts the frame Check writes, and
// refuses one whose companion flag is neither 0 nor 1, or which is
// followed by more bytes.
func TestHarmProbeFrameStrict(t *testing.T) {
	good, err := io.ReadAll(frame("x.sqlplan", []byte("<a/>"), nil, plan.EngineSQLServer))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := readFrame(bytes.NewReader(good)); err != nil {
		t.Fatalf("the frame Check writes: %v, want accepted", err)
	}
	flag2 := bytes.Clone(good)
	flag2[len(flag2)-1] = 2
	if _, _, _, _, err := readFrame(bytes.NewReader(flag2)); err == nil {
		t.Error("companion flag 2: accepted, want refused")
	}
	junk := append(bytes.Clone(good), "trailing junk"...)
	if _, _, _, _, err := readFrame(bytes.NewReader(junk)); err == nil {
		t.Error("bytes after the frame: accepted, want refused")
	}
}

// gone reports, within d, whether the process pid has ended (no longer
// listed, or a zombie waiting for its reaper).
func gone(pid int, d time.Duration) bool {
	for end := time.Now().Add(d); ; {
		st, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil {
			return true
		}
		if f := strings.Fields(string(st[bytes.LastIndexByte(st, ')')+1:])); len(f) > 0 && f[0] == "Z" {
			return true
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestHarmProbeStop: Stop kills the child in flight, which ignores its own
// timer here, and Check refuses the plan at once.
func TestHarmProbeStop(t *testing.T) {
	setTimeout(t, time.Minute)
	t.Cleanup(resetStop)
	pids := make(chan int, 1)
	started = func(pid int) { pids <- pid }
	t.Cleanup(func() { started = nil })
	done := make(chan error, 1)
	go func() {
		_, err := Check("slow.sqlplan", testplans.SlowPlan(), nil, plan.EngineSQLServer)
		done <- err
	}()
	pid := <-pids
	time.Sleep(200 * time.Millisecond)
	Stop()
	select {
	case err := <-done:
		if err == nil || !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "stopping") {
			t.Errorf("Check after Stop: %v, want the refusal naming stopping", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Check did not return within 2 s of Stop")
	}
	if runtime.GOOS == "linux" && !gone(pid, time.Second) {
		if p, err := os.FindProcess(pid); err == nil {
			p.Kill()
		}
		t.Errorf("child %d still running after Stop", pid)
	}
	if _, err := Check("e.sqlplan", []byte("<a/>"), nil, plan.EngineSQLServer); err == nil {
		t.Error("Check after Stop: admitted, want refused")
	}
}

// TestHarmProbeParentDeath: on Linux, a child whose tool dies without
// calling Stop, a second after starting it, is killed by the kernel within
// a second, long before it would finish the slow plan (about 6 s here).
func TestHarmProbeParentDeath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the parent-death signal is Linux only")
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), testParentEnv+"=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("test parent: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("test parent printed %q", out)
	}
	if !gone(pid, time.Second) {
		if p, err := os.FindProcess(pid); err == nil {
			p.Kill()
		}
		t.Errorf("child %d still running 1 s after its parent died", pid)
	}
}

// TestHarmProbeChildName: on Linux, the child's command line, what ps
// lists, is ChildName, not /proc/self/exe.
func TestHarmProbeChildName(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	setTimeout(t, time.Minute)
	pids := make(chan int, 1)
	started = func(pid int) { pids <- pid }
	t.Cleanup(func() { started = nil })
	done := make(chan struct{})
	go func() {
		Check("slow.sqlplan", testplans.SlowPlan(), nil, plan.EngineSQLServer)
		close(done)
	}()
	pid := <-pids
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if p, err := os.FindProcess(pid); err == nil {
		p.Kill()
	}
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimRight(string(cmdline), "\x00"); got != ChildName {
		t.Errorf("child command line %q, want %q", got, ChildName)
	}
}
