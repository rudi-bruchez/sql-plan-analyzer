package textout

import (
	"encoding/json"
	"io"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// jsonPlan is the -format json document: each statement is marshaled exactly
// as the statement member of the API's statement response (spec 12), so the
// command line gives the API content minus layout.
type jsonPlan struct {
	Engine     plan.Engine       `json:"engine"`
	Source     string            `json:"source"`
	Statements []*plan.Statement `json:"statements"`
}

// JSON writes p as {"engine", "source", "statements": [...]} on one line
// followed by a newline, so that several plans make a JSON Lines stream.
func JSON(w io.Writer, p *plan.Plan) error {
	doc := jsonPlan{Engine: p.Engine, Source: p.Source, Statements: p.Statements}
	if doc.Statements == nil {
		doc.Statements = []*plan.Statement{}
	}
	return json.NewEncoder(w).Encode(doc)
}
