package sqlserver

import (
	"bytes"
	"strings"
	"unicode"
)

// FormatPredicate formats a showplan predicate as SQL (spec 9.5): brackets
// around plain names removed, a column reference reduced to alias.column
// ("... as [o].[c]" gives o.c), or to table.column when its table has no
// alias in aliases, and AND and OR each on a new line indented by two spaces
// per parenthesis level. aliases maps a table as Node.Object writes it
// ([db].[schema].[table]) to its alias, for the references the plan wrote
// without one. String literals and everything else are kept as written,
// CONVERT_IMPLICIT included.
//
// A raw predicate longer than MaxFormattedPredicate is returned as written,
// and so is one whose formatted text would be more than four times its
// length (deep parentheses, each line break indented).
func FormatPredicate(raw string, aliases map[string]string) string {
	if len(raw) > MaxFormattedPredicate {
		return raw
	}
	return formatPredicate(raw, aliasKeys(aliases))
}

// aliasKeys turns the aliases map of FormatPredicate into the lookup
// shortenNames reads, by the case-insensitive key of each table name.
func aliasKeys(aliases map[string]string) map[string]string {
	byKey := make(map[string]string, len(aliases))
	for k, v := range aliases {
		byKey[nameKey(splitName(k))] = unbracket(v)
	}
	return byKey
}

// formatPredicate is FormatPredicate with the lookup of aliasKeys already
// built, so that a statement builds it once for all its predicates.
func formatPredicate(raw string, byKey map[string]string) string {
	if len(raw) > MaxFormattedPredicate {
		return raw
	}
	out := breakLines(shortenNames(raw, byKey))
	if len(out) > 4*len(raw) {
		return raw
	}
	return out
}

type tokKind int

const (
	tokOther tokKind = iota
	tokString
	tokBracket
	tokWord
	tokDot
	tokSpace
)

type token struct {
	kind tokKind
	text string
}

