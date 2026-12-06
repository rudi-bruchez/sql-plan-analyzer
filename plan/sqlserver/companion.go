package sqlserver

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// Companion statuses.
const (
	CompanionMatched           = "matched"
	CompanionNotFound          = "not found"
	CompanionAutoParameterized = "auto-parameterized"
)

// CompanionResult tells what happened to one statement when a companion
// .sql file was applied. Statements with no text, or no text left after
// normalization (comments only), and the operations of a cursor, have no
// result.
type CompanionResult struct {
	StatementIndex int
	Status         string
}

// ApplyCompanion matches the statements of p to the text of a companion .sql
// file (spec 9.8) and replaces the text of each matched statement with the
// companion's. Statements are searched in order, each search starting after
// the previous match, on normalized texts. An auto-parameterized statement
// is not searched: SQL Server rewrote its text. A statement not found keeps
// the plan's text and the next search still starts after the last match.
// The searches share CompanionScanBudget: once it is spent, the remaining
// statements are not found. A companion longer than math.MaxInt32 bytes
// (positions are kept as int32) leaves the plan unchanged.
func ApplyCompanion(p *plan.Plan, sqlText string) []CompanionResult {
	if len(sqlText) > math.MaxInt32 {
		return nil
	}
	p.CompanionText = sqlText
	c := normalize(sqlText)
	scan := &scanBudget{left: CompanionScanBudget}
	type hit struct {
		st         *plan.Statement
		start, end int // in c.text
		truncated  bool
	}
	var hits []hit
	var res []CompanionResult
	cursor := 0
	for _, st := range p.Statements {
		if st.Text == "" || st.Kind == "CursorOperation" {
			continue
		}
		if st.AutoParameterized {
			res = append(res, CompanionResult{st.Index, CompanionAutoParameterized})
			continue
		}
		needle := normalizeSQL(st.Text)
		if needle == "" {
			continue
		}
		if scan.left <= 0 {
			res = append(res, CompanionResult{st.Index, CompanionNotFound})
			continue
		}
		// A complete text matches only a whole statement of the companion:
		// an occurrence that continues past it is another statement. A
		// truncated text matches its first occurrence, as a prefix.
		start := -1
		if !st.TextTruncated {
			start = wholeOccurrence(c, sqlText, needle, cursor, scan)
		} else if k := scan.index(c.text[cursor:], needle); k >= 0 {
			start = cursor + k
		}
		if start < 0 {
			res = append(res, CompanionResult{st.Index, CompanionNotFound})
			continue
		}
		h := hit{st, start, start + len(needle), st.TextTruncated}
		hits = append(hits, h)
		cursor = h.end
		res = append(res, CompanionResult{st.Index, CompanionMatched})
	}
	// A complete text ends where its match ends. A truncated one runs to
	// the end of its statement in the companion: the next separator (a ; or
	// a GO line), or the start of the next match.
	for i, h := range hits {
		if !h.truncated {
			h.st.Text = sqlText[c.pos[h.start]:c.end[h.end-1]]
			h.st.TextOffset = int(c.pos[h.start])
			h.st.TextSource = "companion"
			continue
		}
		limit := len(c.text)
		if i+1 < len(hits) {
			limit = hits[i+1].start
		}
		stop := limit
		for q := h.end; q < limit; q++ {
			if c.sep[q] {
				stop = q
				break
			}
		}
		h.st.Text = sqlText[c.pos[h.start]:c.end[stop-1]]
		h.st.TextOffset = int(c.pos[h.start])
		h.st.TextSource = "companion"
		h.st.TextTruncated = false
	}
	return res
}

// scanBudget is what is left of CompanionScanBudget.
type scanBudget struct{ left int64 }

