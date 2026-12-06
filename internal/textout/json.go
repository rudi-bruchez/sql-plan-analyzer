package textout

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// JSON writes p as {"engine", "source", "statements": [...]} on one line
// followed by a newline, so that several plans make a JSON Lines stream.
// Each statement is marshaled exactly as the statement member of the API's
// statement response (spec 12), so the command line gives the API content
// minus layout. The statements are encoded one at a time, so that the whole
// document is never held; the bytes are those of encoding the plan whole.
func JSON(w io.Writer, p *plan.Plan) error {
	var buf bytes.Buffer
	if _, err := io.WriteString(w, `{"engine":`); err != nil {
		return err
	}
	if err := EncodeTo(w, &buf, p.Engine); err != nil {
		return err
	}
	if _, err := io.WriteString(w, `,"source":`); err != nil {
		return err
	}
	if err := EncodeTo(w, &buf, p.Source); err != nil {
		return err
	}
	if _, err := io.WriteString(w, `,"statements":[`); err != nil {
		return err
	}
	for i, st := range p.Statements {
		if i > 0 {
			if _, err := io.WriteString(w, ","); err != nil {
				return err
			}
		}
		if err := EncodeTo(w, &buf, st); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "]}\n")
	return err
}

// EncodeTo writes v to w as a json.Encoder writes it (HTML characters
// escaped) without the newline Encode appends, so that values encoded one
// after the other can make one document. The encoding goes through buf,
// reset first, which the caller reuses from one value to the next:
// json.Marshal would hold a second copy, and an Encoder writing straight to
// w would add a newline after each value.
func EncodeTo(w io.Writer, buf *bytes.Buffer, v any) error {
	buf.Reset()
	if err := json.NewEncoder(buf).Encode(v); err != nil {
		return err
	}
	_, err := w.Write(buf.Bytes()[:buf.Len()-1])
	return err
}
