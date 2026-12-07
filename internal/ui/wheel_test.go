package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// A trackpad sends vertical and horizontal wheel events together; the
// horizontal ones must not scroll the pane.
func TestTrackpadWheel(t *testing.T) {
	m := newTestModel(t)
	id := m.focusedNode().ID
	p := m.panes[m.focusedNode().Terminal]
	p.Write([]byte("seq 1 300\r"))
	deadline := time.Now().Add(5 * time.Second)
	for p.ScrollbackLen() < 100 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if p.ScrollbackLen() < 100 {
		t.Fatalf("no scrollback: %d", p.ScrollbackLen())
	}
	m.View()
	r := m.geo.innerRects[id]
	at := tea.Mouse{X: r.X + 2, Y: r.Y + 2}
	wheel := func(b tea.MouseButton) {
		mo := at
		mo.Button = b
		m.Update(tea.MouseWheelMsg(mo))
	}
	wheel(tea.MouseWheelUp)
	up := p.ScrollOffset()
	if up == 0 {
		t.Fatal("wheel up did not scroll")
	}
	wheel(tea.MouseWheelLeft)
	wheel(tea.MouseWheelRight)
	if got := p.ScrollOffset(); got != up {
		t.Fatalf("horizontal wheel moved the view: %d, want %d", got, up)
	}
	wheel(tea.MouseWheelDown)
	if got := p.ScrollOffset(); got >= up {
		t.Fatalf("wheel down did not scroll back: %d", got)
	}
}
