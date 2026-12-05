package plan

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEmptySlicesAreArrays(t *testing.T) {
	cpu := 12.5
	st := NewStatement()
	n := NewNode()
	n.SelfCPUMs = &cpu
	st.Nodes = append(st.Nodes, n)
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"findings":[]`, `"selfCpuMs":12.5`, `"unattributedCpuMs":null`, `"warnings":[]`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
}

func TestNodeJSONHasNoCycle(t *testing.T) {
	root, a, b := NewNode(), NewNode(), NewNode()
	root.ID, a.ID, b.ID = 0, 1, 2
	root.ParentID, a.ParentID, b.ParentID = -1, 0, 0
	root.ChildIDs = []int{1, 2}
	root.Children = []*Node{a, b}
	a.Parent, b.Parent = root, root
	st := NewStatement()
	st.Nodes = []*Node{root, a, b}
	out, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, `"children":[1,2]`) {
		t.Errorf("no children ids in %s", s)
	}
	if strings.Contains(s, `"Parent"`) {
		t.Errorf("Parent leaked in %s", s)
	}
	if st.Root() != root || st.Node(2) != b || st.Node(9) != nil {
		t.Error("Root or Node lookup wrong")
	}
}

func TestNilMeansNotAvailable(t *testing.T) {
	n := NewNode()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"selfElapsedMs":null`) {
		t.Errorf("want selfElapsedMs null in %s", b)
	}
}