// tokenize splits s into string literals, bracketed names, words, dots,
// spaces and single other characters.
func tokenize(s string) []token {
	var out []token
	r := []rune(s)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case c == '\'':
			j := i + 1
			for j < len(r) {
				if r[j] == '\'' {
					if j+1 < len(r) && r[j+1] == '\'' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			out = append(out, token{tokString, string(r[i:j])})
			i = j
		case c == '[':
			j := i + 1
			for j < len(r) {
				if r[j] == ']' {
					if j+1 < len(r) && r[j+1] == ']' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			out = append(out, token{tokBracket, string(r[i:j])})
			i = j
		case isWordRune(c):
			j := i
			for j < len(r) && isWordRune(r[j]) {
				j++
			}
			out = append(out, token{tokWord, string(r[i:j])})
			i = j
		case c == '.':
			out = append(out, token{tokDot, "."})
			i++
		case unicode.IsSpace(c):
			j := i
			for j < len(r) && unicode.IsSpace(r[j]) {
				j++
			}
			out = append(out, token{tokSpace, string(r[i:j])})
			i = j
		default:
			out = append(out, token{tokOther, string(c)})
			i++
		}
	}
	return out
}

func isWordRune(c rune) bool {
	return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '@' || c == '#' || c == '$'
}

func isName(t token) bool { return t.kind == tokBracket || t.kind == tokWord }

// chain reads a dotted name starting at tokens[i]; it returns its parts and
// the index after it.
func chain(toks []token, i int) ([]string, int) {
	parts := []string{toks[i].text}
	j := i + 1
	for j+1 < len(toks) && toks[j].kind == tokDot && isName(toks[j+1]) {
		parts = append(parts, toks[j+1].text)
		j += 2
	}
	return parts, j
}

// shortenNames rewrites every column reference of s.
func shortenNames(s string, aliases map[string]string) string {
	toks := tokenize(s)
	var b strings.Builder
	for i := 0; i < len(toks); {
		t := toks[i]
		if !isName(t) || (i > 0 && toks[i-1].kind == tokDot) {
			b.WriteString(t.text)
			i++
			continue
		}
		parts, j := chain(toks, i)
		// "<reference> as [alias].[column]": keep the alias form.
		if len(parts) > 1 {
			k := j
			if k < len(toks) && toks[k].kind == tokSpace {
				k++
			}
			if k+1 < len(toks) && toks[k].kind == tokWord && strings.EqualFold(toks[k].text, "as") && toks[k+1].kind == tokSpace && k+2 < len(toks) && isName(toks[k+2]) {
				ap, end := chain(toks, k+2)
				if len(ap) == 2 {
					b.WriteString(unbracket(ap[0]) + "." + unbracket(ap[1]))
					i = end
					continue
				}
			}
		}
		if len(parts) >= 3 {
			col := unbracket(parts[len(parts)-1])
			if a, ok := aliases[nameKey(parts[:len(parts)-1])]; ok && a != "" {
				b.WriteString(a + "." + col)
			} else {
				b.WriteString(unbracket(parts[len(parts)-2]) + "." + col)
			}
			i = j
			continue
		}
		for k, p := range parts {
			if k > 0 {
				b.WriteString(".")
			}
			b.WriteString(unbracket(p))
		}
		i = j
	}
	return b.String()
}

// breakLines puts AND and OR on new lines, indented by parenthesis level up
// to MaxPredicateIndent levels. The AND of a BETWEEN stays on its line. The
// spaces before a break are trimmed by truncating the output, never by
// copying it.
func breakLines(s string) string {
	toks := tokenize(s)
	b := make([]byte, 0, len(s)+len(s)/4)
	depth := 0
	between := map[int]bool{}
	for i, t := range toks {
		if t.kind == tokWord {
			up := strings.ToUpper(t.text)
			switch {
			case up == "BETWEEN":
				between[depth] = true
			case up == "AND" && between[depth]:
				between[depth] = false
			case (up == "AND" || up == "OR") && i > 0:
				b = bytes.TrimRight(b, " \t\r\n")
				b = append(b, '\n')
				for range min(depth, MaxPredicateIndent) + 1 {
					b = append(b, ' ', ' ')
				}
				b = append(b, t.text...)
				continue
			}
		}
		if t.kind == tokOther {
			switch t.text {
			case "(":
				depth++
			case ")":
				if depth > 0 {
					between[depth] = false
					depth--
				}
			}
		}
		b = append(b, t.text...)
	}
	return string(b)
}

// splitName splits a dotted, possibly bracketed, name into its parts.
func splitName(s string) []string {
	toks := tokenize(s)
	var parts []string
	for _, t := range toks {
		if isName(t) {
			parts = append(parts, t.text)
		}
	}
	return parts
}

// nameKey is the case-insensitive key of a dotted name, brackets removed.
func nameKey(parts []string) string {
	u := make([]string, len(parts))
	for i, p := range parts {
		u[i] = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(p, "["), "]"))
	}
	return strings.Join(u, ".")
}

// reserved lists T-SQL keywords that keep their brackets when used as
// names: without them [Or] would read as the operator and be broken onto a
// line of its own, and [Order] would not be valid SQL.
var reserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`ADD ALL ALTER AND ANY AS ASC BETWEEN BY CASE CHECK COLUMN
		CONSTRAINT CREATE CROSS CURRENT DEFAULT DELETE DESC DISTINCT DROP ELSE END ESCAPE
		EXCEPT EXISTS FOR FOREIGN FROM FULL GROUP HAVING IN INDEX INNER INSERT INTERSECT
		INTO IS JOIN KEY LEFT LIKE NOT NULL OF ON OPTION OR ORDER OUTER OVER PERCENT PIVOT
		PRIMARY PROCEDURE PUBLIC REFERENCES RIGHT SELECT SET SOME TABLE THEN TO TOP UNION
		UNIQUE UPDATE USER VALUES VIEW WHEN WHERE WITH`) {
		reserved[w] = true
	}
}

// unbracket removes the brackets of a name that does not need them: a
// regular identifier (letter, _, @ or # first; then letters, digits, _, @,
// # or $).
func unbracket(s string) string {
	if len(s) < 2 || s[0] != '[' || s[len(s)-1] != ']' {
		return s
	}
	in := s[1 : len(s)-1]
	if in == "" || reserved[strings.ToUpper(in)] {
		return s
	}
	for i, c := range in {
		ok := unicode.IsLetter(c) || c == '_' || c == '@' || c == '#' || (i > 0 && (unicode.IsDigit(c) || c == '$'))
		if !ok {
			return s
		}
	}
	return in
}
