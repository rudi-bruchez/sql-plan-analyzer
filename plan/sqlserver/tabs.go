package sqlserver

import (
	"sort"
	"strconv"
	"strings"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// computeTabs fills the formatted predicates and the tabs of spec 9.7 that
// come from the operator tree: Query Columns, Join Diagram, Expressions and
// Table I/O. Parameters and Missing indexes are statement values, read with
// the QueryPlan element. qp is nil for a statement without a query plan.
func computeTabs(st *plan.Statement, qp *elem) {
	st.Tabs = plan.NewTabs()
	formatPredicates(st)
	if qp == nil || len(st.Nodes) == 0 {
		return
	}
	// Table I/O needs only the nodes: computed even when the RelOp
	// elements cannot be paired with them.
	tableIO(st)
	tc := newTabCtx(st, qp)
	if tc == nil {
		return
	}
	tc.expressions()
	tc.queryColumns()
	tc.joins()
}

// formatPredicates fills Predicate.Formatted. A table gets an alias in the
// map only when every node that reads it uses that same alias.
func formatPredicates(st *plan.Statement) {
	aliases := map[string]string{}
	ambiguous := map[string]bool{}
	for _, n := range st.Nodes {
		if n.Object == "" {
			continue
		}
		a, seen := aliases[n.Object]
		switch {
		case !seen:
			aliases[n.Object] = n.Alias
		case a != n.Alias:
			ambiguous[n.Object] = true
		}
	}
	for obj := range ambiguous {
		delete(aliases, obj)
	}
	for _, n := range st.Nodes {
		for i := range n.Predicates {
			n.Predicates[i].Formatted = FormatPredicate(n.Predicates[i].Raw, aliases)
		}
	}
}

// colRef is a ColumnReference as written: database, schema, table and alias
// bracketed, column bare. A computed value (Expr1004) has no table.
type colRef struct{ db, schema, table, column, alias string }

func readCol(c *elem) colRef {
	return colRef{c.str("Database"), c.str("Schema"), c.str("Table"), c.str("Column"), c.str("Alias")}
}

func (c colRef) key() string {
	return strings.ToLower(c.db + "." + c.schema + "." + c.table + "." + c.alias + "." + unbracket(c.column))
}

func lowerName(s string) string { return strings.ToLower(strings.Trim(s, "[]")) }

// exprDef is where a computed value is defined.
type exprDef struct {
	node *plan.Node
	refs []*elem // the ColumnReference children of the DefinedValue
	so   *elem   // its ScalarOperator, nil for a list of sources (Concatenation)
}

type tabCtx struct {
	st   *plan.Statement
	rel  map[*plan.Node]*elem // RelOp element
	op   map[*plan.Node]*elem // operator element (IndexScan, Hash, ...)
	obj  map[*plan.Node]*elem // Object element of the operator
	defs map[string]*exprDef
	seen map[plan.JoinEdge]bool
	// names is the instance name of each node reading a table (lookups
	// excepted), set by nameInstances.
	names map[*plan.Node]string
	// memo caches exprColumn by name; an entry being computed is
	// present with ok false, which also stops a cycle.
	memo map[string]memoCol
}

type memoCol struct {
	m  mapped
	ok bool
}

// operatorElem returns the operator element of a RelOp, as relOp reads it.
func operatorElem(el *elem) *elem {
	for _, k := range el.kids {
		if k.name != "RelOp" && k.name != "RunTimeInformation" && k.name != "Warnings" && !relOpNonOperator[k.name] {
			return k
		}
	}
	return nil
}

// newTabCtx pairs the RelOp elements of qp with the statement's nodes,
// both in pre-order. It returns nil when they do not match.
func newTabCtx(st *plan.Statement, qp *elem) *tabCtx {
	tc := &tabCtx{st: st, rel: map[*plan.Node]*elem{}, op: map[*plan.Node]*elem{}, obj: map[*plan.Node]*elem{}, defs: map[string]*exprDef{}, seen: map[plan.JoinEdge]bool{}, names: map[*plan.Node]string{}, memo: map[string]memoCol{}}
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
		if int(els[i].num("NodeId")) != n.ID {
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

var writeOps = map[string]bool{"Insert": true, "Update": true, "Delete": true, "Merge": true}

// reads reports whether n reads a table or an indexed view.
func (tc *tabCtx) reads(n *plan.Node) bool {
	return tc.obj[n] != nil && !writeOps[n.LogicalOp]
}

// instanceName is the name nameInstances gave n.
func (tc *tabCtx) instanceName(n *plan.Node) string {
	if name, ok := tc.names[n]; ok {
		return name
	}
	o := tc.obj[n]
	if a := o.str("Alias"); a != "" {
		return unbracket(a) + "#" + strconv.Itoa(n.ID)
	}
	return unbracket(o.str("Table")) + "#" + strconv.Itoa(n.ID)
}

// joinOps are the operators whose children are joined to one another.
var joinOps = map[string]bool{"Hash": true, "Merge": true, "NestedLoops": true, "AdaptiveJoin": true}

// separated reports whether a join sets a and b against each other: their
// lowest common ancestor is a join and they sit under different children
// of it. The second and third children of an adaptive join are the two
// alternative inner sides, so they do not separate.
func (tc *tabCtx) separated(a, b *plan.Node) bool {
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
func (tc *tabCtx) nameInstances() {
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
func (tc *tabCtx) matches(c colRef, n *plan.Node) bool {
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
func (tc *tabCtx) produces(n *plan.Node, c colRef) bool {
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

func subtree(n *plan.Node) []*plan.Node {
	out := []*plan.Node{n}
	for _, c := range n.Children {
		out = append(out, subtree(c)...)
	}
	return out
}

// instanceOf finds the table instance a column reference comes from: its
// alias when it has one, otherwise the node reading its table that outputs
// it, searched in scope first, then in the whole statement. Lookups are not
// instances of their own: they read the rows their seek found.
func (tc *tabCtx) instanceOf(c colRef, scope *plan.Node) (string, bool) {
	if c.table == "" {
		return "", false
	}
	for _, area := range [][]*plan.Node{subtree(scope), tc.st.Nodes} {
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

func descendants(e *elem, name string) []*elem {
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

// mapped is the one table column a scalar expression stands for, with the
// node from which to look for its instance.
type mapped struct {
	col   colRef
	scope *plan.Node
}

// scalarColumn returns the table column a scalar expression maps to: the
// expression reads exactly one table column, through computed values if
// need be (a1.time+(1), CONVERT_IMPLICIT(int,[x],0)), and no aggregate.
// Parameters (@p1) count as constants.
func (tc *tabCtx) scalarColumn(so *elem, scope *plan.Node, depth int) (mapped, bool) {
	if so == nil || depth > 16 || len(descendants(so, "Aggregate")) > 0 {
		return mapped{}, false
	}
	var found []mapped
	for _, r := range descendants(so, "ColumnReference") {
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
func (tc *tabCtx) exprColumn(name string, depth int) (mapped, bool) {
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
func (tc *tabCtx) endpoint(ref *elem, scope *plan.Node) (string, string, bool) {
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
func (tc *tabCtx) scalarEndpoint(so *elem, scope *plan.Node) (string, string, bool) {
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

func (tc *tabCtx) addEdge(n *plan.Node, li, lc, ri, rc string) {
	if li == "" || ri == "" || li == ri {
		return
	}
	e := plan.JoinEdge{LeftInstance: li, RightInstance: ri, LeftColumn: lc, RightColumn: rc, JoinKind: n.LogicalOp, NodeID: n.ID}
	if tc.seen[e] {
		return
	}
	tc.seen[e] = true
	tc.st.Tabs.Joins = append(tc.st.Tabs.Joins, e)
}

// joins fills the Join Diagram (9.7): the instances read, and the column
// pairs of hash keys, merge columns, and nested loops outer references
// against the inner side's seek predicates and predicates. The XML already
// shows a view as its base tables, and an indexed view read with NOEXPAND
// as the view, so no catalog is needed.
func (tc *tabCtx) joins() {
	st := tc.st
	have := map[string]bool{}
	for _, n := range st.Nodes {
		if tc.reads(n) && !n.Lookup {
			name := tc.instanceName(n)
			if !have[name] {
				have[name] = true
				st.Tabs.JoinInstances = append(st.Tabs.JoinInstances, plan.JoinInstance{Name: name, Table: n.Object, NodeID: n.ID})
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
func (tc *tabCtx) keyPairs(n *plan.Node, a *elem, as *plan.Node, b *elem, bs *plan.Node) {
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
func refersTo(so *elem, keys map[string]bool) bool {
	for _, r := range descendants(so, "ColumnReference") {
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
func (tc *tabCtx) nestedLoops(n *plan.Node, op *elem, outer, inner *plan.Node) {
	keys := map[string]bool{}
	for _, r := range op.child("OuterReferences").all("ColumnReference") {
		keys[readCol(r).key()] = true
	}
	if len(keys) > 0 {
		for _, m := range subtree(inner) {
			mop := tc.op[m]
			if mop == nil || m.Lookup {
				continue
			}
			for _, rng := range seekRanges(mop) {
				cols := rng.child("RangeColumns").all("ColumnReference")
				exprs := rng.child("RangeExpressions").all("ScalarOperator")
				for i := 0; i < len(cols) && i < len(exprs); i++ {
					if !refersTo(exprs[i], keys) {
						continue
					}
					li, lc, ok1 := tc.scalarEndpoint(exprs[i], outer)
					ri, rc, ok2 := tc.endpoint(cols[i], m)
					if ok1 && ok2 {
						tc.addEdge(n, li, lc, ri, rc)
					}
				}
			}
			for _, cmp := range compares(mop.child("Predicate")) {
				a, b := cmp[0], cmp[1]
				if refersTo(b, keys) && !refersTo(a, keys) {
					a, b = b, a
				}
				if !refersTo(a, keys) || refersTo(b, keys) {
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
	for _, cmp := range compares(op.child("Predicate")) {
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
func seekRanges(op *elem) []*elem {
	var out []*elem
	for _, k := range op.kids {
		if k.name == "SeekPredicates" || k.name == "SeekPredicateNew" || k.name == "SeekPredicate" {
			out = append(out, rangesOf(k)...)
		}
	}
	return out
}

// rangesOf returns the elements under sp that hold a RangeColumns child.
func rangesOf(sp *elem) []*elem {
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
func compares(pred *elem) [][2]*elem {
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
func (tc *tabCtx) expressions() {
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
				used = descendants(so, "ColumnReference")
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
			st.Tabs.Expressions = append(st.Tabs.Expressions, e)
		}
	}
	by := map[string]map[string]bool{}
	for _, e := range st.Tabs.Expressions {
		for _, r := range e.References {
			if by[r] == nil {
				by[r] = map[string]bool{}
			}
			by[r][e.Name] = true
		}
	}
	for i := range st.Tabs.Expressions {
		e := &st.Tabs.Expressions[i]
		for name := range by[e.Name] {
			e.ReferencedBy = append(e.ReferencedBy, name)
		}
		sort.Strings(e.ReferencedBy)
	}
}

// queryColumns fills Query Columns: for each node reading a table, the
// columns it outputs and those its predicates read.
func (tc *tabCtx) queryColumns() {
	for _, n := range tc.st.Nodes {
		if !tc.reads(n) {
			continue
		}
		op := tc.op[n]
		var refs []*elem
		refs = append(refs, tc.rel[n].child("OutputList").all("ColumnReference")...)
		for _, dv := range op.child("DefinedValues").all("DefinedValue") {
			refs = append(refs, dv.all("ColumnReference")...)
		}
		for _, k := range []string{"SeekPredicates", "Predicate"} {
			refs = append(refs, descendants(op.child(k), "ColumnReference")...)
		}
		have := map[string]bool{}
		for _, r := range refs {
			c := readCol(r)
			col := unbracket(c.column)
			if !tc.matches(c, n) || have[strings.ToLower(col)] {
				continue
			}
			have[strings.ToLower(col)] = true
			tc.st.Tabs.QueryColumns = append(tc.st.Tabs.QueryColumns, plan.QueryColumn{
				Column: col, Table: n.Object, Alias: n.Alias, NodeID: n.ID, Index: n.Index, FromLookup: n.Lookup, EstRows: n.EstRows,
			})
		}
	}
}

// tableIO sums the reads of the nodes of each object, on actual plans only.
func tableIO(st *plan.Statement) {
	if st.Type == plan.PlanEstimated {
		return
	}
	idx := map[string]int{}
	add := func(dst *float64, v *float64) {
		if v != nil {
			*dst += *v
		}
	}
	for _, n := range st.Nodes {
		if n.Object == "" {
			continue
		}
		if n.LogicalReads == nil && n.PhysicalReads == nil && n.ReadAheadReads == nil && n.LobLogicalReads == nil && n.SegmentReads == nil && n.SegmentSkips == nil {
			continue
		}
		i, ok := idx[n.Object]
		if !ok {
			i = len(st.Tabs.TableIO)
			idx[n.Object] = i
			st.Tabs.TableIO = append(st.Tabs.TableIO, plan.TableIO{Object: n.Object})
		}
		t := &st.Tabs.TableIO[i]
		add(&t.LogicalReads, n.LogicalReads)
		add(&t.PhysicalReads, n.PhysicalReads)
		add(&t.ReadAheadReads, n.ReadAheadReads)
		add(&t.LobLogicalReads, n.LobLogicalReads)
		add(&t.SegmentReads, n.SegmentReads)
		add(&t.SegmentSkips, n.SegmentSkips)
	}
	sort.SliceStable(st.Tabs.TableIO, func(a, b int) bool { return st.Tabs.TableIO[a].LogicalReads > st.Tabs.TableIO[b].LogicalReads })
}
