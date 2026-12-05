package plan

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// sliceKeys lists the JSON names of the slice fields of a struct type.
func sliceKeys(v any) []string {
	rt := reflect.TypeOf(v)
	for rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	var keys []string
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		if sf.Type.Kind() != reflect.Slice {
			continue
		}
		name := strings.Split(sf.Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		keys = append(keys, name)
	}
	return keys
}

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

	// Zero values must be safe too: no slice field marshals as null.
	for _, v := range []any{&Plan{}, &Statement{}, &Node{}, Tabs{}, &MissingIndex{}, &Expression{}} {
		out, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatal(err)
		}
		keys := sliceKeys(v)
		if len(keys) == 0 {
			t.Fatalf("%T: no slice keys found", v)
		}
		for _, k := range keys {
			raw, ok := m[k]
			if !ok || string(raw) == "null" {
				t.Errorf("%T: key %q is %q in %s", v, k, raw, out)
			}
		}
	}
	// Nested: a bare statement holding bare nodes.
	out, _ := json.Marshal(&Statement{Nodes: []*Node{{}}})
	if strings.Contains(string(out), `"children":null`) || strings.Contains(string(out), `"predicates":null`) {
		t.Errorf("nested node has null slices: %s", out)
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
