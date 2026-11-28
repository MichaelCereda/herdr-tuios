package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// Update handles one message, then lays out and attaches what shows.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	mdl, cmd := m.update(msg)
	m.sync()
	return mdl, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.ForegroundColorMsg:
		m.hostFg = colorHex(msg.Color)
		m.sendFacts()
	case tea.BackgroundColorMsg:
		m.hostBg = colorHex(msg.Color)
		m.sendFacts()
		dark := msg.IsDark()
		if dark != m.dark {
			m.dark = dark
			m.theme = themeFrom(m.cfg, dark)
		}
	case redrawMsg:
	case eventMsg:
		return m, m.onEvent(&msg.ev)
	case docMsg:
		if old := m.docs[msg.machine]; old == nil || msg.ver > old.ver {
			m.docs[msg.machine] = &machineDoc{msg.d, msg.ver}
			m.rebuild()
			m.adopt()
		}
	case coreLostMsg:
		m.quitting = true
		m.flash(fmt.Sprintf("lost herdr-core: %v", msg.err))
		return m, tea.Quit
	case tickMsg:
		m.expireToasts()
		return m, tick()
	case statusMsg:
		for len(m.statusText) <= msg.idx {
			m.statusText = append(m.statusText, "")
		}
		m.statusText[msg.idx] = msg.text
	case updateMsg:
		m.onUpdate(msg)
	case restartMsg:
		return m, tea.Quit
	case machineAddedMsg:
		m.onMachineAdded(msg)
	case toastMsg:
		m.toasts = append(m.toasts, msg.t)
	case execDoneMsg:
		if msg.err != nil {
			m.flash(msg.label + ": " + msg.err.Error())
		}
	case metaExpireMsg:
		for k, v := range msg.vals {
			if m.meta[msg.id][k] == v {
				delete(m.meta[msg.id], k)
			}
		}
	case attentionMsg:
		m.attention = bool(msg)
	case gfxMsg:
		return m, takeGfx()
	case detectMsg:
		return m, m.onDetect(msg)
	case detectAgainMsg:
		return m, m.detectTick()
	case ctlMsg:
		return m, m.onCtl(msg)
	case clipMsg:
		return m, tea.SetClipboard(string(msg))
	case popupDoneMsg:
		m.closePopup()
	case tea.KeyPressMsg:
		return m, m.onKey(msg)
	case tea.PasteMsg:
		if m.overlay != nil {
			m.overlay.paste(m, msg.Content)
			return m, nil
		}
		if p := m.inputPane(); p != nil {
			p.Paste(msg.Content)
		}
	case tea.MouseMsg:
		return m, m.onMouse(msg)
	case tea.FocusMsg:
		if p := m.inputPane(); p != nil {
			p.Focus(true)
		}
	case tea.BlurMsg:
		if p := m.inputPane(); p != nil {
			p.Focus(false)
		}
	}
	return m, nil
}

// onEvent applies a core event to the local copy.
func (m *Model) onEvent(ev *hc.Event) tea.Cmd {
	if ev.Method == "missed" {
		m.seq = ev.Params.Seq
		m.terms = map[string]*hc.Terminal{}
		for i := range ev.Params.Terminals {
			t := ev.Params.Terminals[i]
			m.terms[t.Address] = &t
		}
		m.loadMachines()
		for _, name := range m.machineNames() {
			m.fetchDocAsync(name)
		}
		return nil
	}
	if ev.Method != "event" {
		return nil
	}
	// Drop what a newer snapshot already covers.
	if ev.Params.Seq != 0 && ev.Params.Seq <= m.seq {
		return nil
	}
	m.seq = max(m.seq, ev.Params.Seq)
	var before string
	if t := m.terms[ev.Params.Terminal]; t != nil {
		before = m.stateOf(t)
	}
	if name := hc.Apply(m.terms, ev); name == doc.Name {
		m.fetchDocAsync(ev.Params.Machine)
		return nil
	}
	addr := ev.Params.Terminal
	switch ev.Params.Type {
	case "labels", "created":
		m.adopt()
	case "finished", "removed":
		// Its program ended: the pane goes, as in herdr.
		if _, _, n := m.doc.FindTerminal(addr); n != nil {
			m.emit("pane.exited", map[string]any{"pane_id": addr})
			m.detach(addr)
			m.removeTerminalFromDoc(addr)
		}
		if m.popup != nil && m.popup.addr == addr {
			m.closePopup()
		}
	case "restarted":
		m.detach(addr) // reattach to the new shell on the next frame
		if t := m.terms[addr]; t != nil {
			m.maybeResume(t)
		}
	case "foreground":
		if t := m.terms[addr]; t != nil {
			m.trackAgent(t)
		}
	}
	if t := m.terms[addr]; t != nil {
		after := m.stateOf(t)
		if after != before {
			return m.statusChanged(t, before, after)
		}
	}
	return nil
}

