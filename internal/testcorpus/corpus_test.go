package testcorpus_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
)

func TestCorpusMatchesProvenance(t *testing.T) {
	dir := testcorpus.Dir(t)
	tsv := filepath.Join(dir, "..", "PROVENANCE.tsv")

	disk := testcorpus.PlanPaths(t, dir)
	onlyDisk, onlyTSV := testcorpus.Diff(disk, testcorpus.ReadTSV(t, tsv))
	if len(onlyDisk) > 0 || len(onlyTSV) > 0 {
		t.Errorf("sqlserver: only on disk %v; only in PROVENANCE.tsv %v", onlyDisk, onlyTSV)
	}

	pgDir := filepath.Join(dir, "..", "postgres")
	var pgDisk []string
	entries, err := os.ReadDir(filepath.Join(pgDir, "lab"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".json" {
			pgDisk = append(pgDisk, "lab/"+e.Name())
		}
	}
	onlyDisk, onlyTSV = testcorpus.Diff(pgDisk, testcorpus.ReadTSV(t, filepath.Join(pgDir, "PROVENANCE.tsv")))
	if len(onlyDisk) > 0 || len(onlyTSV) > 0 {
		t.Errorf("postgres: only on disk %v; only in PROVENANCE.tsv %v", onlyDisk, onlyTSV)
	}

	// Files applies the same check and must agree.
	if got := len(testcorpus.Files(t)); got != len(disk) {
		t.Errorf("Files returned %d paths, want %d", got, len(disk))
	}
}

func TestCorpusHasExpectedShapes(t *testing.T) {
	corpus := filepath.Join(testcorpus.Dir(t), "corpus")
	n := 0
	err := filepath.WalkDir(corpus, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 56 {
		t.Errorf("corpus has %d files, want 56", n)
	}
	if p := testcorpus.Find(t, "index_delete.sqplan"); filepath.Base(p) != "index_delete.sqplan" {
		t.Errorf("Find returned %s", p)
	}
}
