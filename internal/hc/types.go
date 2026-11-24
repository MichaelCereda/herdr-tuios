package hc

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// Status is a program's OSC 7501 report.
type Status struct {
	App      string `json:"app,omitempty"`
	State    string `json:"state,omitempty"`
	Msg      string `json:"msg,omitempty"`
	Title    string `json:"title,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Progress *int   `json:"progress,omitempty"`
}

// Foreground is what runs in a terminal now.
type Foreground struct {
	PID  int      `json:"pid"`
	Name string   `json:"name"`
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd"`
}

// Terminal is a core terminal record.
type Terminal struct {
	Address    string            `json:"address"`
	PID        int               `json:"pid"`
	Name       *string           `json:"name"`
	Argv       []string          `json:"argv"`
	Cwd        string            `json:"cwd"`
	Cols       int               `json:"cols"`
	Rows       int               `json:"rows"`
	State      string            `json:"state"` // live | finished
	Reason     *string           `json:"reason"`
	ExitCode   *int              `json:"exit_code"`
	Labels     map[string]string `json:"labels"`
	Status     *Status           `json:"status"`
	Records    map[string]Status `json:"records"`
	Turn       uint64            `json:"turn"`
	Title      string            `json:"title"`
	Foreground *Foreground       `json:"foreground"`
	Parent     *string           `json:"parent"`
	Keep       bool              `json:"keep"`
	Template   *string           `json:"template"`
	CreatedMS  int64             `json:"created_ms"`
}

// Label returns a label or "".
func (t *Terminal) Label(k string) string {
	if t.Labels == nil {
		return ""
	}
	return t.Labels[k]
}

// Program is a short name for what runs: status app, foreground, else argv[0].
func (t *Terminal) Program() string {
	if t.Status != nil && t.Status.App != "" {
		return t.Status.App
	}
	if t.Foreground != nil && len(t.Foreground.Argv) > 0 {
		return filepath.Base(t.Foreground.Argv[0])
	}
	if t.Foreground != nil && t.Foreground.Name != "" {
		return t.Foreground.Name
	}
	if len(t.Argv) > 0 {
		return strings.TrimPrefix(filepath.Base(t.Argv[0]), "-")
	}
	return "sh"
}

// Folder is where it runs now, else where it started.
func (t *Terminal) Folder() string {
	if t.Foreground != nil && t.Foreground.Cwd != "" {
		return t.Foreground.Cwd
	}
	return t.Cwd
}

// Event is one notification on a subscription channel.
type Event struct {
	Method string `json:"method"`
	Params struct {
		Seq       uint64          `json:"seq"`
		Type      string          `json:"type"`
		Terminal  string          `json:"terminal"`
		Machine   string          `json:"machine"`
		Data      json.RawMessage `json:"data"`
		Terminals []Terminal      `json:"terminals"`
	} `json:"params"`
}

// Snapshot is the reply to events.subscribe.
type Snapshot struct {
	Seq       uint64     `json:"seq"`
	Terminals []Terminal `json:"terminals"`
}

// Apply updates terminals (by address) with one event. It reports whether
// the document named in a doc event changed (name returned) .
func Apply(terms map[string]*Terminal, ev *Event) (doc string) {
	p := &ev.Params
	t := terms[p.Terminal]
	switch p.Type {
	case "created", "restarted":
		var rec Terminal
		if json.Unmarshal(p.Data, &rec) == nil {
			if rec.Address == "" {
				rec.Address = p.Terminal
			}
			terms[rec.Address] = &rec
		}
	case "removed":
		delete(terms, p.Terminal)
	case "doc":
		var d struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(p.Data, &d)
		return d.Name
	}
	if t == nil {
		return ""
	}
	switch p.Type {
	case "lost":
		_ = json.Unmarshal(p.Data, t)
		t.Foreground = nil
	case "finished":
		_ = json.Unmarshal(p.Data, t)
		t.State = "finished"
		t.Foreground = nil
	case "keep":
		_ = json.Unmarshal(p.Data, t)
	case "status":
		var d struct {
			Status  *Status           `json:"status"`
			Records map[string]Status `json:"records"`
		}
		if json.Unmarshal(p.Data, &d) == nil {
			t.Status, t.Records = d.Status, d.Records
		}
	case "turn":
		var d struct {
			Turn uint64 `json:"turn"`
		}
		if json.Unmarshal(p.Data, &d) == nil {
			t.Turn = d.Turn
		}
	case "title":
		var d struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(p.Data, &d) == nil {
			t.Title = d.Title
		}
	case "labels":
		var d struct {
			Labels map[string]string `json:"labels"`
		}
		if json.Unmarshal(p.Data, &d) == nil {
			t.Labels = d.Labels
		}
	case "size":
		var d struct {
			Cols int `json:"cols"`
			Rows int `json:"rows"`
		}
		if json.Unmarshal(p.Data, &d) == nil {
			t.Cols, t.Rows = d.Cols, d.Rows
		}
	case "foreground":
		var fg *Foreground
		if json.Unmarshal(p.Data, &fg) == nil {
			t.Foreground = fg
		}
	}
	return ""
}

// AgentState maps core facts to the four states people see, the way the
// desktop app does: blocked/error → blocked, working → working, otherwise
// done when the turn is newer than what was seen, else idle. "" when the
// program never reported.
func (t *Terminal) AgentState() string {
	if t.Status == nil || t.Status.State == "" {
		return ""
	}
	switch t.Status.State {
	case "blocked", "error":
		return "blocked"
	case "working":
		return "working"
	}
	if t.Turn > seen(t) {
		return "done"
	}
	return "idle"
}

func seen(t *Terminal) uint64 {
	var n uint64
	for _, c := range t.Label("herdr.seen") {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + uint64(c-'0')
	}
	return n
}