// statusChanged is every agent state change, whatever reported it (the
// core, pane.report_agent, the screen): plugin hooks, API subscribers, and
// a notification when it needs the person.
func (m *Model) statusChanged(t *hc.Terminal, before, after string) tea.Cmd {
	m.emit("pane.agent_status_changed", map[string]any{"pane_id": t.Address, "status": after, "previous": before})
	m.unsettleFor(t.Address, after)
	return m.notify(t, before, after)
}

// notify tells the person when an agent needs them: it blocked, or it
// finished a turn while they weren't looking.
func (m *Model) notify(t *hc.Terminal, before, after string) tea.Cmd {
	if after != "blocked" && after != "done" {
		return nil
	}
	if fn := m.focusedNode(); fn != nil && fn.Terminal == t.Address && m.overlay == nil {
		if after == "done" {
			m.markSeen(t.Address)
		}
		return nil
	}
	if m.notified[t.Address] == after+itoa(t.Turn) {
		return nil
	}
	m.notified[t.Address] = after + itoa(t.Turn)
	title := m.agentName(t)
	body := "finished"
	if after == "blocked" {
		body = "needs your input"
		if t.Status != nil && t.Status.Msg != "" {
			body = t.Status.Msg
		}
	}
	where := t.Label("where")
	m.playSound(t, after)
	return m.deliver(title, body+"  "+where, t.Address, after)
}

func (m *Model) onKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.overlay != nil {
		return m.overlay.key(m, msg)
	}
	switch m.mode {
	case modePrefix:
		m.mode = modeTerminal
		if msg.String() == "esc" {
			return nil
		}
		if m.keys.isPrefix(msg) { // prefix twice: send it through
			if p := m.inputPane(); p != nil {
				p.Key(msg)
			}
			return nil
		}
		if b, idx := m.keys.lookup(msg, true); b != nil {
			return m.do(b, idx)
		}
		return nil
	case modeNavigate:
		return m.navigateKey(msg)
	case modeResize:
		return m.resizeKey(msg)
	case modeCopy:
		return m.copyKey(msg)
	}
	if m.keys.isPrefix(msg) {
		m.mode = modePrefix
		return nil
	}
	if b, idx := m.keys.lookup(msg, false); b != nil {
		return m.do(b, idx)
	}
	if p := m.inputPane(); p != nil {
		p.ResetScroll()
		p.Key(msg)
	}
	return nil
}

// inputPane is where typing goes: the popup when open, else the focus.
func (m *Model) inputPane() interface {
	Key(tea.KeyPressMsg)
	Paste(string)
	Focus(bool)
	ResetScroll()
} {
	if m.popup != nil && m.popup.p != nil {
		return m.popup.p
	}
	if ps := m.panels[m.panelFocus]; ps != nil && ps.p != nil {
		return ps.p
	}
	if p := m.focusedPane(); p != nil {
		return p
	}
	return nil
}

func (m *Model) do(b *binding, idx int) tea.Cmd {
	if b.command != nil {
		return m.runCommand(b.command)
	}
	return m.action(b.action, idx)
}

