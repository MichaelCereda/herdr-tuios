package ui

// The mouse in overlays, as herdr's client/shell/mouse.rs: while an overlay
// draws it registers what is clickable; a button presses the key it shows
// (↵, esc, ^c), so a click does what the key does. A click outside the
// panel closes it, and the wheel scrolls or moves the selection.

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

type overlayHit struct {
	r   doc.Rect
	run func() tea.Cmd
}

// overlayMouse is what the overlay on screen drew: its panel, its
// clickable areas and what the wheel does.
type overlayMouse struct {
	box   doc.Rect
	hits  []overlayHit
	wheel func(d int)
}

func (m *Model) hitArea(r doc.Rect, run func() tea.Cmd) {
	m.omouse.hits = append(m.omouse.hits, overlayHit{r, run})
}

// keyHit makes r press the key its label names.
func (m *Model) keyHit(r doc.Rect, label string) {
	k := tea.KeyPressMsg{Code: tea.KeyEnter}
	switch l := strings.TrimSpace(label); {
	case strings.HasPrefix(l, "esc") || strings.HasPrefix(l, "n/esc"):
		k = tea.KeyPressMsg{Code: tea.KeyEscape}
	case strings.HasPrefix(l, "^c"):
		k = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	m.hitArea(r, func() tea.Cmd {
		if m.overlay == nil {
			return nil
		}
		return m.overlay.key(m, k)
	})
}

func (m *Model) onWheel(f func(d int)) { m.omouse.wheel = f }

// mouseOverlay handles a mouse event over an overlay without its own
// handler: left clicks and the wheel (d = ±3 rows, as herdr).
func (m *Model) mouseOverlay(x, y int, leftClick bool, wheel int) tea.Cmd {
	om := &m.omouse
	if wheel != 0 {
		if om.wheel != nil {
			om.wheel(wheel)
		}
		return nil
	}
	if !leftClick {
		return nil
	}
	for i := len(om.hits) - 1; i >= 0; i-- {
		if inRect(om.hits[i].r, x, y) {
			return om.hits[i].run()
		}
	}
	if om.box.W > 0 && inRect(om.box, x, y) {
		return nil
	}
	o := m.overlay // outside: close it, through esc so its cancel runs
	cmd := o.key(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.overlay == o {
		m.overlay = nil
	}
	return cmd
}

func clampSel(v, d, n int) int { return min(max(v+d, 0), max(n-1, 0)) }
