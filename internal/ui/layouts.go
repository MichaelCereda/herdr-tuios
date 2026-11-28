package ui

// Layouts: the desktop app's window arrangements (layout.switch / clone /
// set / toggle / show / hide / resize / reset), in a terminal's terms: the
// sidebar (shown, collapsed, hidden; width), the tab bar (top, bottom,
// hidden) and which plugin panels are open at what size. Built in: herdr,
// terminals (no sidebar, like the desktop's Terminals layout) and focus;
// personal ones are ~/.config/herdr-tuios/layouts/<name>.toml.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
)

type layoutPanel struct {
	ID   string `toml:"id" json:"id"`
	Size string `toml:"size,omitempty" json:"size,omitempty"`
}

type layoutSpec struct {
	Sidebar      string        `toml:"sidebar" json:"sidebar"` // shown | collapsed | hidden
	SidebarWidth int           `toml:"sidebar_width,omitempty" json:"sidebar_width,omitempty"`
	TabBar       string        `toml:"tab_bar" json:"tab_bar"` // top | bottom | hidden
	Panels       []layoutPanel `toml:"panels,omitempty" json:"panels,omitempty"`
}

var shippedLayouts = map[string]layoutSpec{
	"herdr":     {Sidebar: "shown", TabBar: "top"},
	"terminals": {Sidebar: "hidden", TabBar: "top"},
	"focus":     {Sidebar: "hidden", TabBar: "hidden"},
}

func layoutDir() string { return filepath.Join(config.Dir(), "layouts") }

// layoutNames: shipped first, then personal ones.
func layoutNames() []string {
	out := []string{"herdr", "terminals", "focus"}
	files, _ := filepath.Glob(filepath.Join(layoutDir(), "*.toml"))
	var mine []string
	for _, f := range files {
		n := strings.TrimSuffix(filepath.Base(f), ".toml")
		if _, shipped := shippedLayouts[n]; !shipped {
			mine = append(mine, n)
		}
	}
	sort.Strings(mine)
	return append(out, mine...)
}

func loadLayout(name string) (layoutSpec, error) {
	if l, ok := shippedLayouts[name]; ok {
		return l, nil
	}
	b, err := os.ReadFile(filepath.Join(layoutDir(), name+".toml"))
	if err != nil {
		return layoutSpec{}, fmt.Errorf("no layout %q", name)
	}
	var l layoutSpec
	if err := toml.Unmarshal(b, &l); err != nil {
		return layoutSpec{}, fmt.Errorf("layout %s: %v", name, err)
	}
	return l, nil
}

func saveLayout(name string, l layoutSpec) error {
	if _, shipped := shippedLayouts[name]; shipped {
		return fmt.Errorf("%s is a shipped layout: clone it first", name)
	}
	b, err := toml.Marshal(l)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(layoutDir(), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(layoutDir(), name+".toml"), b, 0o644)
}

// currentLayout is what the screen shows now, as a layout.
func (m *Model) currentLayout() layoutSpec {
	l := layoutSpec{Sidebar: "shown", TabBar: m.cfg.UI.TabBarPosition, SidebarWidth: m.view.SidebarWidth}
	if l.TabBar == "" {
		l.TabBar = "top"
	}
	switch {
	case m.view.SidebarHidden:
		l.Sidebar = "hidden"
	case m.view.SidebarCollapsed:
		l.Sidebar = "collapsed"
	}
	if m.view.TabBar != "" {
		l.TabBar = m.view.TabBar
	}
	for _, q := range m.panelOrder() {
		l.Panels = append(l.Panels, layoutPanel{ID: q, Size: m.view.PanelSizes[q]})
	}
	return l
}

// applyLayout arranges the screen as l and remembers its name.
func (m *Model) applyLayout(name string, l layoutSpec) {
	m.view.Layout = name
	m.view.SidebarHidden = l.Sidebar == "hidden"
	m.view.SidebarCollapsed = l.Sidebar == "collapsed"
	m.view.SidebarWidth = l.SidebarWidth
	m.view.TabBar = l.TabBar
	want := map[string]string{}
	for _, p := range l.Panels {
		want[p.ID] = p.Size
	}
	for _, q := range m.panelOrder() {
		if _, ok := want[q]; !ok {
			m.closePanel(q)
		}
	}
	m.view.PanelSizes = map[string]string{}
	for _, p := range l.Panels {
		if p.Size != "" {
			m.view.PanelSizes[p.ID] = p.Size
		}
		if m.panels[p.ID] == nil {
			m.togglePanel(p.ID)
		}
	}
	m.view.save()
}

func (m *Model) switchLayout(name string) error {
	if name == "" { // the next one
		names := layoutNames()
		cur := m.view.Layout
		if cur == "" {
			cur = "herdr"
		}
		for i, n := range names {
			if n == cur {
				name = names[(i+1)%len(names)]
			}
		}
		if name == "" {
			name = names[0]
		}
	}
	l, err := loadLayout(name)
	if err != nil {
		return err
	}
	m.applyLayout(name, l)
	return nil
}

// layoutNode changes one part of the shown arrangement: "sidebar",
// "tab_bar" or a plugin panel (plugin.panel).
func (m *Model) layoutPart(op, id string) error {
	switch id {
	case "sidebar":
		hidden := m.view.SidebarHidden || m.view.SidebarCollapsed
		show := op == "show" || (op == "toggle" && hidden)
		m.view.SidebarHidden, m.view.SidebarCollapsed = !show, false
	case "tab_bar":
		hidden := m.view.TabBar == "hidden"
		if op == "show" || (op == "toggle" && hidden) {
			m.view.TabBar = ""
		} else {
			m.view.TabBar = "hidden"
		}
	default:
		if _, ok := m.panelDef(id); !ok {
			return fmt.Errorf("no layout node %q (sidebar, tab_bar or a plugin panel)", id)
		}
		open := m.panels[id] != nil
		if (op == "show" && !open) || (op == "hide" && open) || op == "toggle" {
			m.togglePanel(id)
		}
	}
	m.view.save()
	return nil
}

func (m *Model) layoutResize(id string, px int, weight float64) error {
	switch {
	case id == "sidebar":
		if px <= 0 {
			return fmt.Errorf("sidebar takes px")
		}
		m.view.SidebarWidth = px
	default:
		if _, ok := m.panelDef(id); !ok {
			return fmt.Errorf("no layout node %q", id)
		}
		if m.view.PanelSizes == nil {
			m.view.PanelSizes = map[string]string{}
		}
		if px > 0 {
			m.view.PanelSizes[id] = fmt.Sprint(px)
		} else if weight > 0 {
			m.view.PanelSizes[id] = fmt.Sprintf("%d%%", int(weight*100))
		}
	}
	m.view.save()
	return nil
}

// panelSize is a panel's size: the layout's, else its manifest's.
func (m *Model) panelSize(ps *panelState, q string) string {
	if s := m.view.PanelSizes[q]; s != "" {
		return s
	}
	return ps.def.Size
}
