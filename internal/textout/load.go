// Package textout prints a computed plan as text or JSON (spec section 12)
// and loads plan files for the command line.
package textout

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/memguard"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/analysis"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// ErrPostgresNotSupported is returned for a PostgreSQL plan, read from
// version 1.1 on.
var ErrPostgresNotSupported = errors.New("PostgreSQL plans are supported from version 1.1")

// ErrUnknownFormat is returned for a file that is neither a SQL Server nor a
// PostgreSQL plan.
var ErrUnknownFormat = errors.New("not a recognized plan file (neither SQL Server showplan XML nor PostgreSQL JSON)")

const showplanNamespace = "http://schemas.microsoft.com/sqlserver/2004/07/showplan"

// DetectEngine tells which engine a plan file comes from: by extension
// (.sqlplan, .sqplan and .xml SQL Server, .json PostgreSQL), then by content
// for any other extension (the showplan namespace, or a JSON array whose
// first object has a Plan key). It returns "" when neither matches.
func DetectEngine(name string, data []byte) plan.Engine {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".sqlplan", ".sqplan", ".xml":
		return plan.EngineSQLServer
	case ".json":
		return plan.EnginePostgres
	}
	text, err := sqlserver.Decode(data)
	if err != nil {
		return ""
	}
	if bytes.Contains(text, []byte(showplanNamespace)) {
		return plan.EngineSQLServer
	}
	if isPostgresJSON(text) {
		return plan.EnginePostgres
	}
	return ""
}

// isPostgresJSON reports whether text is a JSON array whose first element is
// an object with a Plan key (EXPLAIN (FORMAT JSON) output).
func isPostgresJSON(text []byte) bool {
	t := bytes.TrimSpace(text)
	if len(t) == 0 || t[0] != '[' {
		return false
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(t, &arr); err != nil || len(arr) == 0 {
		return false
	}
	var first map[string]json.RawMessage
	if err := json.Unmarshal(arr[0], &first); err != nil {
		return false
	}
	_, ok := first["Plan"]
	return ok
}

// LoadBytes reads a plan from its bytes, applies the companion text when
// companion is non-nil, and runs the analysis rules on every statement.
// An empty engine means detect it from name and data. The whole of it,
// parse and analysis, runs inside memguard.Loading, so that a ceiling stop
// names the plan.
func LoadBytes(name string, data, companion []byte, engine plan.Engine) (*plan.Plan, error) {
	defer memguard.Loading(name)()
	if engine == "" {
		engine = DetectEngine(name, data)
	}
	switch engine {
	case plan.EngineSQLServer:
	case plan.EnginePostgres:
		return nil, fmt.Errorf("%s: %w", name, ErrPostgresNotSupported)
	default:
		return nil, fmt.Errorf("%s: %w", name, ErrUnknownFormat)
	}
	p, err := sqlserver.Read(bytes.NewReader(data), name)
	if err != nil {
		return nil, err
	}
	// The load time: statistics are judged old against it (spec 9.6).
	now := time.Now()
	if companion != nil {
		// A .sql file saved by SSMS may be UTF-16 or carry a byte order
		// mark: Decode handles both (it strips an XML prolog, which a SQL
		// file does not start with).
		text, err := sqlserver.Decode(companion)
		if err != nil {
			return nil, fmt.Errorf("%s: companion file: %w", name, err)
		}
		sqlserver.ApplyCompanion(p, string(text))
	}
	for _, st := range p.Statements {
		st.Findings = analysis.Run(st)
		analysis.Annotate(st, now)
	}
	return p, nil
}

// Load reads the plan file at path and, when present, the companion file of
// the same base name with the extension .sql (spec 9.8), then calls
// LoadBytes with engine detection.
func Load(path string) (*plan.Plan, error) {
	return LoadEngine(path, "")
}

// LoadEngine is Load with an engine that overrides detection ("" detects).
func LoadEngine(path string, engine plan.Engine) (*plan.Plan, error) {
	data, err := readLimited(path)
	if err != nil {
		return nil, err
	}
	var companion []byte
	if ext := filepath.Ext(path); !strings.EqualFold(ext, ".sql") {
		cp := strings.TrimSuffix(path, ext) + ".sql"
		if st, err := os.Stat(cp); err == nil && st.Mode().IsRegular() {
			companion, err = readCompanion(cp)
			if err != nil {
				return nil, err
			}
		}
	}
	return LoadBytes(path, data, companion, engine)
}

// readCompanion reads at most MaxCompanionBytes+1 bytes of a companion
// file, and refuses a larger one with sqlserver.ErrCompanionLimit.
func readCompanion(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, sqlserver.MaxCompanionBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(data) > sqlserver.MaxCompanionBytes {
		return nil, fmt.Errorf("%s: %w", path, sqlserver.ErrCompanionLimit)
	}
	return data, nil
}

// readLimited reads at most MaxPlanBytes+1 bytes of a file, so that an
// oversized file is refused by the reader rather than held in memory whole.
func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, sqlserver.MaxPlanBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(data) > sqlserver.MaxPlanBytes {
		return nil, fmt.Errorf("%s: file over the 64 MiB limit, refused", path)
	}
	return data, nil
}
