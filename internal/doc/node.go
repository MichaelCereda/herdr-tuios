package doc

import (
	"encoding/json"
)

// Node types, as the desktop app writes them.
const (
	Block  = "block"
	Row    = "row"    // children side by side
	Column = "column" // children stacked
	Stack  = "stack"  // one child shown
)

// Node is a block (a pane showing a terminal) or a container.
type Node struct {
	ID       string
	Type     string
	Terminal string          // block content {"terminal": ...}
	Content  json.RawMessage // other block content, kept as is
	Children []*Node
	Weight   float64 // size {"weight"}; 0 means 1
	Px       float64 // size {"px"}, when set
	Active   string  // stack
	Title    string
	Extra    map[string]json.RawMessage
}

func (n *Node) UnmarshalJSON(b []byte) error {
	k, extra, err := split(b, "id", "type", "content", "children", "size", "active", "title")
	if err != nil {
		return err
	}
	n.ID, n.Type, n.Active, n.Title, n.Extra = str(k, "id"), str(k, "type"), str(k, "active"), str(k, "title"), extra
	if c, ok := k["content"]; ok {
		var t struct {
			Terminal *string `json:"terminal"`
		}
		if json.Unmarshal(c, &t) == nil && t.Terminal != nil {
			var all map[string]json.RawMessage
			_ = json.Unmarshal(c, &all)
			if len(all) == 1 {
				n.Terminal = *t.Terminal
			} else {
				n.Content = c
			}
		} else {
			n.Content = c
		}
	}
	if s, ok := k["size"]; ok {
		var sz struct {
			Weight *float64 `json:"weight"`
			Px     *float64 `json:"px"`
		}
		if json.Unmarshal(s, &sz) == nil {
			if sz.Weight != nil {
				n.Weight = *sz.Weight
			}
			if sz.Px != nil {
				n.Px = *sz.Px
			}
		}
	}
	if c, ok := k["children"]; ok {
		return json.Unmarshal(c, &n.Children)
	}
	return nil
}

func (n *Node) MarshalJSON() ([]byte, error) {
	m := map[string]any{"id": n.ID, "type": n.Type}
	switch {
	case n.Terminal != "":
		m["content"] = map[string]string{"terminal": n.Terminal}
	case n.Content != nil:
		m["content"] = n.Content
	}
	if n.Type != Block {
		ch := n.Children
		if ch == nil {
			ch = []*Node{}
		}
		m["children"] = ch
	}
	if n.Px > 0 {
		m["size"] = map[string]float64{"px": n.Px}
	} else if n.Weight > 0 && n.Weight != 1 {
		m["size"] = map[string]float64{"weight": n.Weight}
	}
	if n.Active != "" {
		m["active"] = n.Active
	}
	if n.Title != "" {
		m["title"] = n.Title
	}
	return merge(n.Extra, m)
}

func (n *Node) weight() float64 {
	if n.Weight <= 0 {
		return 1
	}
	return n.Weight
}

// Walk visits every node, depth first.
func (n *Node) Walk(fn func(n, parent *Node)) {
	var walk func(n, p *Node)
	walk = func(n, p *Node) {
		fn(n, p)
		for _, c := range n.Children {
			walk(c, n)
		}
	}
	walk(n, nil)
}

// Panes lists terminal blocks in reading order.
func (n *Node) Panes() []*Node {
	var out []*Node
	n.Walk(func(x, _ *Node) {
		if x.Type == Block && x.Terminal != "" {
			out = append(out, x)
		}
	})
	return out
}

// Find returns the node with this id.
func (n *Node) Find(id string) *Node {
	var hit *Node
	n.Walk(func(x, _ *Node) {
		if hit == nil && x.ID == id {
			hit = x
		}
	})
	return hit
}

// FindTerminal returns the block showing addr.
func (n *Node) FindTerminal(addr string) *Node {
	var hit *Node
	n.Walk(func(x, _ *Node) {
		if hit == nil && x.Type == Block && x.Terminal == addr {
			hit = x
		}
	})
	return hit
}

// Parent returns the container holding id.
func (n *Node) Parent(id string) *Node {
	var hit *Node
	n.Walk(func(x, p *Node) {
		if hit == nil && x.ID == id {
			hit = p
		}
	})
	return hit
}

