package main

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"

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