// index is strings.Index charged with what it scans: up to the end of the
// match, or the whole of s when there is none, and never less than 64
// bytes, since a near miss every few bytes makes calls, not bytes, the
// cost. It returns -1 without searching once the budget is spent.
func (b *scanBudget) index(s, needle string) int {
	if b.left <= 0 {
		return -1
	}
	k := strings.Index(s, needle)
	cost := int64(len(s))
	if k >= 0 {
		cost = int64(k + len(needle))
	}
	b.left -= max(cost, 64)
	return k
}

// wholeOccurrence returns the first occurrence of needle in c.text at or
// after from that is a whole statement: followed by a separator, the end of
// the text, or the start of another statement. It returns -1 when there is
// none or when the scan budget runs out.
func wholeOccurrence(c normalized, src, needle string, from int, scan *scanBudget) int {
	for from <= len(c.text) {
		k := scan.index(c.text[from:], needle)
		if k < 0 {
			return -1
		}
		start := from + k
		e := start + len(needle)
		if e == len(c.text) || c.sep[e] || statementStart(c, src, e) {
			return start
		}
		from = start + 1
	}
	return -1
}

// statementKeywords are the words a T-SQL statement can start with.
var statementKeywords = map[string]bool{
	"alter": true, "backup": true, "begin": true, "bulk": true, "close": true,
	"commit": true, "create": true, "dbcc": true, "deallocate": true,
	"declare": true, "delete": true, "deny": true, "drop": true, "end": true,
	"exec": true, "execute": true, "fetch": true, "grant": true, "if": true,
	"insert": true, "kill": true, "merge": true, "open": true, "print": true,
	"raiserror": true, "restore": true, "return": true, "revoke": true,
	"rollback": true, "save": true, "select": true, "set": true,
	"throw": true, "truncate": true, "update": true, "use": true,
	"waitfor": true, "while": true, "with": true,
}

// statementStart reports whether normalized position e starts a statement:
// something (whitespace or a comment) separates it from what precedes, and
// the source word there is a statement keyword. It is a heuristic for
// batches without ';', and it only decides where a whole occurrence of a
// complete text ends; it never extends a match.
func statementStart(c normalized, src string, e int) bool {
	if c.lit[e] || c.end[e-1] >= c.pos[e] {
		return false
	}
	w := int(c.pos[e])
	j := w
	for j < len(src) && isIdentByte(src[j]) {
		j++
	}
	return statementKeywords[strings.ToLower(src[w:j])]
}

func isIdentByte(b byte) bool {
	return b == '_' || b == '@' || b == '#' || b == '$' ||
		('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z') || ('0' <= b && b <= '9')
}

// normalizeSQL returns the form in which a statement is searched: comments
// removed (an open one to the end), whitespace removed, brackets around
// plain names removed, case folded, all outside string literals and quoted
// identifiers; then the separators around the statement and a leading
// parameter list, as Query Store writes it, removed.
func normalizeSQL(s string) string {
	n := normalize(s)
	t := n.text
	lit := n.lit
	t, lit = trimSeparators(t, lit)
	if strings.HasPrefix(t, "(@") {
		depth := 0
		for i := 0; i < len(t); i++ {
			if lit[i] {
				continue
			}
			if t[i] == '(' {
				depth++
			} else if t[i] == ')' {
				depth--
				if depth == 0 {
					t, lit = trimSeparators(t[i+1:], lit[i+1:])
					break
				}
			}
		}
	}
	return t
}

// trimSeparators removes leading and trailing semicolons.
func trimSeparators(t string, lit []bool) (string, []bool) {
	for len(t) > 0 && t[0] == ';' && !lit[0] {
		t, lit = t[1:], lit[1:]
	}
	for len(t) > 0 && t[len(t)-1] == ';' && !lit[len(t)-1] {
		t, lit = t[:len(t)-1], lit[:len(lit)-1]
	}
	return t, lit
}

// normalized is a normalized text with, for each of its bytes, the range of
// the source it comes from (int32: ApplyCompanion refuses a text longer
// than that, and the positions take half the memory), whether it is inside
// a literal or a quoted identifier, and whether it is a statement separator.
type normalized struct {
	text     string
	pos, end []int32
	lit, sep []bool
}

