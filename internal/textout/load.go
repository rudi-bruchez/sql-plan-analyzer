// Package textout prints a computed plan as text or JSON (spec section 12)
// and loads plan files for the command line.
package textout

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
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
// an object with a Plan key (EXPLAIN (FORMAT JSON) output), the whole text
// being one valid JSON value. It reads tokens and never decodes a value
// whole: unmarshalling a 3.8 MiB array of zeros held 102 MiB. A text that
// is not an array of objects, or whose first object closes without a Plan
// key, is ruled out at that token, without reading further.
func isPostgresJSON(text []byte) bool {
	if longJSONToken(text, MaxJSONToken) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return false
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	for {
		tok, err := dec.Token()
		if err != nil || tok == json.Delim('}') {
			return false
		}
		key, ok := tok.(string)
		if !ok {
			return false
		}
		if key == "Plan" {
			break
		}
		if !skipJSONValue(dec) {
			return false
		}
	}
	// The rest must close the array and end the text, as json.Unmarshal of
	// the whole text required.
	for depth := 2; depth > 0; {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		switch tok {
		case json.Delim('['), json.Delim('{'):
			depth++
		case json.Delim(']'), json.Delim('}'):
			depth--
		}
	}
	_, err := dec.Token()
	return err == io.EOF
}

// MaxJSONToken bounds the length in bytes of one string or other scalar in
// a text whose engine is detected from its content: json.Decoder.Token
// builds each one whole, and a 60 MiB string allocated 188 MiB before any
// child process ran. EXPLAIN (FORMAT JSON) strings are names, expressions
// and filters; the longest token of the PostgreSQL corpus files is 98
// bytes (TestHarmDetectBoundedToken checks they are still detected).
const MaxJSONToken = 1 << 20

// longJSONToken reports whether text, read as JSON, holds a string or
// another scalar longer than limit bytes. It scans the bytes without
// allocating; it does not check the syntax, which the decoder does.
func longJSONToken(text []byte, limit int) bool {
	run := 0
	inString, escaped := false, false
	for _, c := range text {
		switch {
		case inString:
			run++
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
				run = 0
				continue
			}
		case c == '"':
			inString, run = true, 0
			continue
		case c == '[' || c == ']' || c == '{' || c == '}' || c == ',' || c == ':' ||
			c == ' ' || c == '\t' || c == '\n' || c == '\r':
			run = 0
			continue
		default:
			run++
		}
		if run > limit {
			return true
		}
	}
	return false
}

// skipJSONValue reads the next value of dec token by token, counting the
// depth of its arrays and objects, and reports whether it was valid.
func skipJSONValue(dec *json.Decoder) bool {
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		switch tok {
		case json.Delim('['), json.Delim('{'):
			depth++
		case json.Delim(']'), json.Delim('}'):
			depth--
		}
		if depth <= 0 {
			return depth == 0
		}
	}
}

// Admit, when set, is called by LoadBytes before it parses a plan of an
// engine it parses: it may refuse the plan, and otherwise returns the
// plan's weight, stored in Plan.Weight. main sets it to probe.Check, which
// runs the load in a child process first; it is nil in the child and by
// default.
var Admit func(name string, data, companion []byte, engine plan.Engine) (weight int64, err error)

// LoadBytes reads a plan from its bytes, applies the companion text when
// companion is non-nil, and runs the analysis rules on every statement.
// When Admit is set, a plan of an engine LoadBytes parses is first given
// to it, and its refusal is returned prefixed with name.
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
	var weight int64
	if Admit != nil {
		w, err := Admit(name, data, companion, engine)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		weight = w
	}
	p, err := sqlserver.Read(bytes.NewReader(data), name)
	if err != nil {
		return nil, err
	}
	p.Weight = weight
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
// The plan file is named by the user, so it is opened by path and a link is
// followed; its companion is looked up through a root opened on the plan's
// directory, so a companion that is a link is not read.
func LoadEngine(path string, engine plan.Engine) (*plan.Plan, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	data, err := ReadLimited(f, sqlserver.MaxPlanBytes)
	f.Close()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var companion []byte
	if root, err := os.OpenRoot(filepath.Dir(path)); err == nil {
		companion, err = CompanionIn(root, filepath.Base(path), path)
		root.Close()
		if err != nil {
			return nil, err
		}
	}
	return LoadBytes(path, data, companion, engine)
}

// LoadFolderEntry loads the plan file name of a folder through root, the
// folder opened once: a file that is a link, or that was swapped for one
// after the listing, is refused, and the folder renamed and replaced by a
// link does not redirect the read. source is the path the output names.
func LoadFolderEntry(root *os.Root, name, source string, engine plan.Engine) (*plan.Plan, error) {
	f, err := OpenIn(root, name)
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			return nil, &fs.PathError{Op: pe.Op, Path: source, Err: pe.Err}
		}
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	data, err := ReadLimited(f, sqlserver.MaxPlanBytes)
	f.Close()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	companion, err := CompanionIn(root, name, source)
	if err != nil {
		return nil, err
	}
	return LoadBytes(source, data, companion, engine)
}

