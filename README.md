# herdr-tuios

The Herdr terminal interface, rebuilt on **herdr-core** and **tuios**.

It does what `herdr` (the TUI) does — spaces, tabs, split panes, a sidebar
that knows which agent is working, blocked or done, keyboard and mouse — in
whatever terminal you already use. Underneath it is different:

- **herdr-core (`hc`) runs every terminal.** herdr-tuios owns no PTYs and
  no server. Quit it, update it or crash it and every program keeps running.
- **Same spaces as the desktop app, live.** Both read and write the core's
  `herdr-app` document and the `herdr.space` / `herdr.tab` / `herdr.seen`
  labels. Open a tab in one and it shows in the other.
- **tuios is the toolkit.** Each pane is a `tuios.dev/vt` emulator; key
  encoding (kitty keyboard, modifyOtherKeys, legacy) comes from tuios, and
  `tuios.dev/harness` reads the state of agents that don't report it.
- **Plugins like the desktop's mods.** herdr plugins run unchanged, plus
  docked panels, palette entries, key bindings, dialogs and storage.

## Build and run

```sh
go build -o herdr-tuios ./cmd/herdr-tuios
./herdr-tuios                      # opens (or creates) a space for this folder
./herdr-tuios --session work       # an isolated herdr-core session
./herdr-tuios --remote box         # a core on another machine, over ssh
```

Needs herdr-core installed (`hc` on PATH, or `HERDR_TUIOS_HC=/path/to/hc`).
`ctrl+b q` detaches; run it again to come back.

## Keys

herdr's defaults, prefix `ctrl+b`:

| | |
|---|---|
| `v` / `-` | split right / down |
| `h j k l` · `H J K L` | focus · swap pane |
| `tab` / `shift+tab` | next / previous pane |
| `x` · `z` · `r` | close · zoom · resize mode |
| `c` · `n` / `p` · `1..9` | new tab · next / previous · go to tab |
| `T` · `X` | rename · close tab |
| `N` · `W` · `D` · `G` | new · rename · close space · new worktree |
| `w` | navigate mode (spaces with ↑↓, panes with hjkl) |
| `g` | go to any agent or terminal (`/` search, `b w i d` filter) |
| `o` | jump to the agent that needs you |
| `[` | copy mode (vi motions, `/` `?` search, `v` `V` select, `y` yank) |
| `e` | scrollback in `$EDITOR` |
| `:` | command palette |
| `s` · `?` · `b` · `R` · `q` | settings · keys · sidebar · reload config · detach |

Mouse: click to focus, drag dividers and the sidebar edge, drag to select
(copies), double-click a word, wheel scrolls history, ctrl+click opens
links, right-click for menus.

## Config

`~/.config/herdr-tuios/config.toml`, in herdr's format — when it doesn't
exist, herdr's own `~/.config/herdr/config.toml` is read, so your keys,
theme and UI settings carry over. `herdr-tuios --default-config` prints the
template. Supported: `[keys]` (every action, `prefix`, `[[keys.command]]`
shell/pane/popup/plugin_action), `[theme]` (all herdr themes, `custom`,
`auto_switch`), `[ui]` (sidebar, tab bar, `tab_bar_right` entries, borders,
mouse, `window_title`, agent panel order, indicators, `[ui.toast]`,
`[ui.sound]`), `[terminal]` (shell, new_cwd), `[worktrees]`.

