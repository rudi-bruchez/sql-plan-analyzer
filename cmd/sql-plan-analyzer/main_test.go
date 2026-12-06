package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/memguard"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/server"
)

// A command-line path that does not exist stays in the plan list as an
// entry with its error, so the page says what went wrong.
func TestServeListsMissingPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nosuchfile.sqlplan")
	reg := server.NewRegistry("")
	var stderr bytes.Buffer
	addArgs(context.Background(), reg, []string{missing}, false, &stderr)
	list := reg.List()
	if len(list) != 1 || list[0].Name != "nosuchfile.sqlplan" || list[0].Err == "" {
		t.Fatalf("plan list %+v, want one entry nosuchfile.sqlplan with its error", list)
	}
}

// ceilingPlan writes to dir a legitimate-shaped plan of one statement with
// 19,999 Table Scan RelOp under a Concatenation, each with the counters of
// 16 threads and an OutputList of 4 columns: inside every limit, and well
// over 256 MB once parsed.
func ceilingPlan(t *testing.T, dir string) string {
	t.Helper()
	const scans = 19999
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>
<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.5" Build="13.0.4001.0"><BatchSequence><Batch><Statements>
<StmtSimple StatementText="SELECT a FROM t UNION ALL SELECT a FROM t" StatementId="1" StatementCompId="1" StatementType="SELECT" StatementSubTreeCost="1" StatementEstRows="1">
<QueryPlan DegreeOfParallelism="16" CachedPlanSize="16" CompileTime="1" CompileCPU="1" CompileMemory="80">
<RelOp NodeId="0" PhysicalOp="Concatenation" LogicalOp="Concatenation" EstimateRows="1" EstimateIO="0" EstimateCPU="0" AvgRowSize="11" EstimatedTotalSubtreeCost="1" Parallel="0" EstimateRebinds="0" EstimateRewinds="0">
<OutputList><ColumnReference Column="Union1"/></OutputList>
<RunTimeInformation><RunTimeCountersPerThread Thread="0" ActualRows="1" ActualEndOfScans="1" ActualExecutions="1"/></RunTimeInformation>
<Concat>
`)
	for i := 1; i <= scans; i++ {
		fmt.Fprintf(&b, `<RelOp NodeId="%d" PhysicalOp="Table Scan" LogicalOp="Table Scan" EstimateRows="1" EstimateIO="0.003" EstimateCPU="0.0001" AvgRowSize="11" EstimatedTotalSubtreeCost="0.003" TableCardinality="1" Parallel="1" EstimateRebinds="0" EstimateRewinds="0">`, i)
		b.WriteString("<OutputList>")
		for c := range 4 {
			fmt.Fprintf(&b, `<ColumnReference Database="[db]" Schema="[dbo]" Table="[t]" Column="c%d"/>`, c)
		}
		b.WriteString("</OutputList><RunTimeInformation>")
		for th := range 16 {
			fmt.Fprintf(&b, `<RunTimeCountersPerThread Thread="%d" ActualRows="%d" ActualEndOfScans="1" ActualExecutions="1" ActualElapsedms="%d" ActualCPUms="%d"/>`, th, i, th, th)
		}
		b.WriteString(`</RunTimeInformation><TableScan Ordered="0" ForcedIndex="0" ForceScan="0" NoExpandHint="0"><DefinedValues><DefinedValue><ColumnReference Database="[db]" Schema="[dbo]" Table="[t]" Column="c0"/></DefinedValue></DefinedValues><Object Database="[db]" Schema="[dbo]" Table="[t]" IndexKind="Heap"/></TableScan></RelOp>
`)
	}
	b.WriteString("</Concat></RelOp></QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>\n")
	path := filepath.Join(dir, "ceiling.sqlplan")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// runCeiling runs the binary on plan with -format text and the given
// SPA_MEMORY_CEILING_MB, and returns its exit status and stderr.
func runCeiling(t *testing.T, bin, plan, mb string) (int, string, time.Duration) {
	t.Helper()
	cmd := exec.Command(bin, "-format", "text", plan)
	cmd.Env = append(os.Environ(), "SPA_MEMORY_CEILING_MB="+mb)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start)
	var ee *exec.ExitError
	switch {
	case err == nil:
		return 0, stderr.String(), elapsed
	case errors.As(err, &ee):
		return ee.ExitCode(), stderr.String(), elapsed
	}
	t.Fatalf("running %s: %v", bin, err)
	return 0, "", 0
}

// A legitimate-shaped plan that needs more than the ceiling stops the
// binary with status 3 and a message naming the ceiling and the file; the
// same plan under a 3 GiB ceiling loads.
func TestHarmCeilingProcess(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "sql-plan-analyzer")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	plan := ceilingPlan(t, dir)

	status, stderr, elapsed := runCeiling(t, bin, plan, "128")
	if status != 3 || !strings.Contains(stderr, "memory ceiling of 128 MiB") || !strings.Contains(stderr, "ceiling.sqlplan") {
		t.Errorf("SPA_MEMORY_CEILING_MB=128: status %d, stderr %q; want 3 and a message naming 128 MiB and ceiling.sqlplan", status, stderr)
	}
	if elapsed > 30*time.Second {
		t.Errorf("SPA_MEMORY_CEILING_MB=128: stopped after %v, want under 30 s", elapsed)
	}

	status, stderr, _ = runCeiling(t, bin, plan, "3072")
	if status != 0 {
		t.Errorf("SPA_MEMORY_CEILING_MB=3072: status %d, stderr %q; want 0", status, stderr)
	}
}

// SPA_MEMORY_CEILING_MB replaces the ceiling when it is an integer from
// MinCeilingMB to MaxCeilingMB; anything else keeps MemoryCeiling, with a
// warning unless the variable is empty.
func TestHarmCeilingEnv(t *testing.T) {
	for _, c := range []struct {
		value string
		want  uint64
		warn  bool
	}{
		{"abc", memguard.MemoryCeiling, true},
		{"0", memguard.MemoryCeiling, true},
		{"127", memguard.MemoryCeiling, true},
		{"", memguard.MemoryCeiling, false},
		{"128", 128 << 20, false},
		{"99999999999", memguard.MemoryCeiling, true},
	} {
		var warn bytes.Buffer
		getenv := func(k string) string {
			if k == "SPA_MEMORY_CEILING_MB" {
				return c.value
			}
			return ""
		}
		got := ceilingFromEnv(getenv, &warn)
		if got != c.want || (warn.Len() > 0) != c.warn {
			t.Errorf("SPA_MEMORY_CEILING_MB=%q: ceiling %d, warning %q; want %d, warning %v", c.value, got, warn.String(), c.want, c.warn)
		}
	}
}
