// Package sqlserver reads SQL Server showplan XML into the plan model.
package sqlserver

import (
	"bytes"
	"encoding/binary"
	"errors"
	"regexp"
	"unicode/utf16"
	"unicode/utf8"
)

// MaxPlanBytes is the largest plan file read (spec section 6).
const MaxPlanBytes = 64 << 20

// ErrLimit is wrapped by Read when a plan passes one of the limits below.
// The error names the limit and its value.
var ErrLimit = errors.New("plan over a size limit")

// Limits on what one plan file may hold. Each is sized against the corpus
// (the 128 files under testdata/plans/sqlserver, measured 6 December 2026)
// and against the densest legitimate plan that fits in MaxPlanBytes, so that
// a real plan never meets one while a crafted one cannot make the tree or
// the model grow without bound.
const (
	// MaxElements is the number of XML elements in the file. Corpus
	// maximum 7,872; a legitimate 64 MiB plan at the corpus's densest 34
	// bytes per element holds at most about 1,970,000.
	MaxElements = 2_500_000
	// MaxAttributes is the number of attributes in the file, reachable only
	// spread over at least 400 elements (see MaxAttributesPerElement).
	// Corpus maximum 21,533. The densest element kind decides:
	// RunTimeCountersPerThread start tags run at 20.6 to 22.4 bytes per
	// attribute, so a high-DOP actual plan of 64 MiB holds at most about
	// 3,260,000, and this leaves 23 %.
	MaxAttributes = 4_000_000
	// MaxAttributeValue is the length in bytes of one attribute value.
	// Corpus maximum 3,999; a 60 MB StatementText measured minutes and
	// 2.4 GB in companion matching.
	MaxAttributeValue = 4 << 20
	// MaxDepth is the XML nesting depth, about 500 nested operators.
	// Corpus maximum 93 levels, 42 nested RelOp.
	MaxDepth = 1024
	// MaxOperators is the number of RelOp elements in the file. Corpus
	// maximum 125; a legitimate 64 MiB plan holds about 54,400 at the
	// corpus's densest 1,236 bytes per RelOp, and about 181,000 made of
	// one-operator statements of about 370 bytes each.
	MaxOperators = 200_000
	// MaxStatements is the number of statements of the model, each cursor
	// operation counting as one. Corpus maximum 42; a legitimate 64 MiB
	// plan at the corpus's densest 243 bytes per statement holds about
	// 276,000.
	MaxStatements = 300_000
	// MaxOperatorsPerStatement is the number of nodes of one statement.
	// Corpus maximum 125; a legitimate single-statement 64 MiB plan at
	// 1,236 bytes per RelOp holds about 54,400.
	MaxOperatorsPerStatement = 60_000
	// MaxCursorOperations is the number of Operation elements under all the
	// CursorPlans of one StmtCursor. Each operation copies all the cursor's
	// attributes into a statement of its own, so this bounds the copies.
	// Corpus maximum one CursorPlan of 2 operations.
	MaxCursorOperations = 16
	// MaxAttributesPerElement is the number of attributes of one start tag,
	// checked by the prescan before encoding/xml decodes the tag whole
	// (13,000,000 attributes on one element measured 1.8 GB of heap).
	// Corpus maximum 20.
	MaxAttributesPerElement = 10_000
	// MaxNameLength is the length in bytes of an element or attribute name,
	// checked by the prescan; it bounds every copy of a name the builder
	// makes. Corpus maximum 37.
	MaxNameLength = 1_024
)