// action runs a named action (herdr's names). Plugins and the palette use
// the same entry point.
func (m *Model) action(name string, idx int) tea.Cmd {
	if cmd, ok := m.desktopAction(name); ok {
		return cmd
	}
	s, t := m.space(), m.tab()
	switch name {
	case "help":
		m.overlay = newHelp(m)
	case "command_palette":
		m.overlay = newPalette(m)
	case "settings":
		m.overlay = newSettings(m)
	case "detach":
		m.detachOnly = true
		return tea.Quit
	case "reload_config":
		m.reloadConfig()
	case "open_notification_target":
		if a := m.attentionTarget(); a != nil {
			m.focusTerminal(a.Address)
		}
	case "workspace_picker":
		m.mode = modeNavigate
	case "goto":
		m.overlay = newGoto(m)
	case "new_workspace":
		if m.cfg.UI.PromptNewWorkspaceName {
			m.overlay = newPrompt("new workspace", "", func(v string) { m.newSpaceHere(v) })
		} else {
			m.newSpaceHere("")
		}
	case "new_worktree":
		m.overlay = newWorktreeCreate(m, "")
	case "open_worktree":
		m.overlay = newWorktreeOpen(m, "")
	case "remove_worktree":
		m.overlay = newWorktreeRemove(m, "")
	case "rename_workspace":
		if s != nil {
			id := s.ID
			// herdr fills in the name shown; empty goes back to the automatic name (desktop)
			m.overlay = newPrompt("rename workspace", spaceName(s), func(v string) { m.renameSpace(id, v) })
		}
	case "close_workspace":
		if s != nil {
			id, name := s.ID, spaceName(s)
			if config.True(m.cfg.UI.ConfirmClose, true) {
				m.overlay = newConfirm("Close space "+name+"?", "Its terminals end.", func() { m.closeSpace(id) })
			} else {
				m.closeSpace(id)
			}
		}
	case "previous_workspace":
		m.stepSpace(-1)
	case "next_workspace":
		m.stepSpace(1)
	case "switch_workspace":
		if idx >= 1 && idx <= len(m.doc.Spaces) {
			m.switchSpace(m.doc.Spaces[idx-1].ID)
		}
	case "previous_agent", "next_agent":
		m.stepAgent(map[bool]int{true: -1, false: 1}[name == "previous_agent"])
	case "focus_agent":
		if ag := m.agentList(); idx >= 1 && idx <= len(ag) {
			m.focusTerminal(ag[idx-1].Address)
		}
	case "new_tab":
		if config.True(m.cfg.UI.PromptNewTabName, true) {
			def := "1"
			if s != nil {
				def = fmt.Sprint(len(s.Tabs) + 1)
			}
			pr := newPrompt("new tab", def, func(v string) {
				if v == def {
					v = "" // the default number is not a name (herdr's default_name)
				}
				m.newTab(v)
			})
			pr.f.selected = true
			m.overlay = pr
		} else {
			m.newTab("")
		}
	case "rename_tab":
		if t != nil {
			id := t.ID
			m.overlay = newPrompt("Rename tab", t.Name, func(v string) { m.renameTab(id, v) })
		}
	case "previous_tab":
		m.stepTab(-1)
	case "next_tab":
		m.stepTab(1)
	case "switch_tab":
		if s != nil && idx >= 1 && idx <= len(s.Tabs) {
			m.switchTab(s.Tabs[idx-1].ID)
		}
	case "move_tab_previous":
		m.moveTab(-1)
	case "move_tab_next":
		m.moveTab(1)
	case "close_tab":
		if t != nil {
			id := t.ID
			if len(t.Root.Panes()) > 1 && config.True(m.cfg.UI.ConfirmClose, true) {
				m.overlay = newConfirm("Close this tab?", "Its terminals end.", func() { m.closeTab(id) })
			} else {
				m.closeTab(id)
			}
		}
	case "rename_pane":
		if n := m.focusedNode(); n != nil && t != nil {
			tid, nid := t.ID, n.ID
			m.overlay = newPrompt("Rename pane", n.Title, func(v string) { m.renamePane(tid, nid, v) })
		}
	case "edit_scrollback":
		m.editScrollback()
	case "clear_pane":
		if p := m.focusedPane(); p != nil {
			p.Write([]byte("\x0c"))
		}
	case "focus_pane_left", "focus_pane_right", "focus_pane_up", "focus_pane_down", "cycle_pane_next", "cycle_pane_previous":
		if m.panelFocus != "" {
			m.panelFocus = ""
			return nil
		}
		switch name {
		case "focus_pane_left":
			m.focusDir(-1, 0)
		case "focus_pane_right":
			m.focusDir(1, 0)
		case "focus_pane_up":
			m.focusDir(0, -1)
		case "focus_pane_down":
			m.focusDir(0, 1)
		case "cycle_pane_next":
			m.cyclePane(1)
		case "cycle_pane_previous":
			m.cyclePane(-1)
		}
	case "swap_pane_left":
		m.swapDir(-1, 0)
	case "swap_pane_right":
		m.swapDir(1, 0)
	case "swap_pane_up":
		m.swapDir(0, -1)
	case "swap_pane_down":
		m.swapDir(0, 1)
	case "last_pane":
		if t != nil {
			if id := m.lastFocus[t.ID]; id != "" && t.Root.Find(id) != nil {
				m.setFocus(t.ID, id)
			}
		}
	case "split_vertical":
		m.split(doc.Row)
	case "split_horizontal":
		m.split(doc.Column)
	case "close_pane":
		if m.popup != nil {
			m.closePopup()
			return nil
		}
		if n := m.focusedNode(); n != nil && t != nil {
			m.closeNode(t.ID, n.ID)
		}
	case "zoom", "fullscreen":
		m.toggleZoom()
	case "resize_mode":
		m.mode = modeResize
	case "resize_pane_left":
		m.resize(-1, 0)
	case "resize_pane_right":
		m.resize(1, 0)
	case "resize_pane_up":
		m.resize(0, -1)
	case "resize_pane_down":
		m.resize(0, 1)
	case "toggle_sidebar":
		m.view.SidebarCollapsed = !m.view.SidebarCollapsed
		m.view.save()
	case "copy_mode":
		m.enterCopy()
	default:
		if strings.HasPrefix(name, "panel:") {
			m.togglePanel(strings.TrimPrefix(name, "panel:"))
			return nil
		}
		if m.plugins.HasAction(name) {
			m.invokePluginAction(name, "keybinding")
		}
	}
	return nil
}

