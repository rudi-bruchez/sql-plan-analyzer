package sqlserver

import (
	"os"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// textPlan returns a plan whose statements have the given texts.
func textPlan(texts ...string) *plan.Plan {
	p := &plan.Plan{Engine: plan.EngineSQLServer}
	for i, txt := range texts {
		st := plan.NewStatement()
		st.Index = i
		st.Kind = "StmtSimple"
		st.Text = txt
		st.TextSource = "plan"
		p.Statements = append(p.Statements, st)
	}
	return p
}

// statusOf returns the companion status of statement i, or "" when the
// result list has none for it.
func statusOf(res []CompanionResult, i int) string {
	for _, r := range res {
		if r.StatementIndex == i {
			return r.Status
		}
	}
	return ""
}

func TestNormalizeKeepsLiterals(t *testing.T) {
	got := normalizeSQL("where name = 'a -- b' and id = 7")
	if !strings.Contains(got, "'a -- b'") {
		t.Errorf("literal lost: %q", got)
	}
	if !strings.Contains(got, "id=7") {
		t.Errorf("no id=7 in %q", got)
	}
}

func TestNormalizeOpenComment(t *testing.T) {
	if got := normalizeSQL("select 1 /* unfinished"); got != "select1" {
		t.Errorf("got %q, want select1", got)
	}
}

func TestCompanionTruncated(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/panel1/long_statement.sqlplan"))
	st := p.Statements[0]
	if !st.TextTruncated {
		t.Fatalf("statement 0 is not marked truncated (%d characters)", len(st.Text))
	}
	full := st.Text + ", 99999)"
	companion := full + "\n"
	res := ApplyCompanion(p, companion)
	if s := statusOf(res, 0); s != "matched" {
		t.Fatalf("status %q, want matched", s)
	}
	if st.TextSource != "companion" {
		t.Errorf("TextSource %q, want companion", st.TextSource)
	}
	if st.Text != full {
		t.Errorf("text length %d, want %d (the companion's statement)", len(st.Text), len(full))
	}
	if p.CompanionText != companion {
		t.Errorf("CompanionText not set to the whole file")
	}
	if st.TextTruncated {
		t.Errorf("TextTruncated still set after the companion gave the full text")
	}
}

func TestCompanionRepeatedInOrder(t *testing.T) {
	p := textPlan("SELECT a FROM t", "SELECT a FROM t", "SELECT a FROM t", "SELECT a FROM t", "SELECT a FROM t")
	// Five occurrences that normalize alike but differ as written.
	occ := []string{"SELECT a FROM t", "select a from t", "SELECT  a  FROM  t", "Select [a] From [t]", "select\n  a\nfrom t"}
	companion := strings.Join(occ, ";\n") + ";\n"
	res := ApplyCompanion(p, companion)
	for i, want := range occ {
		if s := statusOf(res, i); s != "matched" {
			t.Errorf("statement %d: status %q, want matched", i, s)
			continue
		}
		if got := p.Statements[i].Text; got != want {
			t.Errorf("statement %d: text %q, want %q", i, got, want)
		}
	}
}

func TestCompanionSkipsAutoParameterized(t *testing.T) {
	doc := `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.6" Build="16.0.4255.2"><BatchSequence><Batch><Statements>` +
		`<StmtSimple StatementId="1" StatementText="SELECT [x] FROM [dbo].[t] WHERE [x]=@1" StatementType="SELECT" StatementParameterizationType="2"/>` +
		`</Statements></Batch></BatchSequence></ShowPlanXML>`
	p, err := Read(strings.NewReader(doc), "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	// The companion holds the text in its plan form, so a search would find it.
	res := ApplyCompanion(p, "SELECT [x] FROM [dbo].[t] WHERE [x]=@1;\n")
	if s := statusOf(res, 0); s != "auto-parameterized" {
		t.Errorf("status %q, want auto-parameterized", s)
	}
	st := p.Statements[0]
	if st.Text != "SELECT [x] FROM [dbo].[t] WHERE [x]=@1" || st.TextSource != "plan" {
		t.Errorf("text changed: %q (%s)", st.Text, st.TextSource)
	}
}

func TestCompanionQueryStoreForm(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/capture/batch_comments.sqlplan"))
	raw, err := os.ReadFile(testcorpus.Path(t, "lab/capture/batch_comments_qs.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Statements) != 3 {
		t.Fatalf("%d statements, want 3", len(p.Statements))
	}
	res := ApplyCompanion(p, string(raw))
	if s := statusOf(res, 0); s != "auto-parameterized" {
		t.Errorf("statement 0: status %q, want auto-parameterized", s)
	}
	want := map[int]string{
		1: "SELECT CustomerId, COUNT(*) AS N FROM dbo.Orders WHERE CustomerId BETWEEN 10 AND 20 GROUP BY CustomerId",
		2: "SELECT TOP (5) OrderId, Amount FROM dbo.Orders ORDER BY Amount DESC",
	}
	for i := 1; i <= 2; i++ {
		if s := statusOf(res, i); s != "matched" {
			t.Errorf("statement %d: status %q, want matched", i, s)
			continue
		}
		if got := p.Statements[i].Text; got != want[i] {
			t.Errorf("statement %d: text %q, want %q", i, got, want[i])
		}
	}
}

func TestCompanionNotFoundContinues(t *testing.T) {
	p := textPlan("SELECT a FROM t1", "SELECT b FROM t2", "SELECT c FROM t3")
	res := ApplyCompanion(p, "select a from t1;\n-- t2 is gone\nselect c\nfrom t3;\n")
	if s := statusOf(res, 1); s != "not found" {
		t.Errorf("statement 1: status %q, want not found", s)
	}
	if p.Statements[1].Text != "SELECT b FROM t2" || p.Statements[1].TextSource != "plan" {
		t.Errorf("statement 1 text changed: %q", p.Statements[1].Text)
	}
	if s := statusOf(res, 2); s != "matched" {
		t.Errorf("statement 2: status %q, want matched", s)
	}
	if got := p.Statements[2].Text; got != "select c\nfrom t3" {
		t.Errorf("statement 2: text %q", got)
	}
}

// matchOne applies companion to a one-statement plan and returns the status
// and the statement's text.
func matchOne(text, companion string) (string, string) {
	p := textPlan(text)
	res := ApplyCompanion(p, companion)
	return statusOf(res, 0), p.Statements[0].Text
}

func TestCompanionPrefersWholeStatement(t *testing.T) {
	// The second occurrence is spelled differently, to tell which one matched.
	s, got := matchOne("SELECT a FROM t", "SELECT a FROM t2;\nselect a from t;")
	if s != "matched" || got != "select a from t" {
		t.Errorf("got %s %q, want matched \"select a from t\"", s, got)
	}
}

func TestCompanionNotExtendedPastText(t *testing.T) {
	// A complete text that the companion continues is another statement.
	s, got := matchOne("SELECT a FROM t", "SELECT a FROM t WHERE x = 1;")
	if s != "not found" || got != "SELECT a FROM t" {
		t.Errorf("got %s %q, want not found with the plan's text", s, got)
	}
}

func TestCompanionNoSemicolons(t *testing.T) {
	s, got := matchOne("SELECT a FROM t", "SELECT a FROM t\nPRINT 'done'\nUPDATE t SET a = 1\n")
	if s != "matched" || got != "SELECT a FROM t" {
		t.Errorf("got %s %q, want matched \"SELECT a FROM t\"", s, got)
	}
	// Without a separator, the start of the next statement ends a whole
	// occurrence: the second one here, not the longer first statement.
	s, got = matchOne("SELECT a FROM t", "SELECT a FROM t WHERE x = 1\nselect a from t\nPRINT 'done'\n")
	if s != "matched" || got != "select a from t" {
		t.Errorf("got %s %q, want matched \"select a from t\"", s, got)
	}
}

func TestCompanionParameterList(t *testing.T) {
	s, got := matchOne("(@1 int)SELECT a FROM t WHERE b = @1", "SELECT a FROM t WHERE b = @1;\n")
	if s != "matched" || got != "SELECT a FROM t WHERE b = @1" {
		t.Errorf("got %s %q, want matched without the parameter list", s, got)
	}
}
