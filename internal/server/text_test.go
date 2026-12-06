package server

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

func textStatement(text, source string, offset int) *plan.Statement {
	st := plan.NewStatement()
	st.Text, st.TextSource, st.TextOffset = text, source, offset
	return st
}

// TestBatchTextSpans checks the statement positions the page receives:
// UTF-16 code units, so that an accented letter (two bytes, one unit) and
// an emoji (four bytes, two units) before a statement do not shift it.
func TestBatchTextSpans(t *testing.T) {
	// Without companion: the texts joined by a blank line; a statement
	// without text has no position.
	p := &plan.Plan{Statements: []*plan.Statement{
		textStatement("SELECT '😀é'", "plan", 0),
		textStatement("", "plan", 0),
		textStatement("SELECT 2", "plan", 0),
	}}
	text, spans := batchText(p)
	if want := "SELECT '😀é'\n\n\n\nSELECT 2"; text != want {
		t.Errorf("text %q, want %q", text, want)
	}
	if want := [][2]int{{0, 12}, {-1, -1}, {16, 24}}; !reflect.DeepEqual(spans, want) {
		t.Errorf("spans %v, want %v", spans, want)
	}

	// With a companion: the companion text; a statement the companion did
	// not match keeps the plan's text and has no position.
	comp := "-- é😀\nSELECT 1;\nSELECT 2;"
	p = &plan.Plan{CompanionText: comp, Statements: []*plan.Statement{
		textStatement("SELECT 1", "companion", strings.Index(comp, "SELECT 1")),
		textStatement("SELECT 3", "plan", 0),
	}}
	text, spans = batchText(p)
	if text != comp {
		t.Errorf("text %q, want the companion", text)
	}
	if want := [][2]int{{7, 15}, {-1, -1}}; !reflect.DeepEqual(spans, want) {
		t.Errorf("companion spans %v, want %v", spans, want)
	}
}

// TestPlanSummaryTextSpans reads a plan with its companion through the API:
// every statement the companion matched is found at its position in the
// text the Text tab receives, and the summary says where the text comes
// from.
func TestPlanSummaryTextSpans(t *testing.T) {
	ts := newTestServer(t)
	c, err := ts.reg.AddFile(testcorpus.Path(t, "lab/capture/batch_comments.sqlplan"))
	if err != nil || c.Plan == nil {
		t.Fatalf("batch_comments: %v", err)
	}
	body := ts.do(t, "GET", "/api/v1/plans/"+c.ID+"/text", ts.token, nil).Body.String()
	units := utf16.Encode([]rune(body))
	rec := ts.do(t, "GET", "/api/v1/plans/"+c.ID, ts.token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var ps PlanSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &ps); err != nil {
		t.Fatal(err)
	}
	if ps.TextSource != "companion" {
		t.Errorf("textSource %q, want companion", ps.TextSource)
	}
	located := 0
	for i, s := range ps.Statements {
		st := c.Plan.Statements[i]
		if s.TextStart < 0 {
			if st.TextSource == "companion" {
				t.Errorf("statement %d: from the companion but no position", i)
			}
			if s.PlanText != st.Text {
				t.Errorf("statement %d: planText %.60q, want the plan's text", i, s.PlanText)
			}
			continue
		}
		located++
		if s.TextEnd > len(units) || s.TextStart > s.TextEnd {
			t.Fatalf("statement %d: span [%d, %d] outside a text of %d units", i, s.TextStart, s.TextEnd, len(units))
		}
		if got := string(utf16.Decode(units[s.TextStart:s.TextEnd])); got != st.Text {
			t.Errorf("statement %d: text at [%d, %d] is %.60q, want %.60q", i, s.TextStart, s.TextEnd, got, st.Text)
		}
		if s.PlanText != "" {
			t.Errorf("statement %d: located, planText should be empty", i)
		}
	}
	// Statements 2 and 3; statement 1 is auto-parameterized, never matched.
	if located != 2 {
		t.Errorf("%d statements located in the companion text, want 2", located)
	}
	if ps.Statements[0].QueryHash != c.Plan.Statements[0].QueryHash {
		t.Errorf("queryHash %q, want %q", ps.Statements[0].QueryHash, c.Plan.Statements[0].QueryHash)
	}
}

