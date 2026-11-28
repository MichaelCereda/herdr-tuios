package ui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// Each machine's core keeps its own `herdr-app` document with its own ids.
// Like the desktop app, this view merges them: every id in a remote space
// (space, tab, node, terminal) reads as `rohan/<id>`, and writes go back to
// the machine that owns the space, with its local ids.

type machineDoc struct {
	d   *doc.Document
	ver uint64
}

type machineInfo struct {
	Name         string `json:"name"`
	Host         string `json:"host"`
	Target       string `json:"target"`
	State        string `json:"state"`
	Temporary    bool   `json:"temporary"`
	KeepsRunning *bool  `json:"keeps_running_after_logout"`
	LingerUser   string `json:"logout_linger_user"`
}

func (m *Model) loadMachines() {
	var res struct {
		Machines []machineInfo `json:"machines"`
	}
	if m.core.Call("machine.list", nil, &res) == nil {
		m.machines = m.machines[:0]
		for _, x := range res.Machines {
			if !x.Temporary { // an agent's short-lived sandbox: no spaces, as in the desktop
				m.machines = append(m.machines, x)
			}
		}
	}
}

func (m *Model) machineNames() []string {
	out := []string{""}
	for _, x := range m.machines {
		out = append(out, x.Name)
	}
	return out
}

func mapIDs(d *doc.Document, fn func(string) string) {
	for _, s := range d.Spaces {
		s.ID = fn(s.ID)
		for _, t := range s.Tabs {
			t.ID = fn(t.ID)
			t.Root.Walk(func(n, _ *doc.Node) {
				n.ID = fn(n.ID)
				if n.Terminal != "" {
					n.Terminal = fn(n.Terminal)
				}
				if n.Active != "" {
					n.Active = fn(n.Active)
				}
			})
		}
	}
}

// local is a qualified id as its own machine knows it.
func local(id string) string {
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		return id[i+1:]
	}
	return id
}

func qualifier(machine string) func(string) string {
	return func(id string) string {
		if machine == "" || strings.Contains(id, "/") {
			return id
		}
		return machine + "/" + id
	}
}

func unqualifier(machine string) func(string) string {
	return func(id string) string {
		if machine == "" {
			return id
		}
		return strings.TrimPrefix(id, machine+"/")
	}
}

// rebuild merges the machines' documents into m.doc.
func (m *Model) rebuild() {
	merged := &doc.Document{}
	if local := m.docs[""]; local != nil {
		merged.Extra = local.d.Extra
	}
	m.origin = map[string]string{}
	for _, name := range m.machineNames() {
		md := m.docs[name]
		if md == nil {
			continue
		}
		c := md.d.Clone()
		mapIDs(c, qualifier(name))
		for _, s := range c.Spaces {
			m.origin[s.ID] = name
			merged.Spaces = append(merged.Spaces, s)
		}
	}
	m.doc = merged
}

func (m *Model) getDoc(machine string) (*machineDoc, error) {
	var res struct {
		Value   json.RawMessage `json:"value"`
		Version uint64          `json:"version"`
	}
	params := map[string]any{"name": doc.Name}
	if machine != "" {
		params["on"] = machine
	}
	if err := m.core.Call("doc.get", params, &res); err != nil {
		return nil, err
	}
	d, err := doc.Parse(res.Value)
	if err != nil {
		return nil, err
	}
	return &machineDoc{d, res.Version}, nil
}

// fetchDoc reads every machine's document (a machine that can't answer
// keeps what was last read).
func (m *Model) fetchDoc() error {
	for _, name := range m.machineNames() {
		md, err := m.getDoc(name)
		if err != nil {
			if name == "" {
				return err
			}
			continue
		}
		m.docs[name] = md
	}
	m.rebuild()
	return nil
}

func (m *Model) fetchDocAsync(machine string) {
	go func() {
		if md, err := m.getDoc(machine); err == nil {
			m.post(docMsg{machine, md.d, md.ver})
		}
	}()
}