func (m *Model) navigateKey(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if a, ok := m.keys.nav[k]; ok {
		switch a {
		case "navigate_workspace_up":
			m.stepSpace(-1)
		case "navigate_workspace_down":
			m.stepSpace(1)
		case "navigate_pane_left":
			m.focusDir(-1, 0)
		case "navigate_pane_right":
			m.focusDir(1, 0)
		case "navigate_pane_up":
			m.focusDir(0, -1)
		case "navigate_pane_down":
			m.focusDir(0, 1)
		}
		return nil
	}
	switch k {
	case "esc", "enter", "q":
		m.mode = modeTerminal
	case "left":
		m.focusDir(-1, 0)
	case "right":
		m.focusDir(1, 0)
	case "tab":
		m.stepTab(1)
	case "shift+tab":
		m.stepTab(-1)
	default:
		if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
			if s := m.space(); s != nil && int(k[0]-'0') <= len(s.Tabs) {
				m.switchTab(s.Tabs[k[0]-'1'].ID)
			}
		}
	}
	return nil
}

func (m *Model) resizeKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "h", "left":
		m.resize(-1, 0)
	case "l", "right":
		m.resize(1, 0)
	case "k", "up":
		m.resize(0, -1)
	case "j", "down":
		m.resize(0, 1)
	case "H", "shift+left":
		m.resize(-3, 0)
	case "L", "shift+right":
		m.resize(3, 0)
	case "K", "shift+up":
		m.resize(0, -3)
	case "J", "shift+down":
		m.resize(0, 3)
	default:
		m.mode = modeTerminal
	}
	return nil
}

func (m *Model) stepAgent(d int) {
	ag := m.agentList()
	if len(ag) == 0 {
		return
	}
	cur := -1
	if n := m.focusedNode(); n != nil {
		for i, a := range ag {
			if a.Address == n.Terminal {
				cur = i
			}
		}
	}
	m.focusTerminal(ag[(cur+d+len(ag))%len(ag)].Address)
}

func (m *Model) reloadConfig() {
	cfg, err := config.Load()
	if err != nil {
		m.flash("config: " + err.Error())
		return
	}
	m.cfg = cfg
	m.applyViewSettings()
	m.keys = newKeymap(cfg)
	m.theme = themeFrom(cfg, m.dark)
	m.plugins.Load()
	m.rebuildKeys()
	m.flash("config reloaded")
}

type toast struct {
	title, body, addr, state string
	until                    time.Time
}

func (m *Model) expireToasts() {
	now := time.Now()
	keep := m.toasts[:0]
	for _, t := range m.toasts {
		if t.until.After(now) {
			keep = append(keep, t)
		}
	}
	m.toasts = keep
}
