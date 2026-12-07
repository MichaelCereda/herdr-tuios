package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/pane"
	"github.com/MichaelCereda/herdr-tuios/internal/plugin"
)

// A panel is a plugin program docked left, right or below the panes: the
// terminal's version of a desktop mod placed beside the layout.
type panelState struct {
	def          plugin.Panel
	addr         string
	p            *pane.Pane
	outer, inner doc.Rect
}

func (m *Model) panelDef(q string) (plugin.Panel, bool) {
	if m.plugins == nil {
		return plugin.Panel{}, false
	}
	for _, p := range m.plugins.Panels() {
		if p.Qualified == q {
			return p, true
		}
	}
	return plugin.Panel{}, false
}

// togglePanel opens or closes a panel.
func (m *Model) togglePanel(q string) {
	if ps := m.panels[q]; ps != nil {
		m.closePanel(q)
		return
	}
	def, ok := m.panelDef(q)
	if !ok {
		m.flash("no panel " + q)
		return
	}
	m.openPanel(def, "")
	m.panelFocus = q
}

func (m *Model) openPanel(def plugin.Panel, addr string) {
	if addr == "" {
		s, t := m.space(), m.tab()
		if s == nil || t == nil {
			return
		}
		p := m.plugins.PluginOf(def.Qualified)
		env := append(m.pluginEnv(map[string]any{"invocation_source": "panel"}), m.plugins.Env(p)...)
		env = append(env, "HERDR_PLUGIN_ENTRYPOINT_ID="+strings.TrimPrefix(def.Qualified, p.ID+"."))
		argv := append(append([]string{"env"}, env...), def.Command...)
		a, err := m.runTerminal(s, t, argv, def.Root, map[string]string{"herdr.space": "", "herdr.tab": "", "herdr.panel": def.Qualified})
		if err != nil {
			m.flash(err.Error())
			return
		}
		addr = a
	}
	m.panels[def.Qualified] = &panelState{def: def, addr: addr}
	m.view.Panels = m.panelOrder()
	m.view.PanelAddrs[def.Qualified] = addr
	m.view.save()
}

func (m *Model) panelOrder() []string {
	var out []string
	for _, q := range m.view.Panels {
		if m.panels[q] != nil {
			out = append(out, q)
		}
	}
	for q := range m.panels {
		found := false
		for _, o := range out {
			found = found || o == q
		}
		if !found {
			out = append(out, q)
		}
	}
	return out
}

func (m *Model) closePanel(q string) {
	ps := m.panels[q]
	if ps == nil {
		return
	}
	delete(m.panels, q)
	if m.panelFocus == q {
		m.panelFocus = ""
	}
	if ps.p != nil {
		ps.p.Detach()
	}
	addr := ps.addr
	go func() { _ = m.core.Call("terminal.kill", map[string]any{"terminal": addr}, nil) }()
	m.view.Panels = m.panelOrder()
	delete(m.view.PanelAddrs, q)
	m.view.save()
}

// restorePanels reopens the panels that were open last time.
func (m *Model) restorePanels() {
	for _, q := range m.view.Panels {
		def, ok := m.panelDef(q)
		if !ok {
			continue
		}
		addr := m.view.PanelAddrs[q]
		if t := m.terms[addr]; t == nil || t.State != "live" {
			addr = ""
		}
		m.openPanel(def, addr)
	}
}

// carvePanels takes the panels' room out of the pane area.
func (m *Model) carvePanels(area doc.Rect) doc.Rect {
	for _, q := range m.panelOrder() {
		ps := m.panels[q]
		sz := m.panelSize(ps, q)
		switch ps.def.Place {
		case "left":
			w := size(sz, area.W)
			if sz == "" {
				w = area.W / 4
			}
			ps.outer = doc.Rect{X: area.X, Y: area.Y, W: w, H: area.H}
			area.X += w
			area.W -= w
		case "bottom":
			h := size(sz, area.H)
			if sz == "" {
				h = area.H / 3
			}
			ps.outer = doc.Rect{X: area.X, Y: area.Y + area.H - h, W: area.W, H: h}
			area.H -= h
		default:
			w := size(sz, area.W)
			if sz == "" {
				w = area.W / 4
			}
			ps.outer = doc.Rect{X: area.X + area.W - w, Y: area.Y, W: w, H: area.H}
			area.W -= w
		}
		ps.inner = doc.Rect{X: ps.outer.X + 1, Y: ps.outer.Y + 1, W: ps.outer.W - 2, H: ps.outer.H - 2}
	}
	return area
}

func (m *Model) syncPanels() {
	for q, ps := range m.panels {
		if ps.inner.W < 1 || ps.inner.H < 1 {
			continue
		}
		if ps.p != nil && ps.p.Closed() != "" {
			ps.p.Detach()
			ps.p = nil
			if t := m.terms[ps.addr]; t == nil || t.State != "live" {
				m.closePanel(q)
				continue
			}
		}
		if ps.p == nil {
			p, err := pane.Attach(m.core, ps.addr, ps.inner.W, ps.inner.H, m.dirty, m.onClip)
			if err != nil {
				continue
			}
			ps.p = p
			continue
		}
		ps.p.Resize(ps.inner.W, ps.inner.H)
	}
}

func (m *Model) drawPanels(buf uv.Screen) *tea.Cursor {
	th := &m.theme
	var cursor *tea.Cursor
	for q, ps := range m.panels {
		bc := th.SurfaceDim
		if m.panelFocus == q {
			bc = th.Accent
		}
		fill(buf, uv.Rect(ps.outer.X, ps.outer.Y, ps.outer.W, ps.outer.H), th.PanelBg)
		box(buf, ps.outer, uv.Style{Fg: bc, Bg: th.PanelBg})
		text(buf, ps.outer.X+2, ps.outer.Y, ps.outer.W-4, " "+ps.def.Title+" ", uv.Style{Fg: th.Overlay0, Bg: th.PanelBg})
		if ps.p == nil {
			continue
		}
		cx, cy, ok := ps.p.Draw(buf, uv.Rect(ps.inner.X, ps.inner.Y, ps.inner.W, ps.inner.H))
		if ok && m.panelFocus == q {
			cursor = tea.NewCursor(ps.inner.X+cx, ps.inner.Y+cy)
		}
	}
	return cursor
}

// panelAt returns the panel under the mouse.
func (m *Model) panelAt(x, y int) (string, *panelState) {
	for q, ps := range m.panels {
		if inRect(ps.outer, x, y) {
			return q, ps
		}
	}
	return "", nil
}

func (m *Model) panelMouse(q string, ps *panelState, msg tea.MouseMsg) tea.Cmd {
	mo := msg.Mouse()
	if _, ok := msg.(tea.MouseClickMsg); ok {
		m.panelFocus = q
	}
	if ps.p == nil || !inRect(ps.inner, mo.X, mo.Y) {
		return nil
	}
	if ev := toUV(msg, mo.X-ps.inner.X, mo.Y-ps.inner.Y); ev != nil && ps.p.Mouse(ev) {
		return nil
	}
	if w, ok := msg.(tea.MouseWheelMsg); ok {
		if w.Mouse().Button == tea.MouseWheelUp {
			ps.p.Scroll(m.cfg.UI.MouseScrollLines)
		} else if w.Mouse().Button == tea.MouseWheelDown { // not horizontal
			ps.p.Scroll(-m.cfg.UI.MouseScrollLines)
		}
	}
	return nil
}
