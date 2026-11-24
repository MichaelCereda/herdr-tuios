package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Typing a filter that matches nothing, moving down, clearing and pressing
// Enter used to index shown[-1].
func TestListNoMatchThenEnter(t *testing.T) {
	m := &Model{}
	ran := false
	l := newList("t", []item{{label: "alpha", run: func() tea.Cmd { ran = true; return nil }}})
	m.overlay = l
	for _, r := range "zzz" {
		l.key(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	l.key(m, tea.KeyPressMsg{Code: tea.KeyDown})
	for range 3 {
		l.key(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	l.key(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !ran {
		t.Fatal("enter should run the only item")
	}
}
