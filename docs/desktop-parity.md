# herdr-tuios and the desktop app (herdr-app)

Every command in the desktop app's `docs/commands.md`, every shipped mod,
layout and settings section, and what herdr-tuios does for it.

- **yes**: herdr-tuios does it; *how* names the action (palette / `[keys]`
  / `herdr-tuios action invoke <name>`) or API method
  (`herdr-tuios api call <method> '<json>'`).
- **≈**: the same result in a terminal's terms.
- **n/a**: a window or GPU feature a terminal UI doesn't have.

Evidence: **e2e** = `tools/parity/features.py`, **screens** =
`tools/parity/ui_compare*.sh` against herdr-tui, **unit** = `go test ./...`.

## Commands

| desktop command | herdr-tuios | how | evidence |
|---|---|---|---|
| `space.new` (name, folder, tab, argv, task, machine, focus) | yes | `api call space.new`; `new_workspace`; on a remote space, new spaces go to its machine, in its home | e2e (space on a machine, over real ssh) |
| `space.close` | yes | `close_workspace`, space menu, `workspace close` | screens, API |
| `space.rename` | yes | `rename_workspace`, space menu | screens, API |
| `space.move` | yes | drag in the sidebar, `workspace move` | screens (drag vs herdr), API |
| `tab.new` (name, space, folder, argv, task, focus) | yes | `api call tab.new`; `new_tab`, New menu | e2e (argv + task) |
| `tab.new` with `mod` / `props` | ≈ | plugin panes and panels (`plugin pane open`, `[[panels]]`) | e2e |
| `tab.close` | yes | `close_tab`, tab menu, middle click | screens, API |
| `tab.rename` | yes | `rename_tab`, tab menu | screens |
| `tab.move` (index, by) | yes | drag in the tab bar, `move_tab_previous/next`, `tab move` | screens (drag vs herdr), API |
| `pane.split` (direction, argv) | yes | `split_vertical/horizontal`, pane menu, `pane split` | screens, API |
| `pane.split` with `mod` | ≈ | plugin panels beside the panes | e2e |
| `pane.close` | yes | `close_pane`, pane menu | screens, API |
| `terminal.open` (place tab/right/down) | yes | `tab.new` / `pane split` with argv | e2e, API |
| `terminal.keep` | yes | `keep_as_tab`, agent menu "Keep as tab", `api call terminal.keep` | e2e |
| `terminal.park` | yes | `park_pane`, agent menu "Park", `api call terminal.park` | e2e |
| `terminal.right_click` | yes | pane menu "Send right-clicks to pane" (label `herdr.right-click`) | screens |
| `terminal.pin` | yes | `pin_agent`, agent menu, `api call terminal.pin` (label `herdr.pinned`) | e2e |
| `terminal.kill` | yes | `pane close`, closing a pane / tab | API |
| `space.select` / `.next` / `.prev` | yes | `switch_workspace`, `next/previous_workspace`, click | screens |
| `tab.select` / `.next` / `.prev` | yes | `switch_tab`, `next/previous_tab`, click | screens |
| `tab.settle` / `tab.unsettle` | yes | `settle_tab`, `unsettle_tabs`, `api call tab.settle` | e2e (hidden, back when an agent needs you) |
| `pane.zoom` | yes | `zoom` | screens |
| `pane.rename` | yes | `rename_pane`, pane menu | screens |
| `pane.focus` / `pane.go` | yes | click, `focus_pane_*`, navigate mode, `pane focus` | screens, API |
| `pane.resize` | yes | resize mode, divider drag, `pane resize` | screens, API |
| `pane.swap` | yes | `swap_pane_*`, pane menu "Swap with focused pane" | screens, API |
| `terminal.peek` | yes | sub-agent row click, ctrl+click on `t7` / `vps/t7` in text, `api call terminal.peek` | e2e |
| `terminal.show` | ≈ | peek (over the tab) | e2e |
| `terminal.select_all` | yes | `select_all` (screen and scrollback to the clipboard) | e2e |
| `terminal.select` / `adjust_selection` / `clear_selection` / `copy` | yes | copy mode (v / V, motions, y), mouse selection | screens, e2e |
| `terminal.scroll` | yes | wheel, copy mode (g / G / pages), API | screens |
| `terminal.paste` | yes | bracketed paste | — |
| `terminal.paste_image` | yes | `remote_image_paste` (herdr's) | — |
| `terminal.search` | yes | copy mode `/` `?` with match counter and highlights | screens |
| `agent.focus` / `.next` / `.prev` | yes | click, `next_agent`, `previous_agent`, `agent focus` | API |
| `agent.select` (index) | yes | `focus_agent N`, `api call agent.select` | API |
| `layout.switch` / `clone` / `set` / `toggle` / `show` / `hide` / `resize` / `reset` | yes | layouts: shipped `herdr`, `terminals`, `focus`; yours in `~/.config/herdr-tuios/layouts/*.toml` (sidebar shown/collapsed/hidden + width, tab bar top/bottom/hidden, plugin panels + sizes); `layout_switch`, `api call layout.*` | e2e, unit (`TestLayouts`) |
| `layout.select` (a stack's child) | yes | panels docked on one side are a stack: `api call layout.select '{"stack":"right","child":"…"}'` shows one | e2e |
| `mod.open` / `mod.clone` | yes (plugins) | plugins are the TUI's mods, in any language, JavaScript included (`examples/plugins/agents-js`): `plugin pane open`, `plugin panel toggle`; clone = copy the folder and `plugin link` it | e2e |
| `overlay.close` | yes | esc / prefix+x on popups | screens |
| `app.help` | yes | `help` (herdr's keys dialog) | screens |
| `app.palette` | yes | `command_palette` (every action, plugin entries) | e2e |
| `app.settings` (look, alerts, updates) | yes | `settings`: theme, indicators, sound, toasts, integrations (herdr's) | screens |
| `app.theme` | yes | settings → theme, `[theme]`, the desktop's `themes/*.json` | e2e |
| `app.update_core` | yes | `update_core`: the hc this app runs on, `hc update`, in a popup | e2e (with a stand-in `hc update`; the real one would replace your hc) |
| `app.check_updates` / `app.update` | yes | `check_updates`, `update` (and herdr's "update ready" in the global menu): install with `tools/install.sh`, which records the source checkout; update pulls, rebuilds and restarts the UI, terminals keep running | e2e (a checkout, a newer commit, update, restart on it) |
| `app.welcome` | yes | herdr's first-run welcome (`onboarding`), and `api call app.welcome` | screens (`ui_compare_onboarding.sh`, 120/120), e2e |
| `app.whats_new` | yes | `whats_new`; opens by itself once after the version changes (embedded changelog) | e2e, unit |
| `app.feedback` (message, from) | yes | `feedback` (a draft in `$VISUAL`), `api call app.feedback`: kept in `~/.config/herdr-tuios/feedback/` for the person to review and send | e2e, unit |
| `app.reset` | ≈ | `reload_config`; delete `~/.config/herdr-tuios/config.toml` |  |
| `app.zoom_in` / `zoom_out` / `zoom_reset` | yes, where the terminal takes it | `zoom_in` / `zoom_out` / `zoom_reset`: xterm font steps (OSC 50) and kitty `set-font-size` | unit (the sequences) |
| `app.quit` / `app.hide` | yes | `quit` (terminals keep running), `app.hide` = minimize | unit |
| `app.hide_others` / `app.show_all` | yes (macOS) | `hide_others`, `show_all` (System Events, as the desktop's menu items) | — (not run in tests: it would hide your other apps) |
| `window.close` / `minimize` / `maximize` | yes, where the terminal takes it | `quit`, `window_minimize`, `window_maximize` (toggle): XTWINOPS | unit (the sequences) |

## Shipped mods

| mod | herdr-tuios | evidence |
|---|---|---|
| agents (sidebar list, priority / grouped, pins, "Needs you", sub-agents) | sidebar agents (herdr's), pins first, sub-agents under their parent, row menu: Pin / Mark unread / Park / Peek / Keep as tab | e2e, screens |
| spaces (sidebar, worktree groups, drag) | sidebar spaces, nested worktrees, collapse, drag | screens, worktree screens |
| tabs | tab bar (herdr's), drag, menu | screens |
| pane (pane header) | pane frames with names (herdr's) | screens |
| peek | peek popup | e2e |
| picker / prompt / confirm | herdr's dialogs; for plugins `ui pick / prompt / confirm` | e2e |
| toast | in-app toasts | e2e |
| help | keys dialog | screens |
| menu / new-menu | global and context menus (herdr's); `new_menu`: terminal, installed agents, space, worktrees | screens, e2e |
| worktree | new / open / delete worktree dialogs | worktree screens |
| machine-add | `machines` (list, remove), `add_machine`: hosts from `~/.ssh/config` (and its Includes) or a typed target; a terminal running `hc machine add` when it needs an answer; the Mac Full Disk Access and Linux linger notes | e2e, unit (`TestSSHHosts`, `TestNeedsAnswer`) |
| changes | `examples/plugins/changes` (plugin panel) | e2e |
| files | `examples/plugins/files` (plugin panel) | e2e |
| workspace-chrome / workspace-status | tab bar status and sidebar git line (herdr's) | screens |
| terminals-bar / terminals-pane ("Terminals" layout) | the `terminals` layout (no sidebar, tabs on top) | e2e |
| win98 (layout and theme) | the desktop's shipped themes `win98` and `atom-one-dark` are bundled (settings → theme, `[theme] name`); the win98 window chrome itself is GPU-drawn | e2e (themes listed) |

## Shared state

| desktop | herdr-tuios | evidence |
|---|---|---|
| layout document `herdr-app` (spaces, tabs, splits; unknown fields kept) | read and written; checked with the desktop app open | unit (`TestRoundTripKeepsUnknown`), e2e |
| `herdr.seen` (done until looked at, once per turn, mark unread = turn − 1) | yes | e2e |
| `herdr.pinned` | yes | e2e |
| machines (`hc machine`), remote ids `vps/t7` | yes | e2e (second core; real ssh) |
| closing the window leaves terminals running; kept panes after a reboot | yes, and claude / codex / opencode resume | e2e |

## Settings sections

| desktop | herdr-tuios |
|---|---|
| Look: font size, colours, scroll speed | `zoom_in` / `zoom_out` / `zoom_reset` (where the terminal takes them), themes, `[ui] mouse_scroll_lines`; the font face, line height and cell width are the host terminal's own settings |
| Alerts: sounds, notifications | settings → sound, toasts (in-app, terminal, system) |
| Updates | settings → integrations; `update_core` |
| Machines | `machines`, `add_machine` |
| Privacy (telemetry) | nothing to turn off: herdr-tuios sends no telemetry |

## Desktop CLI (`herdr-app ls / status / commands / --skill`)

`herdr-tuios status`, `herdr-tuios action list` (every action), `herdr-tuios
api call ui.state`, and herdr's full CLI (`workspace / tab / pane / agent
list`).