// NewPane makes a block for a terminal.
func NewPane(terminal string) *Node {
	return &Node{ID: NewID("p"), Type: Block, Terminal: terminal}
}

// Add puts a pane into the tab: into the empty root, or split beside the
// last pane.
func (root *Node) Add(p *Node, axis string) {
	if len(root.Children) == 0 {
		root.Children = []*Node{p}
		return
	}
	panes := root.Panes()
	if len(panes) == 0 {
		root.Children = append(root.Children, p)
		return
	}
	root.Split(panes[len(panes)-1].ID, p, axis, false)
}

// Split puts p next to the node id along axis (Row: right, Column: below;
// before puts it left/above). The two share the old node's space.
func (root *Node) Split(id string, p *Node, axis string, before bool) bool {
	parent := root.Parent(id)
	target := root.Find(id)
	if target == nil {
		return false
	}
	if parent == nil { // id is the root container itself
		if root.Type == axis || len(root.Children) <= 1 {
			root.Type = axis
			if before {
				root.Children = append([]*Node{p}, root.Children...)
			} else {
				root.Children = append(root.Children, p)
			}
			return true
		}
		inner := &Node{ID: NewID("n"), Type: root.Type, Children: root.Children}
		root.Type = axis
		root.Children = []*Node{inner, p}
		if before {
			root.Children = []*Node{p, inner}
		}
		return true
	}
	i := index(parent, id)
	if parent.Type == axis || len(parent.Children) == 1 {
		parent.Type = axis
		w := target.weight() / 2
		target.Weight, p.Weight = w, w
		at := i + 1
		if before {
			at = i
		}
		parent.Children = insert(parent.Children, at, p)
		return true
	}
	box := &Node{ID: NewID("n"), Type: axis, Weight: target.Weight}
	target.Weight, p.Weight = 0, 0
	box.Children = []*Node{target, p}
	if before {
		box.Children = []*Node{p, target}
	}
	parent.Children[i] = box
	return true
}

// Remove takes a node out, folding containers left with one child. The
// root stays (possibly empty).
func (root *Node) Remove(id string) bool {
	parent := root.Parent(id)
	if parent == nil {
		return false
	}
	i := index(parent, id)
	gone := parent.Children[i]
	parent.Children = append(parent.Children[:i], parent.Children[i+1:]...)
	// Give its space to a neighbour.
	if len(parent.Children) > 0 && gone.Weight > 0 {
		j := i
		if j >= len(parent.Children) {
			j = len(parent.Children) - 1
		}
		parent.Children[j].Weight = parent.Children[j].weight() + gone.weight()
	}
	root.fold()
	return true
}

func (n *Node) fold() {
	for i, c := range n.Children {
		c.fold()
		if c.Type != Block && len(c.Children) == 1 {
			only := c.Children[0]
			only.Weight = c.Weight
			n.Children[i] = only
		} else if c.Type != Block && len(c.Children) == 0 {
			n.Children = append(n.Children[:i], n.Children[i+1:]...)
			n.fold()
			return
		}
	}
	// The root keeps its id (the tab id); lift a lone container's children
	// (and a stack's choice of what shows).
	if len(n.Children) == 1 && n.Children[0].Type != Block {
		only := n.Children[0]
		n.Type, n.Children, n.Active = only.Type, only.Children, only.Active
		if n.Title == "" {
			n.Title = only.Title
		}
	}
}

// Swap exchanges what two blocks show.
func (root *Node) Swap(a, b string) bool {
	x, y := root.Find(a), root.Find(b)
	if x == nil || y == nil || x == y {
		return false
	}
	x.Terminal, y.Terminal = y.Terminal, x.Terminal
	x.Content, y.Content = y.Content, x.Content
	x.ID, y.ID = y.ID, x.ID
	return true
}