// TestRawAsText: the XML tab reads a UTF-16 file as the parser reads it,
// as UTF-8 text; the plain /raw stays the file's bytes.
func TestRawAsText(t *testing.T) {
	ts := newTestServer(t)
	src, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := sqlserver.Decode(src)
	var le bytes.Buffer
	le.Write([]byte{0xFF, 0xFE})
	binary.Write(&le, binary.LittleEndian, utf16.Encode([]rune(string(src))))
	e, err := ts.reg.AddUpload("utf16.sqlplan", le.Bytes(), nil)
	if err != nil || e.Plan == nil {
		t.Fatalf("upload: %v", err)
	}
	rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID+"/raw?as=text", ts.token, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("status %d, Content-Type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if got := rec.Body.Bytes(); !bytes.Equal(got, want) || !bytes.HasPrefix(got, []byte("<ShowPlanXML")) {
		t.Errorf("as=text body %.80q, want the decoded plan", got)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != "" {
		t.Errorf("as=text Content-Disposition %q, want none", cd)
	}
	if raw := ts.do(t, "GET", "/api/v1/plans/"+e.ID+"/raw", ts.token, nil).Body.Bytes(); !bytes.Equal(raw, le.Bytes()) {
		t.Error("plain raw is not the file's bytes")
	}
	if rec := ts.do(t, "GET", "/api/v1/plans/"+e.ID+"/raw?as=html", ts.token, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("as=html status %d, want 400", rec.Code)
	}
}

// batchTextOld is batchText as it was in 1.0, a frozen 1.0 oracle: each
// statement's start measured from the start of the text. Not to be edited
// to follow the new code.
func batchTextOld(p *plan.Plan) (string, [][2]int) {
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
	for i, at := range bytesAt {
		if at[0] < 0 {
			spans[i] = at
			continue
		}
		start := utf16Len(text[:at[0]])
		spans[i] = [2]int{start, start + utf16Len(text[at[0]:at[1]])}
	}
	return text, spans
}

// manyStatements gives a plan of n statements of 100 characters, some
// holding an accented letter or an emoji, one in seven without text.
func manyStatements(n int) *plan.Plan {
	p := &plan.Plan{}
	for i := 0; i < n; i++ {
		s := fmt.Sprintf("SELECT %d, 'é😀' FROM t WHERE c = %d", i, i)
		s += strings.Repeat("x", 100-utf8.RuneCountInString(s))
		if i%7 == 3 {
			s = ""
		}
		p.Statements = append(p.Statements, textStatement(s, "plan", 0))
	}
	return p
}

// TestHarmBatchTextManyStatements: 20,000 statements of 100 characters.
// 1.0 measured each start from the start of the text (about 30 s); the
// spans are those of the 1.0 computation, compared on 2,000 statements of
// the same shape and on a companion, where 1.0 takes a fraction of a second.
func TestHarmBatchTextManyStatements(t *testing.T) {
	p := manyStatements(20000)
	var spans [][2]int
	testplans.WithinTime(t, 2*time.Second, func() { _, spans = batchText(p) })
	if spans[19999][0] < 0 {
		t.Errorf("last statement has no span")
	}
	small := manyStatements(2000)
	text, got := batchText(small)
	wantText, want := batchTextOld(small)
	if text != wantText || !reflect.DeepEqual(got, want) {
		t.Errorf("spans differ from 1.0 on 2,000 statements")
	}
	if !reflect.DeepEqual(spans[:2000], want) {
		t.Errorf("first 2,000 spans of 20,000 differ from 1.0")
	}
	var texts []string
	for _, st := range small.Statements {
		if st.Text != "" {
			texts = append(texts, st.Text)
		}
	}
	comp := &plan.Plan{Statements: small.Statements}
	for _, st := range comp.Statements {
		st.TextSource = "plan"
	}
	sqlserver.ApplyCompanion(comp, "-- é😀\n"+strings.Join(texts, ";\n"))
	text, got = batchText(comp)
	wantText, want = batchTextOld(comp)
	if text != wantText || !reflect.DeepEqual(got, want) {
		t.Errorf("companion spans differ from 1.0")
	}
}

// TestHarmBatchTextOverlap: a truncated statement whose match ends inside a
// bracketed name runs to the end of that name, past the start of the next
// statement: the spans overlap, and both are those of 1.0.
func TestHarmBatchTextOverlap(t *testing.T) {
	first := textStatement("SELECT foo", "plan", 0)
	first.TextTruncated = true
	second := textStatement("bar", "plan", 0)
	p := &plan.Plan{Statements: []*plan.Statement{first, second}}
	res := sqlserver.ApplyCompanion(p, "-- é\nSELECT [foobar]")
	for _, r := range res {
		if r.Status != sqlserver.CompanionMatched {
			t.Fatalf("statement %d: %q, want both matched", r.StatementIndex, r.Status)
		}
	}
	if end, start := first.TextOffset+len(first.Text), second.TextOffset; end <= start {
		t.Fatalf("first ends at %d, second starts at %d: no overlap to test (texts %q, %q)", end, start, first.Text, second.Text)
	}
	_, got := batchText(p)
	_, want := batchTextOld(p)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("spans %v, 1.0 gives %v", got, want)
	}
}

// TestHarmUploadCompanionOverLimit: a companion over MaxCompanionBytes is
// refused by AddUpload with a message naming the limit.
func TestHarmUploadCompanionOverLimit(t *testing.T) {
	data, err := os.ReadFile(testcorpus.Path(t, "lab/panel1/row_serial.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	r := NewRegistry("")
	_, err = r.AddUpload("row_serial.sqlplan", data, bytes.Repeat([]byte(" "), 16<<20+1))
	if err == nil || !strings.Contains(err.Error(), "16 MiB") {
		t.Errorf("err = %v, want a refusal naming 16 MiB", err)
	}
}