Themes can also be files in `~/.config/herdr-tuios/themes/` (`.toml` with
herdr's tokens) — and the desktop app's themes in
`~/.config/herdr-app/themes/*.json` show up too.

## Plugins

See [docs/plugins.md](docs/plugins.md). In short: a folder with a
`herdr-plugin.toml`; actions, event hooks, panes, link handlers (herdr's
format), plus **panels** docked beside the panes, palette entries, key
bindings, `ui prompt|confirm|pick` dialogs and a `store` kept in the core.
Examples in `examples/plugins/` (`changes` and `files` are the desktop
app's panels, as plugins).

```sh
herdr-tuios plugin link examples/plugins/changes
herdr-tuios plugin install owner/repo
```

## Drive it from scripts and agents

Every pane gets `HERDR_TUIOS=1`, `HERDR_BIN_PATH` and `HERDR_SOCKET_PATH`:

```sh
herdr-tuios pane split --direction down --command "npm test"
herdr-tuios agent list
herdr-tuios notification show "Build done" --sound done
herdr-tuios action invoke command_palette
herdr-tuios api call workspace.list
```

## Parity with herdr 0.9.5

| herdr | herdr-tuios |
|---|---|
| spaces, tabs, BSP splits, zoom, swap, resize, rename | yes (shared with the desktop app) |
| persistence across detach / restart | herdr-core keeps programs running; after a reboot kept terminals come back as shells and claude / codex / opencode are resumed (`[session] resume_agents_on_restore`) |
| agent states, done/seen, sidebar agents (grouped/priority) | yes: the program's OSC 7501 report, else its screen read with tuios's harness manifests (overrides in `~/.config/herdr-tuios/agent-detection/`) |
| notifications: in-app, terminal, system, sounds | yes |
| help, go to, settings, context and global menus, confirm, mobile layout | yes |
| copy mode, edit scrollback, mouse selection, links | yes |
| worktrees (new, open, remove; nested in the sidebar) | yes |
| popups and `[[keys.command]]` | yes |
| several machines in one sidebar, `--remote` | yes, through `hc machine` |
| plugins (actions, events, panes, link handlers) | yes, same manifest; plus panels, palette, keys, dialogs, store |
| CLI / socket API | all of herdr's methods and CLI grammar; herdr's own `herdr` CLI drives herdr-tuios (`HERDR_SOCKET_PATH`) |
| sidebar row tokens (`[ui.sidebar.*] rows`, `$custom` from `report-metadata`), scrollbars | yes |
| kitty graphics (`[terminal] kitty_graphics`) | yes, as Unicode placeholders: images are re-registered in the outer terminal (kitty, Ghostty, WezTerm) and scroll and clip with the text |

### Checked side by side with herdr-tui

`tools/parity/` runs both programs on fresh, isolated state and compares:

- **Screens**: `ui_compare.sh` types the same 60 keystroke and mouse steps
  into herdr 0.9.5 and herdr-tuios (splits, tabs, workspaces, help and its
  search, go to and its filters, settings, navigate/resize/copy modes, copy
  search with match highlights, rename, close, pane/space/tab/global menus,
  new/open worktree dialogs, tab clicks). At 60x20 (herdr's mobile layout),
  96x24 and 140x40 every screen line and every visible cell's colour is
  identical (`ui_diff.py`, `style_diff.py`), apart from the random branch
  name herdr suggests in the new-worktree dialog.
- **API**: `compare.py` sends 66 socket API steps to both; outcome, result
  type and fields match on all 66, with herdr's CLI or herdr-tuios's.
- **CLI**: `record.py` / `diff_requests.py`: herdr-tuios's CLI sends the same
  request as herdr's for all 92 command forms in `cli-cases.txt`.

### Checked side by side with the desktop app

A desktop app window and herdr-tuios on one (isolated) core: both list the
same spaces, tabs and panes, including another machine's; a tab and split
made in the desktop appear in the TUI, a rename, split and tab close made in
the TUI appear in the desktop; an agent's finished turn shows as done in
both, and focusing it in the TUI clears it in the desktop (`herdr.seen`).
Your desktop document round-trips through herdr-tuios without losing a field.

## Development

Tests and manual runs use isolated cores — never your real one:

```sh
go test ./...                                   # uses HC_SESSION=tuitest
HC_SESSION=tuidev hc run --bg --name tui ./herdr-tuios
HC_SESSION=tuidev go run ./tools/hcshot tui '<c-b>' v   # type keys, print the screen
```

Design: [docs/superpowers/specs/2026-11-24-herdr-tuios-design.md](docs/superpowers/specs/2026-11-24-herdr-tuios-design.md).
Key encoding adapted from tuios (MIT, see NOTICE).
