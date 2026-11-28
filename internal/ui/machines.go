package ui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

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
	Why          string `json:"why"`
	Via          bool   `json:"via"`
	Session      string `json:"session"`
}

var rebuiltRe = regexp.MustCompile(`^a different core answers there \("[^"]+"\)$`)

// rebuilt: the machine was rebuilt or replaced; connecting adds it again
// (the desktop's Connect).
func (mc machineInfo) rebuilt() bool {
	return mc.State == "unreachable" && rebuiltRe.MatchString(mc.Why)
}

func (m *Model) machineInfo(name string) machineInfo {
	for _, x := range m.machines {
		if x.Name == name {
			return x
		}
	}
	return machineInfo{Name: name, State: "unreachable"}
}

func (m *Model) machineConnected(name string) bool {
	return name == "" || m.machineInfo(name).State == "connected"
}

// sbEntry is a row of the sidebar's spaces list: a space, or (once other
// machines are added, as the desktop's spaces sidebar) a machine's header,
// its connect line, or its "new space there" when it has none.
type sbEntry struct {
	kind string // space | machine | login | empty
	row  spaceRow
	mach string
}

func (m *Model) sidebarEntries(spaces []spaceRow) []sbEntry {
	if len(m.machines) == 0 { // one machine: herdr's list
		out := make([]sbEntry, len(spaces))
		for i, r := range spaces {
			out[i] = sbEntry{kind: "space", row: r}
		}
		return out
	}
	seen := map[string]bool{"": true}
	var remote []string
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			remote = append(remote, n)
		}
	}
	for _, mc := range m.machines {
		add(mc.Name)
	}
	for _, r := range spaces {
		add(m.machineOf(r.s.ID))
	}
	sort.Strings(remote)
	var out []sbEntry
	for _, n := range append([]string{""}, remote...) {
		out = append(out, sbEntry{kind: "machine", mach: n})
		if mc := m.machineInfo(n); n != "" && (mc.State == "needs_login" || mc.rebuilt()) {
			out = append(out, sbEntry{kind: "login", mach: n})
		}
		if m.view.FoldedMachines[n] {
			continue
		}
		k := 0
		for _, r := range spaces {
			if m.machineOf(r.s.ID) == n {
				out = append(out, sbEntry{kind: "space", row: r, mach: n})
				k++
			}
		}
		if k == 0 && m.machineConnected(n) {
			out = append(out, sbEntry{kind: "empty", mach: n})
		}
	}
	return out
}

// drawMachineEntry draws a machine's header (▾ name ─── + ●), its connect
// line, or its "new space there".
func (m *Model) drawMachineEntry(buf uv.Screen, y, sw int, e sbEntry) {
	th := &m.theme
	g := &m.geo
	bg := th.SidebarBg
	mc := m.machineInfo(e.mach)
	connected := m.machineConnected(e.mach)
	dim := uv.Style{Fg: th.Overlay0, Bg: bg}
	switch e.kind {
	case "login":
		what := "needs a login · "
		if mc.rebuilt() {
			what = "rebuilt · "
		}
		x := 3 + text(buf, 3, y, sw-4, what, uv.Style{Fg: th.Yellow, Bg: bg})
		text(buf, x, y, sw-x-1, "connect", uv.Style{Fg: th.Accent, Bg: bg, Attrs: uv.AttrBold})
		g.machineHits = append(g.machineHits, hit{0, sw, y, "login:" + e.mach})
		return
	case "empty":
		text(buf, 3, y, sw-4, "+ new space there", dim)
		g.machineHits = append(g.machineHits, hit{0, sw, y, "new:" + e.mach})
		return
	}
	chev := "▾ "
	if m.view.FoldedMachines[e.mach] {
		chev = "▸ "
	}
	label := e.mach
	if label == "" {
		label = "this computer"
	}
	right := sw - 4 // " + ●" at the end
	x := 1 + text(buf, 1, y, right-1, chev, uv.Style{Fg: th.Overlay1, Bg: bg})
	x += text(buf, x, y, right-x, label, uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold})
	if !connected {
		state := strings.ReplaceAll(orDefault(mc.State, "unreachable"), "_", " ")
		x += text(buf, x, y, right-x, " · "+state, dim)
	}
	for x++; x < right; x++ {
		buf.SetCell(x, y, &uv.Cell{Content: "─", Width: 1, Style: uv.Style{Fg: th.SurfaceDim, Bg: bg}})
	}
	g.machineHits = append(g.machineHits, hit{0, right, y, "fold:" + e.mach})
	if connected {
		text(buf, sw-3, y, 1, "+", uv.Style{Fg: th.Accent, Bg: bg, Attrs: uv.AttrBold})
		g.machineHits = append(g.machineHits, hit{sw - 4, sw - 1, y, "new:" + e.mach})
	}
	dot := uv.Style{Fg: th.Overlay0, Bg: bg}
	if connected {
		dot.Fg = th.Green
	}
	text(buf, sw-1, y, 1, "●", dot)
}

// machineClick runs a machine header's part: fold / unfold, a new space
// there, connect.
func (m *Model) machineClick(id string) tea.Cmd {
	what, name, _ := strings.Cut(id, ":")
	switch what {
	case "fold":
		if m.view.FoldedMachines[name] {
			delete(m.view.FoldedMachines, name)
		} else {
			m.view.FoldedMachines[name] = true
		}
		m.view.save()
	case "new":
		m.newSpaceOn(name)
	case "login":
		m.connectMachine(name)
	}
	return nil
}

// newSpaceOn makes a space on a machine ("" here), in its home there.
func (m *Model) newSpaceOn(mach string) {
	if mach == "" {
		m.newSpace("", m.startDir)
		return
	}
	m.onMachine = mach
	defer func() { m.onMachine = "" }()
	m.newSpace("", m.remoteHome(mach))
}

// connectMachine opens a terminal that logs in again (needs_login) or, for a
// machine rebuilt or replaced, adds it again under its name (the desktop's
// Connect); its spaces come back when that finishes.
func (m *Model) connectMachine(name string) {
	mc := m.machineInfo(name)
	hcb := hc.Binary()
	argv := []string{hcb, "machine", "login", name}
	if mc.rebuilt() {
		add := []string{hcb, "machine", "add"}
		if mc.Via {
			add = append(add, "--via")
		}
		add = append(add, mc.Target, "--name", name)
		if mc.Session != "" {
			add = append(add, "--session", mc.Session)
		}
		argv = []string{"sh", "-c", shellJoin([]string{hcb, "machine", "rm", name}) + " && " + shellJoin(add)}
	}
	s, tb := m.space(), m.tab()
	if s == nil || tb == nil {
		m.flash("open a space first")
		return
	}
	addr, err := m.runTerminal(s, tb, argv, "", map[string]string{"herdr.space": "", "herdr.tab": ""})
	if err != nil {
		m.flash(err.Error())
		return
	}
	m.openPopup(addr, "80%", "60%", "connect "+name, true)
	m.popup.onClose = func() {
		m.loadMachines()
		if m.machineConnected(name) {
			m.fetchDocAsync(name)
		}
	}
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
