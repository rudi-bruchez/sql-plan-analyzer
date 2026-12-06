package server

import (
	"strings"
	"unicode/utf8"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// batchText returns the text GET /api/v1/plans/{id}/text answers (the
// companion file when there is one, else the statement texts in order,
// separated by a blank line) and, for each statement, where its text lies
// in it: start and end in UTF-16 code units, the indexes of a JavaScript
// string, so that the Text tab and the text window can mark a statement
// without searching for it (spec 9.8). A statement whose text is not part
// of the batch text (none, or a statement the companion did not match) has
// [-1, -1].
func batchText(p *plan.Plan) (string, [][2]int) {
	spans := make([][2]int, len(p.Statements))
	bytesAt := make([][2]int, len(p.Statements))
	var text string
	if p.CompanionText != "" {
		text = p.CompanionText
		for i, st := range p.Statements {
			bytesAt[i] = [2]int{-1, -1}
			end := st.TextOffset + len(st.Text)
			if st.TextSource == "companion" && st.Text != "" && st.TextOffset >= 0 && end <= len(text) &&
				text[st.TextOffset:end] == st.Text {
				bytesAt[i] = [2]int{st.TextOffset, end}
			}
		}
	} else {
		var b strings.Builder
		for i, st := range p.Statements {
			if i > 0 {
				b.WriteString("\n\n")
			}
			bytesAt[i] = [2]int{-1, -1}
			if st.Text != "" {
				bytesAt[i] = [2]int{b.Len(), b.Len() + len(st.Text)}
			}
			b.WriteString(st.Text)
		}
		text = b.String()
	}
	// The starts are measured in one pass: a cursor advances from one start
	// to the next. A statement's end can pass the next one's start (a
	// truncated statement completed to the end of a bracketed name the next
	// one starts in), so the cursor moves over starts only, and each length
	// is measured on its own span. Starts do not decrease; should one, the
	// cursor starts again from the beginning.
	at0, units := 0, 0
	for i, at := range bytesAt {
		if at[0] < 0 {
			spans[i] = at
			continue
		}
		if at[0] < at0 {
			at0, units = 0, 0
		}
		units += utf16Len(text[at0:at[0]])
		at0 = at[0]
		spans[i] = [2]int{units, units + utf16Len(text[at[0]:at[1]])}
	}
	return text, spans
}

// utf16Len returns the length of s in UTF-16 code units. An invalid byte
// counts as one unit, as the browser's decoder turns it into U+FFFD.
func utf16Len(s string) int {
	n := 0
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
		s = s[size:]
	}
	return n
}
