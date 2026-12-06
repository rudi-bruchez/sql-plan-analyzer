package probe

import (
	"bytes"
	"errors"
	"os"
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
	ChildMain()
	os.Exit(m.Run())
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
// an error naming 1 s, within 8 s.
func TestHarmProbeTimeout(t *testing.T) {
	setTimeout(t, time.Second)
	data := testplans.SlowPlan()
	var err error
	testplans.WithinTime(t, 8*time.Second, func() {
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
