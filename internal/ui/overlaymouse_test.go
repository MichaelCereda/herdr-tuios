package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// clickHit clicks the middle of the n-th area the overlay registered.
func clickHit(t *testing.T, m *Model, n int) {
	t.Helper()
	m.View()
	if n >= len(m.omouse.hits) {
		t.Fatalf("only %d clickable areas", len(m.omouse.hits))
	}
	r := m.omouse.hits[n].r
	m.Update(tea.MouseClickMsg{X: r.X + r.W/2, Y: r.Y + r.H/2, Button: tea.MouseLeft})
}

func TestOverlayMouse(t *testing.T) {
	m := newTestModel(t)

	// settings: a tab, a choice (applied on click, as herdr), outside closes
	m.overlay = newSettings(m)
	clickHit(t, m, 2) // the third tab: sound
	o := m.overlay.(*settingsOverlay)
	if settingsSections[o.sec] != "sound" {
		t.Fatalf("tab click: section %s", settingsSections[o.sec])
	}
	clickHit(t, m, 5+1) // after the 5 tabs: "on", "off"
	if m.soundOn() {
		t.Fatal("clicking off left sound on")
	}
	m.View()
	m.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if m.overlay != nil {
		t.Fatal("click outside settings left it open")
	}

	// a prompt's ↵ save button
	got := ""
	m.overlay = newPrompt("rename", "hello", func(s string) { got = s })
	clickHit(t, m, 0)
	if got != "hello" || m.overlay != nil {
		t.Fatalf("save button: got %q, overlay %v", got, m.overlay)
	}

	// a confirm's yes
	yes := false
	m.overlay = newConfirm("Close?", "", func() { yes = true })
	clickHit(t, m, 0)
	if !yes {
		t.Fatal("confirm yes click")
	}

	// help: the wheel scrolls, the close button closes
	m.overlay = newHelp(m)
	m.View()
	m.Update(tea.MouseWheelMsg{X: 60, Y: 20, Button: tea.MouseWheelDown})
	if m.overlay.(*helpOverlay).scroll == 0 {
		t.Fatal("wheel did not scroll help")
	}
	clickHit(t, m, 0) // esc close
	if m.overlay != nil {
		t.Fatal("help close button")
	}

	// go to: clicking a row opens it
	m.overlay = &navOverlay{}
	m.View()
	rows := 0
	for _, h := range m.omouse.hits {
		if h.r.H == 1 && h.r.W > 10 {
			rows++
		}
	}
	if rows < 2 { // the search line and at least one row
		t.Fatalf("go to: %d clickable rows", rows)
	}
	clickHit(t, m, len(m.omouse.hits)-1)
	if m.overlay != nil {
		t.Fatal("clicking a go-to row did not open it")
	}
}

func TestSidebarScrolls(t *testing.T) {
	m := newTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 20}) // room for a few spaces only
	for i := 0; i < 8; i++ {
		m.newSpace(string(rune('a'+i))+"-space", t.TempDir())
	}
	m.View()
	t.Logf("%d spaces, %d sidebar entries, %d rows drawn", len(m.doc.Spaces), len(m.sidebarSpaces()), len(m.geo.spaceRows))
	first := m.doc.Spaces[0].ID
	// the newest space is active, at the bottom: revealed, so the list scrolled
	if m.spaceScroll == 0 {
		t.Fatal("the active space at the bottom was not revealed")
	}
	g := m.geo.spacesBody
	for m.spaceScroll > 0 {
		before := m.spaceScroll
		m.Update(tea.MouseWheelMsg{X: 2, Y: g.Y + 1, Button: tea.MouseWheelUp})
		m.View()
		if m.spaceScroll != before-1 {
			t.Fatalf("wheel up: %d -> %d", before, m.spaceScroll)
		}
	}
	if len(m.geo.spaceRows) == 0 || m.geo.spaceRows[0].id != first {
		t.Fatal("scrolled to the top, the first space is not the first row")
	}
	m.Update(tea.MouseWheelMsg{X: 2, Y: g.Y + 1, Button: tea.MouseWheelDown})
	m.View()
	if m.spaceScroll != 1 || m.geo.spaceRows[0].id == first {
		t.Fatalf("wheel down did not scroll (scroll %d)", m.spaceScroll)
	}
}
