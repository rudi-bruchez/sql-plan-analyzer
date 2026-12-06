package textout

import (
	"bytes"
	"encoding/json"
	"os"
	"runtime"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// oldJSONPlan and oldJSON are the 1.0 -format json, a frozen 1.0 oracle:
// the whole document encoded at once. Not to be edited to follow the new
// code.
type oldJSONPlan struct {
	Engine     plan.Engine       `json:"engine"`
	Source     string            `json:"source"`
	Statements []*plan.Statement `json:"statements"`
}

func oldJSON(b *bytes.Buffer, p *plan.Plan) error {
	doc := oldJSONPlan{Engine: p.Engine, Source: p.Source, Statements: p.Statements}
	if doc.Statements == nil {
		doc.Statements = []*plan.Statement{}
	}
	return json.NewEncoder(b).Encode(doc)
}

// heapWriter records the size of each Write and, at each one, the heap in
// use after two collections (encoding/json's pooled buffers survive one in
// sync.Pool's victim cache).
type heapWriter struct {
	sizes   []int
	total   int
	maxHeap uint64
}

func (w *heapWriter) Write(b []byte) (int, error) {
	w.sizes = append(w.sizes, len(b))
	w.total += len(b)
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	w.maxHeap = max(w.maxHeap, ms.HeapAlloc)
	return len(b), nil
}

// TestHarmJSONStreams: JSON writes the plan one statement at a time, never
// holding the whole document, and its bytes are those of 1.0's whole-plan
// encoding on every corpus plan.
func TestHarmJSONStreams(t *testing.T) {
	// Measured first: encoding/json pools a document-sized buffer that
	// survives a collection, so no whole-document encoding may run before.
	doc := testplans.Showplan(strings8(testplans.ScanStmt(4999)))
	p, err := LoadBytes("eight.sqlplan", doc, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := ms.HeapAlloc
	w := &heapWriter{}
	if err := JSON(w, p); err != nil {
		t.Fatal(err)
	}
	largest := 0
	for _, st := range p.Statements {
		b, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		largest = max(largest, len(b))
	}
	biggest := 0
	for _, s := range w.sizes {
		biggest = max(biggest, s)
	}
	t.Logf("document %d bytes in %d writes, largest write %d, largest statement %d, heap %d over the baseline", w.total, len(w.sizes), biggest, largest, int64(w.maxHeap)-int64(base))
	if biggest > largest+1024 {
		t.Errorf("a write of %d bytes, more than the largest statement (%d) plus 1 KiB", biggest, largest)
	}
	if w.maxHeap > base && w.maxHeap-base >= uint64(w.total/2) {
		t.Errorf("heap rose by %d bytes while writing, half the document is %d", w.maxHeap-base, w.total/2)
	}

	for _, f := range testcorpus.Files(t) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p, err := LoadBytes(f, data, nil, "")
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		var got, want bytes.Buffer
		if err := JSON(&got, p); err != nil {
			t.Fatal(err)
		}
		if err := oldJSON(&want, p); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Errorf("%s: JSON differs from 1.0 (%d bytes, 1.0 %d)", f, got.Len(), want.Len())
		}
	}
	var got, want bytes.Buffer
	empty := &plan.Plan{Engine: plan.EngineSQLServer, Source: "<empty> & \"quoted\""}
	_ = JSON(&got, empty)
	_ = oldJSON(&want, empty)
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Errorf("empty plan: %q, 1.0 gives %q", got.String(), want.String())
	}
}

// strings8 repeats a statement eight times.
func strings8(s string) string {
	b := make([]byte, 0, 8*len(s))
	for range 8 {
		b = append(b, s...)
	}
	return string(b)
}
