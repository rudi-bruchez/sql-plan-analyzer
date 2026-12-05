// Package testcorpus finds the plan files that tests read under testdata/plans.
package testcorpus

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// root returns the repository root, found from this source file's location.
func root(tb testing.TB) string {
	tb.Helper()
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		tb.Fatal("testcorpus: cannot locate the source file")
	}
	return filepath.Join(filepath.Dir(here), "..", "..")
}

// IsPlanFile reports whether a file name has a plan extension.
func IsPlanFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".sqlplan", ".sqplan", ".xml":
		return true
	}
	return false
}

// Dir returns the absolute directory testdata/plans/sqlserver.
func Dir(tb testing.TB) string {
	tb.Helper()
	return filepath.Join(root(tb), "testdata", "plans", "sqlserver")
}

// Provenance returns the paths listed in testdata/plans/PROVENANCE.tsv
// (relative to testdata/plans/sqlserver, slash separated).
func Provenance(tb testing.TB) []string {
	tb.Helper()
	return readTSV(tb, filepath.Join(root(tb), "testdata", "plans", "PROVENANCE.tsv"))
}

// ReadTSV returns the first column of every line of a provenance file.
func ReadTSV(tb testing.TB, path string) []string {
	tb.Helper()
	return readTSV(tb, path)
}

func readTSV(tb testing.TB, path string) []string {
	f, err := os.Open(path)
	if err != nil {
		tb.Fatalf("testcorpus: %v", err)
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) != 3 || cols[0] == "" || cols[1] == "" || cols[2] == "" {
			tb.Fatalf("testcorpus: %s: line %q does not have three tab-separated columns", path, line)
		}
		out = append(out, cols[0])
	}
	if err := sc.Err(); err != nil {
		tb.Fatalf("testcorpus: %v", err)
	}
	return out
}

// PlanPaths lists the plan files under dir, relative to dir, slash separated, sorted.
func PlanPaths(tb testing.TB, dir string) []string {
	tb.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !IsPlanFile(d.Name()) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		tb.Fatalf("testcorpus: %v", err)
	}
	sort.Strings(out)
	return out
}

// Diff returns the entries only in a and the entries only in b.
func Diff(a, b []string) (onlyA, onlyB []string) {
	inA := map[string]bool{}
	inB := map[string]bool{}
	for _, s := range a {
		inA[s] = true
	}
	for _, s := range b {
		inB[s] = true
	}
	for s := range inA {
		if !inB[s] {
			onlyA = append(onlyA, s)
		}
	}
	for s := range inB {
		if !inA[s] {
			onlyB = append(onlyB, s)
		}
	}
	sort.Strings(onlyA)
	sort.Strings(onlyB)
	return
}

// Files returns the absolute path of every plan file under
// testdata/plans/sqlserver, sorted. It fails the test when that set differs
// from PROVENANCE.tsv.
func Files(tb testing.TB) []string {
	tb.Helper()
	dir := Dir(tb)
	disk := PlanPaths(tb, dir)
	onlyDisk, onlyTSV := Diff(disk, Provenance(tb))
	if len(onlyDisk) > 0 || len(onlyTSV) > 0 {
		tb.Fatalf("testcorpus: files and PROVENANCE.tsv differ; only on disk: %v; only in the tsv: %v", onlyDisk, onlyTSV)
	}
	out := make([]string, len(disk))
	for i, r := range disk {
		out[i] = filepath.Join(dir, filepath.FromSlash(r))
	}
	return out
}

// Path returns the absolute path of one file, rel being relative to
// testdata/plans/sqlserver. It fails the test when the file is missing.
func Path(tb testing.TB, rel string) string {
	tb.Helper()
	p := filepath.Join(Dir(tb), filepath.FromSlash(rel))
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		tb.Fatalf("testcorpus: no plan file %s", rel)
	}
	return p
}

// Find returns the one plan file with the given base name. It fails the test
// when there are none or several.
func Find(tb testing.TB, base string) string {
	tb.Helper()
	var hits []string
	for _, f := range Files(tb) {
		if filepath.Base(f) == base {
			hits = append(hits, f)
		}
	}
	if len(hits) != 1 {
		tb.Fatalf("testcorpus: %d files named %s, want exactly 1: %v", len(hits), base, hits)
	}
	return hits[0]
}