// Resize grows (delta > 0) or shrinks the node along axis by moving weight
// from/to its next sibling (or previous at the end). Weight is relative.
func (root *Node) Resize(id, axis string, delta float64) bool {
	cur := id
	for {
		parent := root.Parent(cur)
		if parent == nil {
			return false
		}
		if parent.Type == axis && len(parent.Children) > 1 {
			i := index(parent, cur)
			j := i + 1
			if j >= len(parent.Children) {
				j = i - 1
				delta = -delta
				i, j = j, i
			}
			a, b := parent.Children[i], parent.Children[j]
			total := a.weight() + b.weight()
			nw := a.weight() + delta*total
			if nw < 0.1*total || nw > 0.9*total {
				return false
			}
			a.Weight, b.Weight = nw, total-nw
			return true
		}
		cur = parent.ID
	}
}

func index(parent *Node, id string) int {
	for i, c := range parent.Children {
		if c.ID == id {
			return i
		}
	}
	return -1
}

func insert(s []*Node, at int, n *Node) []*Node {
	s = append(s, nil)
	copy(s[at+1:], s[at:])
	s[at] = n
	return s
}

// Rect is a cell rectangle.
type Rect struct{ X, Y, W, H int }

// Layout places every block inside r. Siblings are separated by one cell
// (the divider); dividers lists them with the axis they split.
func (n *Node) Layout(r Rect, out map[string]Rect, dividers *[]Divider) {
	n.LayoutGap(r, 1, out, dividers)
}

// LayoutGap is Layout with gap cells between siblings (0 when every pane
// draws its own frame, as herdr's boxed panes sit edge to edge). With no
// gap, a divider is the first sibling's last line.
func (n *Node) LayoutGap(r Rect, gap int, out map[string]Rect, dividers *[]Divider) {
	if n.Type == Block {
		out[n.ID] = r
		return
	}
	kids := n.Children
	if n.Type == Stack {
		if len(kids) == 0 {
			return
		}
		shown := kids[0] // also when Active names a child that's gone
		for _, c := range kids {
			if c.ID == n.Active {
				shown = c
			}
		}
		shown.LayoutGap(r, gap, out, dividers)
		return
	}
	if len(kids) == 0 {
		return
	}
	horizontal := n.Type == Row
	total := r.H
	base := r.Y
	if horizontal {
		total, base = r.W, r.X
	}
	avail := max(total-gap*(len(kids)-1), 0)
	var sum float64
	for _, c := range kids {
		sum += c.weight()
	}
	pos := 0
	starts := make([]int, len(kids))
	ends := make([]int, len(kids))
	var cum float64
	prevEnd := 0
	for i, c := range kids {
		// Round where each child ends, not each size: the sizes then always
		// add up to the room there is.
		cum += c.weight()
		end := int(float64(avail)*cum/sum + 0.5)
		if i == len(kids)-1 {
			end = avail
		}
		size := end - prevEnd
		prevEnd = end
		var cr Rect
		if horizontal {
			cr = Rect{r.X + pos, r.Y, size, r.H}
		} else {
			cr = Rect{r.X, r.Y + pos, r.W, size}
		}
		starts[i], ends[i] = pos, pos+size
		c.LayoutGap(cr, gap, out, dividers)
		pos += size + gap
	}
	if dividers == nil {
		return
	}
	for i := 0; i < len(kids)-1; i++ {
		at := base + ends[i] // the gap cell
		if gap == 0 {
			at = base + ends[i] - 1 // the first sibling's closing line
		}
		d := Divider{Vertical: horizontal, Parent: n.ID, Index: i, From: base + starts[i], To: base + ends[i+1]}
		if horizontal {
			d.Rect = Rect{at, r.Y, 1, r.H}
		} else {
			d.Rect = Rect{r.X, at, r.W, 1}
		}
		*dividers = append(*dividers, d)
	}
}

// Divider is the line between two siblings: Vertical when it separates
// side-by-side panes.
type Divider struct {
	Rect     Rect
	Vertical bool
	Parent   string
	Index    int // between child Index and Index+1
	From, To int // the two children's span along the axis
}

// SetRatio moves the divider between children i and i+1 of parent so the
// first takes frac (0..1) of their combined weight.
func (root *Node) SetRatio(parent string, i int, frac float64) bool {
	p := root.Find(parent)
	if p == nil || i+1 >= len(p.Children) {
		return false
	}
	frac = min(max(frac, 0.1), 0.9)
	a, b := p.Children[i], p.Children[i+1]
	total := a.weight() + b.weight()
	a.Weight, b.Weight = total*frac, total*(1-frac)
	return true
}
