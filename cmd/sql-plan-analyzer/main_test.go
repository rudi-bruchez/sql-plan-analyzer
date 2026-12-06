package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/memguard"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/server"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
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
		fmt.Fprintf(&b, `<RelOp NodeId="%d" PhysicalOp="Table Scan" LogicalOp="Table Scan" EstimateRows="1">`, i)
		b.WriteString("<OutputList>")
		for c := range 4 {
			fmt.Fprintf(&b, `<ColumnReference Column="c%d"/>`, c)
		}
		b.WriteString("</OutputList><RunTimeInformation>")
		for th := range 16 {
			fmt.Fprintf(&b, `<RunTimeCountersPerThread Thread="%d" ActualRows="%d" ActualExecutions="1" ActualElapsedms="%d" ActualCPUms="%d"/>`, th, i, th, th)
		}
		b.WriteString(`</RunTimeInformation><TableScan><Object Table="[t]"/></TableScan></RelOp>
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

// A legitimate-shaped plan whose analysis needs more than the child's
// ceiling (3/5 of the tool's: 76 MiB under 128 MiB) is refused by the child
// before the tool loads it: status 1 and a message naming 76 MiB and the
// file. The same plan under a 3 GiB ceiling loads.
func TestHarmCeilingProcess(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "sql-plan-analyzer")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	plan := ceilingPlan(t, dir)

	status, stderr, elapsed := runCeiling(t, bin, plan, "128")
	if status != 1 || !strings.Contains(stderr, "needed more than 76 MiB") || !strings.Contains(stderr, "ceiling.sqlplan") {
		t.Errorf("SPA_MEMORY_CEILING_MB=128: status %d, stderr %q; want 1 and a message naming 76 MiB and ceiling.sqlplan", status, stderr)
	}
	if elapsed > 30*time.Second {
		t.Errorf("SPA_MEMORY_CEILING_MB=128: stopped after %v, want under 30 s", elapsed)
	}

	status, stderr, _ = runCeiling(t, bin, plan, "3072")
	if status != 0 {
		t.Errorf("SPA_MEMORY_CEILING_MB=3072: status %d, stderr %q; want 0", status, stderr)
	}
}

// TestHarmCeilingExitWiring: the function the watchdog calls past the
// ceiling writes its message to stderr and exits with status 3. No process
// test reaches the tool's own stop any more, since the child refuses first.
func TestHarmCeilingExitWiring(t *testing.T) {
	oldExit, oldStderr := exit, os.Stderr
	t.Cleanup(func() { exit, os.Stderr = oldExit, oldStderr })
	code := -1
	exit = func(c int) { code = c }
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	os.Stderr = f
	ceilingExit("m")
	os.Stderr = oldStderr
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != "m" || code != 3 {
		t.Errorf("stderr %q, exit %d; want m and 3", data, code)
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
		got := memguard.CeilingFromEnv(getenv, &warn)
		if got != c.want || (warn.Len() > 0) != c.warn {
			t.Errorf("SPA_MEMORY_CEILING_MB=%q: ceiling %d, warning %q; want %d, warning %v", c.value, got, warn.String(), c.want, c.warn)
		}
	}
}

// symlink makes newname a link to oldname, skipping the test on Windows
// when links need a privilege the account lacks.
func symlink(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links unavailable: %v", err)
		}
		t.Fatal(err)
	}
}

// writePlan writes to path the corpus plan row_serial, with SECRET at the
// start of its statement text when secret is set.
func writePlan(t *testing.T, path string, secret bool) {
	t.Helper()
	data, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	if secret {
		data = []byte(strings.Replace(string(data), `StatementText="`, `StatementText="SECRET `, 1))
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestHarmFormatFolderSkipsSwap: -format on a folder reads its entries
// through the folder opened at listing: an entry replaced by a link to a
// SECRET plan after the listing is refused, and the folder renamed and
// replaced by a link to a SECRET folder redirects nothing.
func TestHarmFormatFolderSkipsSwap(t *testing.T) {
	for _, c := range []struct {
		name string
		swap func(t *testing.T, dir, secretDir string)
	}{
		{"entry replaced by a link", func(t *testing.T, dir, secretDir string) {
			if err := os.Remove(filepath.Join(dir, "b.sqlplan")); err != nil {
				t.Fatal(err)
			}
			symlink(t, filepath.Join(secretDir, "b.sqlplan"), filepath.Join(dir, "b.sqlplan"))
		}},
		{"folder replaced by a link", func(t *testing.T, dir, secretDir string) {
			if err := os.Rename(dir, dir+".old"); err != nil {
				t.Fatal(err)
			}
			symlink(t, secretDir, dir)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := t.TempDir()
			dir := filepath.Join(base, "plans")
			secretDir := filepath.Join(base, "secret")
			for _, d := range []string{dir, secretDir} {
				if err := os.Mkdir(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for _, n := range []string{"a.sqlplan", "b.sqlplan"} {
				writePlan(t, filepath.Join(dir, n), false)
				writePlan(t, filepath.Join(secretDir, n), true)
			}
			// The secret plans show SECRET when read.
			var probe bytes.Buffer
			run([]string{"-format", "text", secretDir}, &probe, io.Discard)
			if !strings.Contains(probe.String(), "SECRET") {
				t.Fatal("the secret plans do not show SECRET in the text output")
			}
			old := afterExpand
			t.Cleanup(func() { afterExpand = old })
			afterExpand = func() { c.swap(t, dir, secretDir) }
			var stdout, stderr bytes.Buffer
			run([]string{"-format", "text", dir}, &stdout, &stderr)
			if strings.Contains(stdout.String(), "SECRET") || strings.Contains(stderr.String(), "SECRET") {
				t.Errorf("the output holds SECRET; stderr %q", stderr.String())
			}
		})
	}
}

// TestHarmCommandLinePipe: a plan named on the command line that is a FIFO
// (as a process substitution gives) is read whole: same output as on the
// file, after the first line, which names the source.
func TestHarmCommandLinePipe(t *testing.T) {
	src := testcorpus.Path(t, "lab/panel1/row_par.sqlplan")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if !mkfifo(t, fifo) {
		t.Skip("no FIFO outside Unix")
	}
	bin := filepath.Join(dir, "sql-plan-analyzer")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	want, err := exec.Command(bin, "-format", "text", src).Output()
	if err != nil {
		t.Fatalf("-format text on the file: %v", err)
	}
	go func() {
		f, err := os.OpenFile(fifo, os.O_WRONLY, 0)
		if err != nil {
			return
		}
		f.Write(data)
		f.Close()
	}()
	cmd := exec.Command(bin, "-format", "text", fifo)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	got, err := cmd.Output()
	if err != nil {
		t.Fatalf("-format text on a FIFO: %v, stderr %q", err, stderr.String())
	}
	_, w, _ := strings.Cut(string(want), "\n")
	_, g, _ := strings.Cut(string(got), "\n")
	if g != w || len(g) == 0 {
		t.Errorf("output on the FIFO differs from the output on the file after the first line:\n%s\n---\n%s", g, w)
	}
}

// TestHarmEntryCapMessagePlural: the count of files skipped past the
// entry cap agrees with its noun, one file as several.
func TestHarmEntryCapMessagePlural(t *testing.T) {
	data, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	old := server.MaxEntries
	server.MaxEntries = 1
	t.Cleanup(func() { server.MaxEntries = old })
	for _, c := range []struct {
		files int
		want  string
	}{
		{2, "1 file beyond the 1-entry cap was skipped\n"},
		{3, "2 files beyond the 1-entry cap were skipped\n"},
	} {
		dir := t.TempDir()
		for i := range c.files {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("p%d.sqlplan", i)), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		reg := server.NewRegistry("")
		var stderr bytes.Buffer
		addArgs(context.Background(), reg, []string{dir}, false, &stderr)
		reg.Close()
		if stderr.String() != c.want {
			t.Errorf("%d files at a cap of 1: stderr %q, want %q", c.files, stderr.String(), c.want)
		}
	}
}
