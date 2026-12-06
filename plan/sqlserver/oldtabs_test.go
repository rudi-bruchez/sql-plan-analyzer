package sqlserver

// Frozen 1.0 oracle: the join tab's functions as they were in 1.0
// (tabs.go at 272dbb1), kept verbatim apart from the receiver type, the
// "old" prefix of the free functions and the tabs they write to, so that
// TestHarmJoinUnchanged can compare the budgeted, indexed join tab of 1.0.1
// with them on the corpus. Not to be edited to follow the new code.

import (
	"sort"
	"strconv"
	"strings"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

type oldTabCtx struct {
	st    *plan.Statement
	tabs  *plan.Tabs
	rel   map[*plan.Node]*elem
	op    map[*plan.Node]*elem
	obj   map[*plan.Node]*elem
	defs  map[string]*exprDef
	seen  map[plan.JoinEdge]bool
	names map[*plan.Node]string
	memo  map[string]memoCol
}

// reads reports whether n reads a table or an indexed view.
func (tc *oldTabCtx) reads(n *plan.Node) bool {
	return tc.obj[n] != nil && !writeOps[n.LogicalOp]
}

// instanceName is the name nameInstances gave n.
func (tc *oldTabCtx) instanceName(n *plan.Node) string {
	if name, ok := tc.names[n]; ok {
		return name
	}
	o := tc.obj[n]
	if a := o.str("Alias"); a != "" {
		return unbracket(a) + "#" + strconv.Itoa(n.ID)
	}
	return unbracket(o.str("Table")) + "#" + strconv.Itoa(n.ID)
}

// separated reports whether a join sets a and b against each other: their
// lowest common ancestor is a join and they sit under different children
// of it. The second and third children of an adaptive join are the two
// alternative inner sides, so they do not separate.
func (tc *oldTabCtx) separated(a, b *plan.Node) bool {
	under := map[*plan.Node]*plan.Node{} // ancestor of a -> its child toward a
	for prev, x := a, a.Parent; x != nil; prev, x = x, x.Parent {
		under[x] = prev
	}
	for prev, x := b, b.Parent; x != nil; prev, x = x, x.Parent {
		ca, ok := under[x]
		if !ok {
			continue
		}
		op := tc.op[x]
		if op == nil || !joinOps[op.name] {
			return false
		}
		ia, ib := childIndex(x, ca), childIndex(x, prev)
		if op.name == "AdaptiveJoin" && ia >= 1 && ib >= 1 {
			return false
		}
		return ia != ib
	}
	return false
}

// nameInstances names the table instances. Two nodes read the same
// instance when they read the same table under the same alias (or both
// without alias) and no join sets them against each other (the scan and
// the seek of an adaptive join). An instance is named by its alias when no
// other instance has that alias in the statement; otherwise, and without
// alias, by alias or table, "#", and the id of its first node. An alias
// reused in a CTE or view body read twice, or by two tables, thus gives
// distinct instances.
func (tc *oldTabCtx) nameInstances() {
	type class struct {
		nodes []*plan.Node
	}
	groups := map[string][]*class{}
	var order []string
	for _, n := range tc.st.Nodes {
		if !tc.reads(n) || n.Lookup {
			continue
		}
		o := tc.obj[n]
		key := "#" + lowerName(o.str("Table"))
		if a := o.str("Alias"); a != "" {
			key = "@" + lowerName(a)
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		var into *class
		for _, c := range groups[key] {
			first := c.nodes[0]
			if strings.EqualFold(n.Object, first.Object) && !tc.separated(first, n) {
				into = c
				break
			}
		}
		if into == nil {
			into = &class{}
			groups[key] = append(groups[key], into)
		}
		into.nodes = append(into.nodes, n)
	}
	for _, key := range order {
		cs := groups[key]
		for _, c := range cs {
			o := tc.obj[c.nodes[0]]
			name := unbracket(o.str("Alias"))
			if name == "" || len(cs) > 1 {
				base := name
				if base == "" {
					base = unbracket(o.str("Table"))
				}
				name = base + "#" + strconv.Itoa(c.nodes[0].ID)
			}
			for _, n := range c.nodes {
				tc.names[n] = name
			}
		}
	}
}

// matches reports whether a column reference names the table and alias n reads.
func (tc *oldTabCtx) matches(c colRef, n *plan.Node) bool {
	o := tc.obj[n]
	if o == nil || c.table == "" || lowerName(c.table) != lowerName(o.str("Table")) || lowerName(c.alias) != lowerName(o.str("Alias")) {
		return false
	}
	if c.schema != "" && o.str("Schema") != "" && lowerName(c.schema) != lowerName(o.str("Schema")) {
		return false
	}
	return c.db == "" || o.str("Database") == "" || lowerName(c.db) == lowerName(o.str("Database"))
}

// produces reports whether n outputs or defines column c.
func (tc *oldTabCtx) produces(n *plan.Node, c colRef) bool {
	var refs []*elem
	refs = append(refs, tc.rel[n].child("OutputList").all("ColumnReference")...)
	for _, dv := range tc.op[n].child("DefinedValues").all("DefinedValue") {
		refs = append(refs, dv.all("ColumnReference")...)
	}
	for _, r := range refs {
		if strings.EqualFold(unbracket(r.str("Column")), unbracket(c.column)) {
			return true
		}
	}
	return false
}

func oldSubtree(n *plan.Node) []*plan.Node {
	out := []*plan.Node{n}
	for _, c := range n.Children {
		out = append(out, oldSubtree(c)...)
	}
	return out
}

// instanceOf finds the table instance a column reference comes from: its
// alias when it has one, otherwise the node reading its table that outputs
// it, searched in scope first, then in the whole statement. Lookups are not
// instances of their own: they read the rows their seek found.
func (tc *oldTabCtx) instanceOf(c colRef, scope *plan.Node) (string, bool) {
	if c.table == "" {
		return "", false
	}
	for _, area := range [][]*plan.Node{oldSubtree(scope), tc.st.Nodes} {
		var first *plan.Node
		for _, n := range area {
			if !tc.reads(n) || n.Lookup || !tc.matches(c, n) {
				continue
			}
			if tc.produces(n, c) {
				return tc.instanceName(n), true
			}
			if first == nil {
				first = n
			}
		}
		if first != nil {
			return tc.instanceName(first), true
		}
	}
	// No reader of this table under this alias: the instance of the alias
	// when it has exactly one, otherwise none (the edge is dropped rather
	// than pointing at a name no instance has).
	if c.alias != "" {
		name := ""
		for _, n := range tc.st.Nodes {
			o := tc.obj[n]
			if o == nil || !tc.reads(n) || n.Lookup || lowerName(o.str("Alias")) != lowerName(c.alias) {
				continue
			}
			if name != "" && tc.instanceName(n) != name {
				return "", false
			}
			name = tc.instanceName(n)
		}
		if name != "" {
			return name, true
		}
	}
	return "", false
}

func oldDescendants(e *elem, name string) []*elem {
	var out []*elem
	var walk func(*elem)
	walk = func(x *elem) {
		for _, k := range x.kids {
			if k.name == name {
				out = append(out, k)
			}
			walk(k)
		}
	}
	if e != nil {
		walk(e)
	}
	return out
}

// scalarColumn returns the table column a scalar expression maps to: the
// expression reads exactly one table column, through computed values if
// need be (a1.time+(1), CONVERT_IMPLICIT(int,[x],0)), and no aggregate.
// Parameters (@p1) count as constants.
func (tc *oldTabCtx) scalarColumn(so *elem, scope *plan.Node, depth int) (mapped, bool) {
	if so == nil || depth > 16 || len(oldDescendants(so, "Aggregate")) > 0 {
		return mapped{}, false
	}
	var found []mapped
	for _, r := range oldDescendants(so, "ColumnReference") {
		c := readCol(r)
		switch {
		case c.table != "":
			found = append(found, mapped{c, scope})
		case strings.HasPrefix(c.column, "@"):
		default:
			m, ok := tc.exprColumn(c.column, depth+1)
			if !ok {
				return mapped{}, false
			}
			found = append(found, m)
		}
	}
	if len(found) == 0 {
		return mapped{}, false
	}
	for _, m := range found[1:] {
		if m.col.key() != found[0].col.key() {
			return mapped{}, false
		}
	}
	return found[0], true
}

// exprColumn maps a computed value to a table column through its definition.
func (tc *oldTabCtx) exprColumn(name string, depth int) (mapped, bool) {
	if r, ok := tc.memo[name]; ok {
		return r.m, r.ok
	}
	d := tc.defs[name]
	if d == nil || d.so == nil {
		return mapped{}, false
	}
	tc.memo[name] = memoCol{}
	m, ok := tc.scalarColumn(d.so, d.node, depth)
	tc.memo[name] = memoCol{m, ok}
	return m, ok
}

// endpoint resolves one join key: a table column gives its instance and
// name; a computed value that maps to a column gives that column; any other
// computed value is shown as itself, its name as instance and its text as
// column.
func (tc *oldTabCtx) endpoint(ref *elem, scope *plan.Node) (string, string, bool) {
	c := readCol(ref)
	if c.table != "" {
		inst, ok := tc.instanceOf(c, scope)
		return inst, unbracket(c.column), ok
	}
	if strings.HasPrefix(c.column, "@") {
		return "", "", false
	}
	if m, ok := tc.exprColumn(c.column, 0); ok {
		sc := m.scope
		if sc == nil {
			sc = scope
		}
		if inst, ok := tc.instanceOf(m.col, sc); ok {
			return inst, unbracket(m.col.column), true
		}
	}
	text := c.column
	if d := tc.defs[c.column]; d != nil && d.so != nil {
		text = d.so.str("ScalarString")
	}
	return c.column, text, true
}

// scalarEndpoint resolves a scalar expression to a table column, or fails.
func (tc *oldTabCtx) scalarEndpoint(so *elem, scope *plan.Node) (string, string, bool) {
	m, ok := tc.scalarColumn(so, scope, 0)
	if !ok {
		return "", "", false
	}
	sc := m.scope
	if sc == nil {
		sc = scope
	}
	inst, ok := tc.instanceOf(m.col, sc)
	return inst, unbracket(m.col.column), ok
}

func (tc *oldTabCtx) addEdge(n *plan.Node, li, lc, ri, rc string) {
	if li == "" || ri == "" || li == ri {
		return
	}
	e := plan.JoinEdge{LeftInstance: li, RightInstance: ri, LeftColumn: lc, RightColumn: rc, JoinKind: n.LogicalOp, NodeID: n.ID}
	if tc.seen[e] {
		return
	}
	tc.seen[e] = true
	tc.tabs.Joins = append(tc.tabs.Joins, e)
}

// joins fills the Join Diagram (9.7): the instances read, and the column
// pairs of hash keys, merge columns, and nested loops outer references
// against the inner side's seek predicates and predicates. The XML already
// shows a view as its base tables, and an indexed view read with NOEXPAND
// as the view, so no catalog is needed.
func (tc *oldTabCtx) joins() {
	st := tc.st
	have := map[string]bool{}
	for _, n := range st.Nodes {
		if tc.reads(n) && !n.Lookup {
			name := tc.instanceName(n)
			if !have[name] {
				have[name] = true
				tc.tabs.JoinInstances = append(tc.tabs.JoinInstances, plan.JoinInstance{Name: name, Table: n.Object, NodeID: n.ID})
			}
		}
	}
	for _, n := range st.Nodes {
		op := tc.op[n]
		if op == nil || len(n.Children) < 2 {
			continue
		}
		left, right := n.Children[0], n.Children[1]
		switch op.name {
		case "Hash", "AdaptiveJoin":
			tc.keyPairs(n, op.child("HashKeysBuild"), left, op.child("HashKeysProbe"), right)
		case "Merge":
			tc.keyPairs(n, op.child("OuterSideJoinColumns"), left, op.child("InnerSideJoinColumns"), right)
		case "NestedLoops":
			tc.nestedLoops(n, op, left, right)
		}
	}
}

// keyPairs pairs two key lists position by position.
func (tc *oldTabCtx) keyPairs(n *plan.Node, a *elem, as *plan.Node, b *elem, bs *plan.Node) {
	ka, kb := a.all("ColumnReference"), b.all("ColumnReference")
	if a == nil || b == nil || len(ka) != len(kb) {
		return
	}
	for i := range ka {
		li, lc, ok1 := tc.endpoint(ka[i], as)
		ri, rc, ok2 := tc.endpoint(kb[i], bs)
		if ok1 && ok2 {
			tc.addEdge(n, li, lc, ri, rc)
		}
	}
}

// refersTo reports whether a scalar expression reads a column of keys.
func oldRefersTo(so *elem, keys map[string]bool) bool {
	for _, r := range oldDescendants(so, "ColumnReference") {
		if keys[readCol(r).key()] {
			return true
		}
	}
	return false
}

// nestedLoops reads the join columns of a nested loops join: its outer
// references against the seek predicates and predicates of the inner side,
// and the comparisons of its own predicate. Lookups are skipped: they join a
// row to itself.
func (tc *oldTabCtx) nestedLoops(n *plan.Node, op *elem, outer, inner *plan.Node) {
	keys := map[string]bool{}
	for _, r := range op.child("OuterReferences").all("ColumnReference") {
		keys[readCol(r).key()] = true
	}
	if len(keys) > 0 {
		for _, m := range oldSubtree(inner) {
			mop := tc.op[m]
			if mop == nil || m.Lookup {
				continue
			}
			for _, rng := range oldSeekRanges(mop) {
				cols := rng.child("RangeColumns").all("ColumnReference")
				exprs := rng.child("RangeExpressions").all("ScalarOperator")
				for i := 0; i < len(cols) && i < len(exprs); i++ {
					if !oldRefersTo(exprs[i], keys) {
						continue
					}
					li, lc, ok1 := tc.scalarEndpoint(exprs[i], outer)
					ri, rc, ok2 := tc.endpoint(cols[i], m)
					if ok1 && ok2 {
						tc.addEdge(n, li, lc, ri, rc)
					}
				}
			}
			for _, cmp := range oldCompares(mop.child("Predicate")) {
				a, b := cmp[0], cmp[1]
				if oldRefersTo(b, keys) && !oldRefersTo(a, keys) {
					a, b = b, a
				}
				if !oldRefersTo(a, keys) || oldRefersTo(b, keys) {
					continue
				}
				li, lc, ok1 := tc.scalarEndpoint(a, outer)
				ri, rc, ok2 := tc.scalarEndpoint(b, m)
				if ok1 && ok2 {
					tc.addEdge(n, li, lc, ri, rc)
				}
			}
		}
	}
	// The join's own predicate: each operand is looked for on one side,
	// the first on the outer side and the second on the inner side, then
	// the other way round. Searching both in the join's whole subtree
	// would give one reader for both operands when the two sides read the
	// same table under the same alias.
	for _, cmp := range oldCompares(op.child("Predicate")) {
		for _, pair := range [][2]*elem{{cmp[0], cmp[1]}, {cmp[1], cmp[0]}} {
			li, lc, ok1 := tc.scalarEndpoint(pair[0], outer)
			ri, rc, ok2 := tc.scalarEndpoint(pair[1], inner)
			if ok1 && ok2 && li != ri {
				tc.addEdge(n, li, lc, ri, rc)
				break
			}
		}
	}
}

// seekRanges returns the seek ranges of an operator: the elements holding a
// RangeColumns child (Prefix, StartRange, EndRange), under SeekPredicates
// (index seeks) or directly under SeekPredicateNew (index spools).
func oldSeekRanges(op *elem) []*elem {
	var out []*elem
	for _, k := range op.kids {
		if k.name == "SeekPredicates" || k.name == "SeekPredicateNew" || k.name == "SeekPredicate" {
			out = append(out, oldRangesOf(k)...)
		}
	}
	return out
}

// rangesOf returns the elements under sp that hold a RangeColumns child.
func oldRangesOf(sp *elem) []*elem {
	var out []*elem
	var walk func(*elem)
	walk = func(e *elem) {
		for _, k := range e.kids {
			if k.child("RangeColumns") != nil {
				out = append(out, k)
			} else {
				walk(k)
			}
		}
	}
	if sp != nil {
		walk(sp)
	}
	return out
}

// compares returns the two operands of every comparison in a predicate,
// not looking inside a comparison.
func oldCompares(pred *elem) [][2]*elem {
	var out [][2]*elem
	var walk func(*elem)
	walk = func(e *elem) {
		for _, k := range e.kids {
			if k.name == "Compare" {
				if ops := k.all("ScalarOperator"); len(ops) == 2 {
					out = append(out, [2]*elem{ops[0], ops[1]})
				}
				continue
			}
			walk(k)
		}
	}
	if pred != nil {
		walk(pred)
	}
	return out
}

// expressions fills the Expressions tab and the definitions used to map
// join keys: every DefinedValue whose first column is computed (no table).
func (tc *oldTabCtx) expressions() {
	st := tc.st
	for _, n := range st.Nodes {
		op := tc.op[n]
		if op == nil {
			continue
		}
		for _, dv := range op.child("DefinedValues").all("DefinedValue") {
			refs := dv.all("ColumnReference")
			if len(refs) == 0 || refs[0].str("Table") != "" {
				continue
			}
			name := refs[0].str("Column")
			so := dv.child("ScalarOperator")
			e := plan.Expression{Name: name, NodeID: n.ID, References: []string{}, ReferencedBy: []string{}}
			var used []*elem
			if so != nil {
				e.Text = so.str("ScalarString")
				used = oldDescendants(so, "ColumnReference")
			} else {
				var parts []string
				for _, r := range refs[1:] {
					parts = append(parts, columnRef(r))
				}
				e.Text = strings.Join(parts, ", ")
			}
			used = append(used, refs[1:]...)
			have := map[string]bool{name: true}
			selfRef := false
			for _, r := range used {
				c := readCol(r)
				if c.table == "" && c.column == name {
					selfRef = true
				}
				if c.table == "" && !strings.HasPrefix(c.column, "@") && !have[c.column] {
					have[c.column] = true
					e.References = append(e.References, c.column)
				}
			}
			if selfRef {
				// A pass-through (Expr1056 = [Expr1056]) carries a value
				// defined below; it is not its definition.
				continue
			}
			if tc.defs[name] == nil {
				tc.defs[name] = &exprDef{node: n, refs: refs, so: so}
			}
			tc.tabs.Expressions = append(tc.tabs.Expressions, e)
		}
	}
	by := map[string]map[string]bool{}
	for _, e := range tc.tabs.Expressions {
		for _, r := range e.References {
			if by[r] == nil {
				by[r] = map[string]bool{}
			}
			by[r][e.Name] = true
		}
	}
	for i := range tc.tabs.Expressions {
		e := &tc.tabs.Expressions[i]
		for name := range by[e.Name] {
			e.ReferencedBy = append(e.ReferencedBy, name)
		}
		sort.Strings(e.ReferencedBy)
	}
}

// newTabCtx pairs the RelOp elements of qp with the statement's nodes,
// both in pre-order. It returns nil when they do not match.
func oldNewTabCtx(st *plan.Statement, qp *elem) *oldTabCtx {
	tc := &oldTabCtx{st: st, tabs: &plan.Tabs{}, rel: map[*plan.Node]*elem{}, op: map[*plan.Node]*elem{}, obj: map[*plan.Node]*elem{}, defs: map[string]*exprDef{}, seen: map[plan.JoinEdge]bool{}, names: map[*plan.Node]string{}, memo: map[string]memoCol{}}
	var els []*elem
	var walk func(*elem)
	walk = func(e *elem) {
		els = append(els, e)
		for _, c := range childRelOps(e) {
			walk(c)
		}
	}
	root := qp.child("RelOp")
	if root == nil {
		return nil
	}
	walk(root)
	if len(els) != len(st.Nodes) {
		return nil
	}
	for i, n := range st.Nodes {
		if els[i].intAttr("NodeId") != n.ID {
			return nil
		}
		tc.rel[n] = els[i]
		if op := operatorElem(els[i]); op != nil {
			tc.op[n] = op
			if o := op.child("Object"); o != nil {
				tc.obj[n] = o
			}
		}
	}
	tc.nameInstances()
	return tc
}
