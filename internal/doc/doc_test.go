package doc

import (
	"encoding/json"
	"strings"
	"testing"
)

// A document shaped like the desktop app's, with fields this build doesn't know.
const sample = `{"spaces":[{"folder":"/tmp","id":"sp1","name":"proj","future":{"x":1},
 "tabs":[{"id":"tb1","name":"","pinned":true,"root":{"type":"row","id":"tb1","children":[
   {"type":"block","id":"p1","content":{"terminal":"t1"},"look":"keep"},
   {"type":"block","id":"p2","content":{"mod":"files"}}]}}]}],"other":5}`

func TestRoundTripKeepsUnknown(t *testing.T) {
	d, err := Parse(json.RawMessage(sample))
	if err != nil {
		t.Fatal(err)
	}
	if d.Spaces[0].Tabs[0].Root.Children[0].Terminal != "t1" {
		t.Fatal("terminal not read")
	}
	b, _ := json.Marshal(d)
	for _, want := range []string{`"future":{"x":1}`, `"pinned":true`, `"look":"keep"`, `"mod":"files"`, `"other":5`, `"terminal":"t1"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("lost %s in %s", want, b)
		}
	}
}

func TestSplitRemoveFold(t *testing.T) {
	root := &Node{ID: "tb", Type: Row}
	a, b, c := NewPane("t1"), NewPane("t2"), NewPane("t3")
	root.Add(a, Row)
	root.Split(a.ID, b, Row, false) // a | b
	root.Split(b.ID, c, Column, false)
	if got := len(root.Panes()); got != 3 {
		t.Fatalf("panes %d", got)
	}
	if root.Children[1].Type != Column {
		t.Fatalf("b should be wrapped in a column: %+v", root.Children[1])
	}
	out := map[string]Rect{}
	root.Layout(Rect{0, 0, 81, 21}, out, nil)
	if out[a.ID].W+out[b.ID].W+1 != 81 || out[b.ID].H+out[c.ID].H+1 != 21 {
		t.Fatalf("layout %+v", out)
	}
	root.Remove(c.ID)
	if root.Children[1].ID != b.ID {
		t.Fatalf("column should fold: %+v", root.Children[1])
	}
	root.Remove(a.ID)
	root.Remove(b.ID)
	if root.ID != "tb" || len(root.Children) != 0 {
		t.Fatalf("root should stay, empty: %+v", root)
	}
}

func TestResizeAndSwap(t *testing.T) {
	root := &Node{ID: "tb", Type: Row}
	a, b := NewPane("t1"), NewPane("t2")
	root.Add(a, Row)
	root.Add(b, Row)
	if !root.Resize(a.ID, Row, 0.1) {
		t.Fatal("resize")
	}
	if a.Weight <= b.Weight {
		t.Fatalf("a should grow: %v %v", a.Weight, b.Weight)
	}
	root.Swap(a.ID, b.ID)
	if root.Children[0].Terminal != "t2" {
		t.Fatal("swap")
	}
}

func TestLayoutSizesAlwaysFit(t *testing.T) {
	for n := 1; n <= 9; n++ {
		for total := n; total <= 40; total++ {
			root := &Node{ID: "tb", Type: Row}
			for i := 0; i < n; i++ {
				root.Children = append(root.Children, &Node{ID: string(rune('a' + i)), Type: Block, Terminal: "t"})
			}
			out := map[string]Rect{}
			root.Layout(Rect{0, 0, total, 10}, out, nil)
			sum := 0
			for _, r := range out {
				if r.X+r.W > total {
					t.Fatalf("n=%d total=%d: %+v overflows", n, total, r)
				}
				sum += r.W
			}
			if sum+n-1 != total {
				t.Fatalf("n=%d total=%d: widths %d", n, total, sum)
			}
		}
	}
}

func TestStackFallsBackWhenActiveIsGone(t *testing.T) {
	root := &Node{ID: "tb", Type: Stack, Active: "gone", Children: []*Node{{ID: "a", Type: Block, Terminal: "t1"}}}
	out := map[string]Rect{}
	root.Layout(Rect{0, 0, 10, 10}, out, nil)
	if _, ok := out["a"]; !ok {
		t.Fatal("stack shows nothing")
	}
}