// Bounds on the work and output of the passes that run after the tree is
// read. Each is far above what the corpus needs, so that a real plan never
// meets one, while a crafted plan of a few MB cannot make a pass run for
// minutes or produce hundreds of MB.
const (
	// MaxCompanionBytes is the largest companion .sql file read. Corpus
	// companions and real scripts are a few hundred KB; 16 MiB holds four
	// statements of MaxAttributeValue.
	MaxCompanionBytes = 16 << 20
	// CompanionScanBudget is the number of bytes ApplyCompanion may let
	// strings.Index scan, at least 64 per call: about 2 s at 2 GB/s. A
	// script matched in order spends about its own length once; a
	// legitimate 534 KB script of 5,000 statements beside 5,000 procedure
	// statements absent from it was charged about 1.1 GB. Past it, the
	// remaining statements are not found and keep the plan's text.
	CompanionScanBudget = 4 << 30
	// MaxJoinWork is the number of units of work the join tab may spend on
	// one statement: classes compared and ancestor steps when naming
	// instances, candidate readers, columns compared, and nodes and
	// elements visited for nested loops. Corpus maximum 378 units in one
	// statement (TestHarmJoinUnchanged checks it stays under a tenth of
	// the budget); a balanced tree of 8,192 scans of one table needs
	// hundreds of millions. Past it, a reader starts
	// its own class, a key resolves to no instance and a nested loops join
	// gets no edges.
	MaxJoinWork = 10_000_000
	// MaxJoinEdges is the number of join edges kept per statement. Corpus
	// maximum 16.
	MaxJoinEdges = 100_000
	// MaxExpressionReferences is the number of entries in all the
	// References and ReferencedBy lists of one statement's Expressions tab.
	// Each entry is a 16-byte string header over a shared name, so the count
	// bounds the memory held. Corpus maximum 135 (batch_hash_table_build);
	// the expression plan of 1,500 (2,250,000 entries) stays under it.
	MaxExpressionReferences = 3_000_000
	// MaxExpressionReferenceBytes is the JSON size of those entries, each
	// name as encoding/json writes it (quotes and escapes included) plus a
	// comma, which the count alone does not bound when names are long.
	// Corpus maximum 1,488 bytes.
	MaxExpressionReferenceBytes = 64 << 20
	// MaxFormattedPredicate is the length in bytes of the longest predicate
	// FormatPredicate formats; a longer one is shown as written. Corpus
	// maximum 623 bytes of raw predicate (3,999 for any attribute value).
	MaxFormattedPredicate = 64 << 10
	// MaxPredicateIndent is the number of parenthesis levels a formatted
	// predicate indents; deeper ones are written at that level. Without it
	// 32 levels measured a formatted text ten times the raw one.
	MaxPredicateIndent = 32
)

// ErrCompanionLimit is the refusal of a companion file over
// MaxCompanionBytes; it wraps ErrLimit.
var ErrCompanionLimit error = &limitError{msg: "companion file over the 16 MiB limit, refused"}

var prolog = regexp.MustCompile(`(?s)^\s*<\?xml.*?\?>`)

// Decode returns the plan as UTF-8 XML without its prolog. The encoding is
// detected from the bytes, as extract.py load_plan does, and the encoding the
// prolog declares is ignored: a plan re-saved by an editor is often UTF-8
// still declaring encoding="utf-16". Detection order: a byte order mark for
// UTF-16 LE, UTF-16 BE or UTF-8; then a zero second byte means UTF-16 LE
// without mark, a zero first byte UTF-16 BE without mark; anything else is
// UTF-8. Invalid sequences become the replacement character, as
// errors="replace" does there.
func Decode(raw []byte) ([]byte, error) {
	var text []byte
	switch {
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		text = fromUTF16(raw[2:], binary.LittleEndian)
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		text = fromUTF16(raw[2:], binary.BigEndian)
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		text = raw[3:]
	case len(raw) > 1 && raw[1] == 0:
		text = fromUTF16(raw, binary.LittleEndian)
	case len(raw) > 1 && raw[0] == 0:
		text = fromUTF16(raw, binary.BigEndian)
	default:
		text = raw
	}
	if !utf8.Valid(text) {
		text = bytes.ToValidUTF8(text, []byte(string(utf8.RuneError)))
	}
	if loc := prolog.FindIndex(text); loc != nil {
		text = text[loc[1]:]
	}
	return bytes.TrimSpace(text), nil
}

// fromUTF16 converts UTF-16 bytes to UTF-8. A trailing odd byte is dropped.
func fromUTF16(b []byte, order binary.ByteOrder) []byte {
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = order.Uint16(b[2*i:])
	}
	out := make([]byte, 0, len(units)+len(units)/2)
	for _, r := range utf16.Decode(units) {
		out = utf8.AppendRune(out, r)
	}
	return out
}
