package ui

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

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

func TestWordWrap(t *testing.T) {
	str := func(rows [][]styledRune) []string {
		var out []string
		for _, r := range rows {
			s := ""
			for _, c := range r {
				s += c.r
			}
			out = append(out, s)
		}
		return out
	}
	got := str(wordWrap(runesOf("open notification target", uv.Style{}), 18))
	if len(got) != 2 || got[0] != "open notification" || got[1] != "target" {
		t.Fatalf("%q", got)
	}
	if got := str(wordWrap(runesOf("abcdefghij", uv.Style{}), 4)); len(got) != 3 || got[2] != "ij" {
		t.Fatalf("%q", got)
	}
	if got := wordWrap(nil, 5); len(got) != 1 {
		t.Fatalf("%v", got)
	}
}
