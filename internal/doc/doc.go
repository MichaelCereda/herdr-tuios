// Package doc is the shared `herdr-app` core document: spaces, their tabs
// and each tab's pane tree. The desktop app reads and writes the same
// document, so fields this package doesn't know are kept on every write.
package doc

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
)

// Name is the core document both Herdr clients share.
const Name = "herdr-app"

// Document is the whole shared state of one machine.
type Document struct {
	Spaces []*Space
	Extra  map[string]json.RawMessage
}

// Space is a project: a folder and its tabs.
type Space struct {
	ID     string
	Name   string
	Folder string
	Tabs   []*Tab
	Extra  map[string]json.RawMessage
}

// Tab is one layout of panes. Its root node's id is the tab id.
type Tab struct {
	ID    string
	Name  string
	Root  *Node
	Extra map[string]json.RawMessage
}

// NewID makes an id like the desktop app's: prefix + 32 hex digits.
func NewID(prefix string) string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// Parse reads a document value (null reads as empty).
func Parse(raw json.RawMessage) (*Document, error) {
	d := &Document{}
	if len(raw) == 0 || string(raw) == "null" {
		return d, nil
	}
	return d, json.Unmarshal(raw, d)
}

func split(raw []byte, known ...string) (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, nil, err
	}
	k := map[string]json.RawMessage{}
	for _, name := range known {
		if v, ok := all[name]; ok {
			k[name] = v
			delete(all, name)
		}
	}
	return k, all, nil
}

func merge(extra map[string]json.RawMessage, known map[string]any) ([]byte, error) {
	out := map[string]any{}
	for k, v := range extra {
		out[k] = v
	}
	for k, v := range known {
		out[k] = v
	}
	return json.Marshal(out)
}

func str(m map[string]json.RawMessage, k string) string {
	var s string
	_ = json.Unmarshal(m[k], &s)
	return s
}

func (d *Document) UnmarshalJSON(b []byte) error {
	k, extra, err := split(b, "spaces")
	if err != nil {
		return err
	}
	d.Extra = extra
	return json.Unmarshal(orEmpty(k["spaces"]), &d.Spaces)
}

func (d *Document) MarshalJSON() ([]byte, error) {
	spaces := d.Spaces
	if spaces == nil {
		spaces = []*Space{}
	}
	return merge(d.Extra, map[string]any{"spaces": spaces})
}

func (s *Space) UnmarshalJSON(b []byte) error {
	k, extra, err := split(b, "id", "name", "folder", "tabs")
	if err != nil {
		return err
	}
	s.ID, s.Name, s.Folder, s.Extra = str(k, "id"), str(k, "name"), str(k, "folder"), extra
	return json.Unmarshal(orEmpty(k["tabs"]), &s.Tabs)
}

func (s *Space) MarshalJSON() ([]byte, error) {
	tabs := s.Tabs
	if tabs == nil {
		tabs = []*Tab{}
	}
	return merge(s.Extra, map[string]any{"id": s.ID, "name": s.Name, "folder": s.Folder, "tabs": tabs})
}

func (t *Tab) UnmarshalJSON(b []byte) error {
	k, extra, err := split(b, "id", "name", "root")
	if err != nil {
		return err
	}
	t.ID, t.Name, t.Extra = str(k, "id"), str(k, "name"), extra
	if raw, ok := k["root"]; ok && string(raw) != "null" {
		t.Root = &Node{}
		return json.Unmarshal(raw, t.Root)
	}
	t.Root = &Node{ID: t.ID, Type: Row}
	return nil
}

func (t *Tab) MarshalJSON() ([]byte, error) {
	root := t.Root
	if root == nil {
		root = &Node{ID: t.ID, Type: Row}
	}
	return merge(t.Extra, map[string]any{"id": t.ID, "name": t.Name, "root": root})
}

func orEmpty(b json.RawMessage) []byte {
	if len(b) == 0 || string(b) == "null" {
		return []byte("[]")
	}
	return b
}

// Space finds a space by id.
func (d *Document) Space(id string) *Space {
	for _, s := range d.Spaces {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// Tab finds a tab by id.
func (s *Space) Tab(id string) *Tab {
	for _, t := range s.Tabs {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// FindTerminal reports where a terminal is shown.
func (d *Document) FindTerminal(addr string) (*Space, *Tab, *Node) {
	for _, s := range d.Spaces {
		for _, t := range s.Tabs {
			if n := t.Root.FindTerminal(addr); n != nil {
				return s, t, n
			}
		}
	}
	return nil, nil, nil
}

// Clone deep-copies the document.
func (d *Document) Clone() *Document {
	b, _ := json.Marshal(d)
	c, _ := Parse(b)
	return c
}

// NewSpace adds a space with one empty tab, returning both.
func (d *Document) NewSpace(name, folder string) (*Space, *Tab) {
	s := &Space{ID: NewID("sp"), Name: name, Folder: folder}
	t := s.NewTab("")
	d.Spaces = append(d.Spaces, s)
	return s, t
}

// NewTab appends an empty tab.
func (s *Space) NewTab(name string) *Tab {
	id := NewID("tb")
	t := &Tab{ID: id, Name: name, Root: &Node{ID: id, Type: Row}}
	s.Tabs = append(s.Tabs, t)
	return t
}

// RemoveTab drops a tab from its space.
func (s *Space) RemoveTab(id string) {
	for i, t := range s.Tabs {
		if t.ID == id {
			s.Tabs = append(s.Tabs[:i], s.Tabs[i+1:]...)
			return
		}
	}
}

// RemoveSpace drops a space.
func (d *Document) RemoveSpace(id string) {
	for i, s := range d.Spaces {
		if s.ID == id {
			d.Spaces = append(d.Spaces[:i], d.Spaces[i+1:]...)
			return
		}
	}
}
