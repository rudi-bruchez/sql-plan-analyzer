package layout

import (
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

var orientations = []Orientation{RTL, TTB}

// statements parses every corpus and lab plan.
func statements(t *testing.T) map[string][]*plan.Statement {
	t.Helper()
	out := map[string][]*plan.Statement{}
	for _, path := range testcorpus.Files(t) {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		p, err := sqlserver.Read(f, path)
		f.Close()
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		out[path] = p.Statements
	}
	return out
}

// checkNoOverlap fails when two boxes intersect, or when an edge or a box
// does not match the statement.
func checkNoOverlap(t *testing.T, what string, st *plan.Statement, r Result) {
	t.Helper()
	if len(r.Boxes) != len(st.Nodes) {
		t.Fatalf("%s: %d boxes for %d nodes", what, len(r.Boxes), len(st.Nodes))
	}
	const eps = 1e-6
	for i, a := range r.Boxes {
		if a.X < -eps || a.Y < -eps || a.X+a.W > r.Width+eps || a.Y+a.H > r.Height+eps {
			t.Fatalf("%s: box %d outside %vx%v: %+v", what, a.ID, r.Width, r.Height, a)
		}
		for _, b := range r.Boxes[i+1:] {
			if a.X < b.X+b.W-eps && b.X < a.X+a.W-eps && a.Y < b.Y+b.H-eps && b.Y < a.Y+a.H-eps {
				t.Fatalf("%s: boxes %d and %d overlap: %+v %+v", what, a.ID, b.ID, a, b)
			}
		}
	}
	wantEdges := 0
	for _, n := range st.Nodes {
		if n.ParentID >= 0 {
			wantEdges++
		}
	}
	if len(r.Edges) != wantEdges {
		t.Fatalf("%s: %d edges, want %d", what, len(r.Edges), wantEdges)
	}
	for _, e := range r.Edges {
		if len(e.Points) < 2 {
			t.Fatalf("%s: edge %d to %d has %d points", what, e.From, e.To, len(e.Points))
		}
	}
}

func TestNoOverlapCorpus(t *testing.T) {
	all := statements(t)
	count := 0
	for path, sts := range all {
		for _, st := range sts {
			for _, o := range orientations {
				checkNoOverlap(t, path+" "+string(o), st, Compute(st, o))
				count++
			}
		}
	}
	if count == 0 {
		t.Fatal("no statement was laid out")
	}
}

// gridSize is the size of an SSMS-like layout: column = depth, row = rank of
// the first leaf of the subtree in pre-order, same box size and gaps.
func gridSize(st *plan.Statement, o Orientation) (w, h float64) {
	if len(st.Nodes) == 0 {
		return 0, 0
	}
	byID := map[int]*plan.Node{}
	for _, n := range st.Nodes {
		byID[n.ID] = n
	}
	maxDepth, leaves := 0, 0
	var walk func(n *plan.Node, depth int)
	walk = func(n *plan.Node, depth int) {
		if depth > maxDepth {
			maxDepth = depth
		}
		if len(n.ChildIDs) == 0 {
			leaves++
			return
		}
		for _, c := range n.ChildIDs {
			walk(byID[c], depth+1)
		}
	}
	walk(st.Nodes[0], 0)
	cols, rows := float64(maxDepth+1), float64(leaves)
	if o == TTB {
		return rows*(NodeW+breadthGap) - breadthGap, cols*(NodeH+depthGap) - depthGap
	}
	return cols*(NodeW+depthGap) - depthGap, rows*(NodeH+breadthGap) - breadthGap
}

func TestMoreCompactThanGrid(t *testing.T) {
	all := statements(t)
	for _, o := range orientations {
		var ours, grid float64
		for _, sts := range all {
			for _, st := range sts {
				if len(st.Nodes) == 0 {
					continue
				}
				r := Compute(st, o)
				ours += r.Width * r.Height
				w, h := gridSize(st, o)
				grid += w * h
			}
		}
		t.Logf("%s: layout %.0f, grid %.0f (%.1f%%)", o, ours, grid, 100*ours/grid)
		if ours <= 0 || !(ours < grid) {
			t.Errorf("%s: layout area %.0f is not below grid area %.0f", o, ours, grid)
		}
	}
}

// randomStatement builds a random tree of n nodes in pre-order, ids offset by
// 10 so that an id is never an index.
func randomStatement(n int, seed int64) *plan.Statement {
	rng := rand.New(rand.NewSource(seed))
	kids := make([][]int, n)
	for i := 1; i < n; i++ {
		p := rng.Intn(i)
		kids[p] = append(kids[p], i)
	}
	st := plan.NewStatement()
	order := make([]int, 0, n)
	var walk func(i int)
	walk = func(i int) {
		order = append(order, i)
		for _, c := range kids[i] {
			walk(c)
		}
	}
	walk(0)
	pos := make([]int, n)
	for k, i := range order {
		pos[i] = k
	}
	for _, i := range order {
		nd := &plan.Node{ID: pos[i] + 10, ParentID: -1}
		for _, c := range kids[i] {
			nd.ChildIDs = append(nd.ChildIDs, pos[c]+10)
		}
		st.Nodes = append(st.Nodes, nd)
	}
	for _, nd := range st.Nodes {
		for _, c := range nd.ChildIDs {
			st.Nodes[c-10].ParentID = nd.ID
		}
	}
	return st
}

func TestLayoutLargeSynthetic(t *testing.T) {
	st := randomStatement(5000, 42)
	for _, o := range orientations {
		start := time.Now()
		r := Compute(st, o)
		el := time.Since(start)
		if el > time.Second {
			t.Errorf("%s: 5000 nodes took %v", o, el)
		}
		t.Logf("%s: %v", o, el)
		checkNoOverlap(t, "synthetic "+string(o), st, r)
	}
}

func TestEmptyStatement(t *testing.T) {
	for _, o := range orientations {
		r := Compute(plan.NewStatement(), o)
		if len(r.Boxes) != 0 || len(r.Edges) != 0 || r.Width != 0 || r.Height != 0 {
			t.Errorf("%s: %+v", o, r)
		}
		if r.Boxes == nil || r.Edges == nil {
			t.Errorf("%s: nil slices would marshal as null", o)
		}
	}
	if r := Compute(nil, RTL); len(r.Boxes) != 0 {
		t.Errorf("nil statement: %+v", r)
	}
}