// MaxFolderEntries caps the directory entries read from one folder, files
// of any kind together: a listing is read in chunks and refused past it,
// so that a folder of millions of names cannot fill memory before a single
// plan is read. The corpus folders hold at most a few hundred entries. It
// is a variable so tests can lower it.
var MaxFolderEntries = 100_000

// ReadDirIn lists the folder opened as root, in chunks of 1,024 entries,
// and returns its entries sorted by name (spec 11.3). Past MaxFolderEntries
// it stops with an error and returns no entry.
func ReadDirIn(root *os.Root) ([]fs.DirEntry, error) {
	d, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	var all []fs.DirEntry
	for {
		chunk, err := d.ReadDir(1024)
		all = append(all, chunk...)
		if len(all) > MaxFolderEntries {
			return nil, fmt.Errorf("folder holds more than %d entries, refused", MaxFolderEntries)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name() < all[j].Name() })
	return all, nil
}

// errNotRegular is the refusal of OpenIn for anything but a regular file.
var errNotRegular = errors.New("not a regular file")

// lstatIn is root.Lstat. It is a variable so that tests can simulate a
// file swapped between the check and the open.
var lstatIn = func(root *os.Root, name string) (os.FileInfo, error) {
	return root.Lstat(name)
}

// OpenIn opens the regular file name of the folder opened as root, for
// reading. A link, a FIFO or a device is refused: the name is checked with
// Lstat, opened without blocking (openFlags), and the file opened must be
// the one checked, so a swap between the two is refused too.
func OpenIn(root *os.Root, name string) (*os.File, error) {
	li, err := lstatIn(root, name)
	if err != nil {
		return nil, err
	}
	if !li.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "open", Path: name, Err: errNotRegular}
	}
	f, err := root.OpenFile(name, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || !os.SameFile(li, st) {
		f.Close()
		return nil, &fs.PathError{Op: "open", Path: name, Err: errNotRegular}
	}
	return f, nil
}

// CompanionIn reads the companion of the plan file name of the folder
// opened as root: the file of the same base name with the extension .sql
// (spec 9.8). A companion that is absent, or present but not a regular file
// (a link, a FIFO), gives nil and no error, as when there is none; so does
// one swapped between its check and its open. OpenIn is the check: a
// separate Lstat here would only look at the name before the open. source is the plan's path,
// for the messages. A companion over MaxCompanionBytes is refused with
// sqlserver.ErrCompanionLimit.
func CompanionIn(root *os.Root, name, source string) ([]byte, error) {
	ext := filepath.Ext(name)
	if strings.EqualFold(ext, ".sql") {
		return nil, nil
	}
	cname := strings.TrimSuffix(name, ext) + ".sql"
	f, err := OpenIn(root, cname)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	data, err := ReadLimited(f, sqlserver.MaxCompanionBytes)
	cp := strings.TrimSuffix(source, filepath.Ext(source)) + ".sql"
	var tl *tooLarge
	if errors.As(err, &tl) {
		return nil, fmt.Errorf("%s: %w", cp, sqlserver.ErrCompanionLimit)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", cp, err)
	}
	return data, nil
}

// tooLarge is the refusal of ReadLimited for a file over its limit.
type tooLarge struct{ limit int64 }

func (e *tooLarge) Error() string {
	return fmt.Sprintf("file over the %s limit, refused", memguard.FormatSize(uint64(e.limit)))
}

func (e *tooLarge) Unwrap() error { return sqlserver.ErrLimit }

// ReadLimited reads f, refusing more than limit bytes (sqlserver.MaxPlanBytes
// for a plan, sqlserver.MaxCompanionBytes for a companion). A regular file
// whose size is known is read into one buffer of that size, refused before
// any allocation when the size is over the limit: io.ReadAll's doubling
// would hold about 2.4 times the file at its peak. A file that shrank keeps
// the bytes read; one that grew while being read is refused. Anything else
// (a pipe, /dev/stdin, a process substitution, whose size is 0) is read
// through a reader limited to limit+1 bytes.
func ReadLimited(f *os.File, limit int64) ([]byte, error) {
	if st, err := f.Stat(); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
		size := st.Size()
		if size > limit {
			return nil, &tooLarge{limit}
		}
		buf := make([]byte, size) // at most limit, checked above
		n, err := io.ReadFull(f, buf)
		switch err {
		case nil:
		case io.EOF, io.ErrUnexpectedEOF:
			return buf[:n], nil
		default:
			return nil, err
		}
		var one [1]byte
		m, err := f.Read(one[:])
		if m > 0 {
			return nil, errors.New("file grew while being read, refused")
		}
		if err != nil && err != io.EOF {
			return nil, err
		}
		return buf, nil
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, &tooLarge{limit}
	}
	return data, nil
}