type normBuilder struct {
	b        strings.Builder
	pos, end []int32
	lit, sep []bool
}

func (nb *normBuilder) add(s string, from, to int, lit, sep bool) {
	nb.b.WriteString(s)
	for range len(s) {
		nb.pos = append(nb.pos, int32(from))
		nb.end = append(nb.end, int32(to))
		nb.lit = append(nb.lit, lit)
		nb.sep = append(nb.sep, sep)
	}
}

// verbatim adds s[from:to] unchanged, as a literal, byte for byte.
func (nb *normBuilder) verbatim(s string, from, to int) {
	for k := from; k < to; k++ {
		nb.add(s[k:k+1], k, k+1, true, false)
	}
}

func normalize(s string) normalized {
	var nb normBuilder
	i := 0
	for i < len(s) {
		if (i == 0 || s[i-1] == '\n') && goLine(s[i:]) {
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				j = len(s) - i
			}
			nb.add(";", i, i+j, false, true)
			i += j
			continue
		}
		ch := s[i]
		switch {
		case ch == '-' && strings.HasPrefix(s[i:], "--"):
			j := strings.IndexByte(s[i:], '\n')
			if j < 0 {
				return nb.done()
			}
			i += j
		case ch == '/' && strings.HasPrefix(s[i:], "/*"):
			// Block comments nest in T-SQL.
			depth := 0
			for i < len(s) {
				if strings.HasPrefix(s[i:], "/*") {
					depth++
					i += 2
				} else if strings.HasPrefix(s[i:], "*/") {
					depth--
					i += 2
					if depth == 0 {
						break
					}
				} else {
					i++
				}
			}
		case ch == '\'' || ch == '"':
			j := closeQuote(s, i, ch)
			nb.verbatim(s, i, j)
			i = j
		case ch == '[':
			j := closeQuote(s, i, ']')
			if s[j-1] == ']' && j-i >= 3 && plainName(s[i+1:j-1]) {
				nb.add(strings.ToLower(s[i+1:j-1]), i, j, false, false)
			} else {
				nb.verbatim(s, i, j)
			}
			i = j
		case ch == ';':
			nb.add(";", i, i+1, false, true)
			i++
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			if !unicode.IsSpace(r) {
				nb.add(string(unicode.ToLower(r)), i, i+size, false, false)
			}
			i += size
		}
	}
	return nb.done()
}

func (nb *normBuilder) done() normalized {
	return normalized{nb.b.String(), nb.pos, nb.end, nb.lit, nb.sep}
}

// closeQuote returns the offset just after the quote that closes the one
// opened at s[i] (a doubled closing quote is an escape), or len(s) when the
// text ends first.
func closeQuote(s string, i int, closer byte) int {
	for j := i + 1; j < len(s); j++ {
		if s[j] == closer {
			if j+1 < len(s) && s[j+1] == closer {
				j++
				continue
			}
			return j + 1
		}
	}
	return len(s)
}

// plainName reports whether a bracketed name needs no brackets.
func plainName(s string) bool {
	for k, r := range s {
		ok := unicode.IsLetter(r) || r == '_' || r == '#' || r == '@'
		if k > 0 {
			ok = ok || unicode.IsDigit(r) || r == '$'
		}
		if !ok {
			return false
		}
	}
	return s != ""
}

// goLine reports whether the line starting s is a batch separator: GO,
// optionally followed by a count and a comment.
func goLine(s string) bool {
	if j := strings.IndexByte(s, '\n'); j >= 0 {
		s = s[:j]
	}
	if k := strings.Index(s, "--"); k >= 0 {
		s = s[:k]
	}
	f := strings.Fields(s)
	if len(f) == 0 || len(f) > 2 || !strings.EqualFold(f[0], "go") {
		return false
	}
	if len(f) == 2 {
		for _, r := range f[1] {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}