// mutate changes the shared layout with compare-and-swap, re-reading and
// re-applying fn on conflict. fn sees the merged document and must be safe
// to run again on a fresh copy.
func (m *Model) mutate(fn func(d *doc.Document) bool) error {
	for try := 0; try < 4; try++ {
		merged := m.doc.Clone()
		if !fn(merged) {
			return nil
		}
		// What fn made inside a remote space gets that machine's prefix now,
		// so ids callers keep match the next rebuild.
		for _, s := range merged.Spaces {
			owner, ok := m.origin[s.ID]
			if !ok {
				owner = m.onMachine
			}
			if owner != "" {
				mapIDs(&doc.Document{Spaces: []*doc.Space{s}}, qualifier(owner))
			}
		}
		conflict, err := m.write(merged)
		if err == nil {
			return nil
		}
		if !conflict {
			return err
		}
		if err := m.fetchDoc(); err != nil {
			return err
		}
	}
	return errors.New("the shared layout kept changing; try again")
}

// write splits the merged document by machine and saves what changed.
func (m *Model) write(merged *doc.Document) (conflict bool, err error) {
	parts := map[string]*doc.Document{}
	for _, name := range m.machineNames() {
		base := &doc.Document{}
		if md := m.docs[name]; md != nil {
			base.Extra = md.d.Extra
		}
		parts[name] = base
	}
	for _, s := range merged.Spaces {
		owner, ok := m.origin[s.ID]
		if !ok {
			owner = m.onMachine
		}
		if parts[owner] == nil {
			continue // its machine was forgotten: never move it to another
		}
		parts[owner].Spaces = append(parts[owner].Spaces, s)
	}
	for _, name := range m.machineNames() {
		d := parts[name].Clone() // the merged copy keeps its qualified ids
		mapIDs(d, unqualifier(name))
		old := m.docs[name]
		if old != nil {
			a, _ := json.Marshal(old.d)
			b, _ := json.Marshal(d)
			if string(a) == string(b) {
				continue
			}
		} else if len(d.Spaces) == 0 {
			continue
		}
		var ver uint64
		if old != nil {
			ver = old.ver
		}
		params := map[string]any{"name": doc.Name, "value": d, "version": ver}
		if name != "" {
			params["on"] = name
		}
		var res struct {
			Version uint64 `json:"version"`
		}
		if err := m.core.Call("doc.set", params, &res); err != nil {
			var rpc *hc.RPCError
			return errors.As(err, &rpc) && rpc.Data.Kind == "conflict", err
		}
		m.docs[name] = &machineDoc{d, res.Version}
	}
	m.rebuild()
	return false, nil
}

// machineOf is the machine a space lives on ("" here).
func (m *Model) machineOf(spaceID string) string { return m.origin[spaceID] }

// remoteHome is $HOME on a machine.
func (m *Model) remoteHome(machine string) string {
	var res struct {
		Stdout string `json:"stdout"`
	}
	if m.core.Call("machine.exec", map[string]any{"on": machine, "line": "printf %s \"$HOME\""}, &res) != nil {
		return ""
	}
	b, _ := base64.StdEncoding.DecodeString(res.Stdout)
	return string(b)
}

type sshHost struct{ alias, user, hostname string }

// sshHosts is the named Host entries (not patterns) of an ssh config and
// the files it includes, as ssh reads them (16 deep).
func sshHosts(path string, hosts []sshHost, depth int) []sshHost {
	b, err := os.ReadFile(path)
	if err != nil {
		return hosts
	}
	home, _ := os.UserHomeDir()
	cur := -1
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line[0] == '#' {
			continue
		}
		key, val, _ := strings.Cut(strings.Replace(line, "=", " ", 1), " ")
		val = strings.TrimSpace(val)
		switch strings.ToLower(key) {
		case "host":
			cur = -1
			for _, h := range strings.Fields(val) {
				if strings.ContainsAny(h, "*?!") || slices.ContainsFunc(hosts, func(x sshHost) bool { return x.alias == h }) {
					continue
				}
				hosts = append(hosts, sshHost{alias: h})
				cur = len(hosts) - 1
				break
			}
		case "match":
			cur = -1
		case "include":
			if depth >= 16 {
				continue
			}
			for _, p := range strings.Fields(val) {
				p = strings.Trim(p, `"`)
				switch {
				case strings.HasPrefix(p, "~/"):
					p = filepath.Join(home, p[2:])
				case !filepath.IsAbs(p):
					p = filepath.Join(home, ".ssh", p)
				}
				files, _ := filepath.Glob(p)
				for _, f := range files {
					hosts = sshHosts(f, hosts, depth+1)
				}
			}
		case "hostname":
			if cur >= 0 {
				hosts[cur].hostname = val
			}
		case "user":
			if cur >= 0 {
				hosts[cur].user = val
			}
		}
	}
	return hosts
}
