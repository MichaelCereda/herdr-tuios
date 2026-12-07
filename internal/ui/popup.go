package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/pane"
)

// popupPane is a session-modal terminal over the layout (herdr's popups).
type popupPane struct {
	addr, title string
	w, h        string
	kill        bool // end the program when the popup closes
	peek        bool // a peek at a running terminal (desktop): keep_as_tab keeps it
	p           *pane.Pane
	outer       doc.Rect
	inner       doc.Rect
	onClose     func()
}

type popupDoneMsg struct{}

func (m *Model) openPopup(addr, w, h, title string, kill bool) {
	if m.popup != nil {
		m.closePopup()
	}
	if w == "" {
		w = "50%"
	}
	if h == "" {
		h = "50%"
	}
	m.popup = &popupPane{addr: addr, title: title, w: w, h: h, kill: kill}
}

func size(spec string, total int) int {
	spec = strings.TrimSpace(spec)
	if strings.HasSuffix(spec, "%") {
		if n, err := strconv.Atoi(strings.TrimSuffix(spec, "%")); err == nil {
			return max(total*n/100, 3)
		}
	}
	if n, err := strconv.Atoi(spec); err == nil {
		return min(max(n, 3), total)
	}
	return total / 2
}

func (m *Model) syncPopup() {
	pp := m.popup
	a := m.geo.paneArea
	w, h := size(pp.w, a.W), size(pp.h, a.H)
	pp.outer = doc.Rect{X: a.X + (a.W-w)/2, Y: a.Y + (a.H-h)/2, W: w, H: h}
	pp.inner = doc.Rect{X: pp.outer.X + 1, Y: pp.outer.Y + 1, W: w - 2, H: h - 2}
	if pp.p == nil {
		p, err := pane.Attach(m.core, pp.addr, pp.inner.W, pp.inner.H, m.dirty, m.onClip)
		if err != nil {
			m.flash(err.Error())
			m.popup = nil
			return
		}
		pp.p = p
		p.Focus(true)
		return
	}
	if pp.p.Closed() != "" {
		m.closePopup()
		return
	}
	pp.p.Resize(pp.inner.W, pp.inner.H)
}

func (m *Model) closePopup() {
	pp := m.popup
	if pp == nil {
		return
	}
	m.popup = nil
	if pp.p != nil {
		pp.p.Detach()
	}
	if pp.kill {
		addr := pp.addr
		go func() {
			_ = m.core.Call("terminal.kill", map[string]any{"terminal": addr}, nil)
			_ = m.core.Call("terminal.rm", map[string]any{"terminal": addr}, nil)
		}()
	}
	if pp.onClose != nil {
		pp.onClose()
	}
}

func (m *Model) drawPopup(buf uv.Screen) *tea.Cursor {
	pp := m.popup
	if pp.p == nil {
		return nil
	}
	th := &m.theme
	fill(buf, uv.Rect(pp.outer.X, pp.outer.Y, pp.outer.W, pp.outer.H), th.PanelBg)
	box(buf, pp.outer, uv.Style{Fg: th.Accent, Bg: th.PanelBg})
	if pp.title != "" {
		text(buf, pp.outer.X+2, pp.outer.Y, pp.outer.W-4, " "+pp.title+" ", uv.Style{Fg: th.Text, Bg: th.PanelBg, Attrs: uv.AttrBold})
	}
	cx, cy, ok := pp.p.Draw(buf, uv.Rect(pp.inner.X, pp.inner.Y, pp.inner.W, pp.inner.H))
	if ok {
		return tea.NewCursor(pp.inner.X+cx, pp.inner.Y+cy)
	}
	return nil
}

func (m *Model) popupMouse(msg tea.MouseMsg) tea.Cmd {
	pp := m.popup
	mo := msg.Mouse()
	if pp.p == nil || !inRect(pp.inner, mo.X, mo.Y) {
		return nil
	}
	if ev := toUV(msg, mo.X-pp.inner.X, mo.Y-pp.inner.Y); ev != nil && pp.p.Mouse(ev) {
		return nil
	}
	if w, ok := msg.(tea.MouseWheelMsg); ok {
		if w.Mouse().Button == tea.MouseWheelUp {
			pp.p.Scroll(m.cfg.UI.MouseScrollLines)
		} else if w.Mouse().Button == tea.MouseWheelDown { // not horizontal
			pp.p.Scroll(-m.cfg.UI.MouseScrollLines)
		}
	}
	return nil
}

// editScrollback opens the focused pane's history in $EDITOR, in a popup.
func (m *Model) editScrollback() {
	p := m.focusedPane()
	s, t := m.space(), m.tab()
	if p == nil || s == nil || t == nil {
		return
	}
	f, err := os.CreateTemp("", "herdr-scrollback-*.txt")
	if err != nil {
		m.flash(err.Error())
		return
	}
	lines := p.HistoryText()
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	_, _ = f.WriteString(strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n")
	_ = f.Close()
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	path := f.Name()
	addr, err := m.runTerminal(s, t, []string{"sh", "-c", editor + ` "$0" +`, path}, filepath.Dir(path), map[string]string{"herdr.space": "", "herdr.tab": ""})
	if err != nil {
		m.flash(err.Error())
		return
	}
	m.openPopup(addr, "100%", "100%", "scrollback", true)
	m.popup.onClose = func() { _ = os.Remove(path) }
}
