package textout

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
)

// TestHarmCompanionOverLimit: a companion over MaxCompanionBytes beside a
// plan fails the load with a message naming the limit.
func TestHarmCompanionOverLimit(t *testing.T) {
	data, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "p.sqlplan")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	companion := append([]byte("SELECT 1;\n"), bytes.Repeat([]byte(" "), 16<<20+1-len("SELECT 1;\n"))...)
	if err := os.WriteFile(filepath.Join(dir, "p.sql"), companion, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = LoadEngine(path, "")
	if err == nil || !strings.Contains(err.Error(), "16 MiB") {
		t.Errorf("err = %v, want a refusal naming 16 MiB", err)
	}
}
