// Package layout places the operators of a statement on a plane. Go computes
// the coordinates so they are tested in Go and identical for every client; the
// page only draws them.
package layout

import "github.com/rudi-bruchez/sql-plan-analyzer/plan"

// Orientation tells where the root goes and which way the data flows.
type Orientation string

const (
	// RTL puts the root on the left and the children to its right; data flows
	// from right to left.
	RTL Orientation = "rtl"
	// TTB puts the root at the top and the children below it.
	TTB Orientation = "ttb"
)

// Size of a box.
const (
	NodeW = 140
	NodeH = 92
)

// Gaps between boxes: depthGap between two levels of the tree (room for the
// elbow of an edge), breadthGap between two boxes of the same level.
const (
	depthGap   = 48
	breadthGap = 16
)

// Box is the rectangle of one operator.
type Box struct {
	ID int     `json:"id"`
	X  float64 `json:"x"`
	Y  float64 `json:"y"`
	W  float64 `json:"w"`
	H  float64 `json:"h"`
}

// Edge joins a child to its parent (the data flow); Points is the polyline.
type Edge struct {
	From   int          `json:"from"`
	To     int          `json:"to"`
	Points [][2]float64 `json:"points"`
}

// Result is the layout of one statement.
type Result struct {
	Boxes  []Box   `json:"boxes"`
	Edges  []Edge  `json:"edges"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// contour is the extent of a subtree on the breadth axis, level by level, in
// the frame where the subtree's root starts at 0: top[d] and bot[d] are the
// smallest start and the largest end of the boxes d levels below the root.
type contour struct{ top, bot []float64 }

// merge places the subtrees side by side along the breadth axis, each one as
// close to the previous ones as their contours allow, and returns the offset
// of every subtree and the contour of the whole in the frame of the first.
func merge(subs []contour) (offs []float64, all contour) {
	offs = make([]float64, len(subs))
	all = subs[0]
	for i := 1; i < len(subs); i++ {
		c := subs[i]
		m := min(len(all.top), len(c.top))
		off := all.bot[0] + breadthGap - c.top[0]
		for d := 1; d < m; d++ {
			off = max(off, all.bot[d]+breadthGap-c.top[d])
		}
		offs[i] = off
		for d := 0; d < m; d++ {
			all.bot[d] = c.bot[d] + off
		}
		for d := m; d < len(c.top); d++ {
			all.top = append(all.top, c.top[d]+off)
			all.bot = append(all.bot, c.bot[d]+off)
		}
	}
	return offs, all
}

// Compute lays out the operator tree of st: a tidy tree where each subtree is
// packed against its siblings by its contour, so a short subtree slides under
// a tall one instead of waiting for a free row of a grid. A node with several
// children sits at the middle of the first and the last.
func Compute(st *plan.Statement, o Orientation) Result {
	res := Result{Boxes: []Box{}, Edges: []Edge{}}
	if st == nil || len(st.Nodes) == 0 {
		return res
	}
	n := len(st.Nodes)
	index := make(map[int]int, n)
	for i, nd := range st.Nodes {
		index[nd.ID] = i
	}
	kids := make([][]int, n)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = -1
	}
	for i, nd := range st.Nodes {
		for _, c := range nd.ChildIDs {
			if j, ok := index[c]; ok && j != i && parent[j] < 0 {
				parent[j] = i
				kids[i] = append(kids[i], j)
			}
		}
	}

	// Pre-order from the roots, with the depth of every node. A node no walk
	// reaches (a cycle in a malformed plan) becomes a root of its own.
	depth := make([]int, n)
	seen := make([]bool, n)
	order := make([]int, 0, n)
	var roots []int
	walk := func(r int) {
		stack := []int{r}
		seen[r] = true
		for len(stack) > 0 {
			v := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			order = append(order, v)
			for k := len(kids[v]) - 1; k >= 0; k-- {
				c := kids[v][k]
				if !seen[c] {
					seen[c] = true
					depth[c] = depth[v] + 1
					stack = append(stack, c)
				}
			}
		}
	}
	for i := range st.Nodes {
		if parent[i] < 0 {
			roots = append(roots, i)
			walk(i)
		}
	}
	for i := range st.Nodes {
		if !seen[i] {
			parent[i] = -1
			roots = append(roots, i)
			walk(i)
		}
	}

	depthSize, breadthSize := float64(NodeW), float64(NodeH)
	if o == TTB {
		depthSize, breadthSize = NodeH, NodeW
	}

	// Children before parents: the reverse of the pre-order.
	cont := make([]contour, n)
	rel := make([]float64, n) // start of a node on the breadth axis, relative to its parent
	for k := len(order) - 1; k >= 0; k-- {
		v := order[k]
		if len(kids[v]) == 0 {
			cont[v] = contour{top: []float64{0}, bot: []float64{breadthSize}}
			continue
		}
		subs := make([]contour, len(kids[v]))
		for i, c := range kids[v] {
			subs[i] = cont[c]
			cont[c] = contour{}
		}
		offs, all := merge(subs)
		mid := (offs[0] + offs[len(offs)-1]) / 2
		top := make([]float64, 1, len(all.top)+1)
		bot := make([]float64, 1, len(all.top)+1)
		bot[0] = breadthSize
		for d := range all.top {
			top = append(top, all.top[d]-mid)
			bot = append(bot, all.bot[d]-mid)
		}
		cont[v] = contour{top: top, bot: bot}
		for i, c := range kids[v] {
			rel[c] = offs[i] - mid
		}
	}

	// The roots (one, in a valid plan) stand side by side.
	start := make([]float64, n)
	if len(roots) > 1 {
		subs := make([]contour, len(roots))
		for i, r := range roots {
			subs[i] = cont[r]
		}
		offs, _ := merge(subs)
		for i, r := range roots {
			start[r] = offs[i]
		}
	}
	for _, v := range order {
		for _, c := range kids[v] {
			start[c] = start[v] + rel[c]
		}
	}
	lowest := start[0]
	for _, s := range start {
		lowest = min(lowest, s)
	}

	boxes := make([]Box, n)
	for i, nd := range st.Nodes {
		along := float64(depth[i]) * (depthSize + depthGap)
		across := start[i] - lowest
		b := Box{ID: nd.ID, W: NodeW, H: NodeH}
		if o == TTB {
			b.X, b.Y = across, along
		} else {
			b.X, b.Y = along, across
		}
		boxes[i] = b
		res.Width = max(res.Width, b.X+b.W)
		res.Height = max(res.Height, b.Y+b.H)
	}
	res.Boxes = boxes

	// An edge runs from the child to its parent, as the data does: out of the
	// child's side facing the parent, across the gap, into the parent.
	for i, p := range parent {
		if p < 0 {
			continue
		}
		c, q := boxes[i], boxes[p]
		var pts [][2]float64
		if o == TTB {
			mid := c.Y - depthGap/2
			pts = [][2]float64{{c.X + c.W/2, c.Y}, {c.X + c.W/2, mid}, {q.X + q.W/2, mid}, {q.X + q.W/2, q.Y + q.H}}
			if c.X == q.X {
				pts = [][2]float64{pts[0], pts[3]}
			}
		} else {
			mid := c.X - depthGap/2
			pts = [][2]float64{{c.X, c.Y + c.H/2}, {mid, c.Y + c.H/2}, {mid, q.Y + q.H/2}, {q.X + q.W, q.Y + q.H/2}}
			if c.Y == q.Y {
				pts = [][2]float64{pts[0], pts[3]}
			}
		}
		res.Edges = append(res.Edges, Edge{From: c.ID, To: q.ID, Points: pts})
	}
	return res
}
