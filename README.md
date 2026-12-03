# herdr-tuios

A terminal interface for [Herdr](https://github.com/herdrdev/herdr), rebuilt
on **herdr-core** and **tuios**.

> An independent project: not made by or affiliated with the Herdr authors.
> It works with their herdr-core, desktop app, CLI and plugins.

![herdr-tuios: agents in spaces across two machines; jumping to the one that needs an answer](docs/demo.gif)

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
- **Your other machines in the same sidebar.** Add a VPS, a Mac mini or a
  box at home over ssh (from your `~/.ssh/config` or `user@host`); its
  spaces and agents show next to yours and keep running while your laptop
  sleeps.
- **Plugins like the desktop's mods.** herdr plugins run unchanged, plus
  docked panels, palette entries, key bindings, dialogs and storage.

## Install

macOS and Linux (x86_64, arm64):

```sh
curl -fsSL https://raw.githubusercontent.com/MichaelCereda/herdr-tuios/main/install.sh | sh
```

It installs `~/.local/bin/herdr-tuios` (`HERDR_TUIOS_BIN` to change it,
`HERDR_TUIOS_VERSION=0.2.0` for a given version) after checking the
release's checksums. herdr-tuios runs on herdr-core; if `hc` isn't
installed:

```sh
curl -fsSL https://releases.herdr.dev/core/install.sh | sh
```

From source (Go 1.27+): `go install github.com/MichaelCereda/herdr-tuios/cmd/herdr-tuios@latest`,
or `tools/install-from-source.sh` in a checkout.

## Run

```sh
herdr-tuios                      # opens (or creates) a space for this folder
herdr-tuios --session try        # an isolated herdr-core session, to try it out
herdr-tuios --remote box         # a core on another machine, over ssh
```

`ctrl+b q` detaches; run it again to come back. `hc` is found on PATH, in
`~/.local/bin`, or at `HERDR_TUIOS_HC=/path/to/hc`.

**Check for updates** / **update** (palette, or herdr's "update ready" in the
global menu) fetch the latest release, or, for a build from
`tools/install-from-source.sh`, pull and rebuild that checkout; then the UI
restarts and terminals keep running. After an update, **what's new** shows
the changelog once.

## Other machines

Add machines and work on them from the same sidebar, as in the desktop app:

- **Add a machine**: click **+ add machine** at the foot of the sidebar,
  or palette (`ctrl+b :`) → *Add a machine*, or *New…* → *Add a machine…*.
  Pick a host from your `~/.ssh/config` (its `Include`s
  too) or type how ssh reaches it: `box`, `user@10.0.0.7`,
  `user@10.0.0.7:2222`.
- A host that needs an answer (a password, a new host key, installing
  herdr-core there) opens a terminal running `hc machine add` so you can
  answer it. A Mac gets a note to give herdr-core Full Disk Access; a Linux
  box that ends programs at logout gets the `loginctl enable-linger` line.
- The sidebar then groups spaces under a header per machine,
  `▾ this computer ── + ●` first: click a header to fold or unfold it, its
  `+` (or "+ new space there") for a new space on that machine, in its
  home. `●` is green while connected; otherwise the header says why. A
  machine that needs a login, or was rebuilt, gets a **connect** line: it
  opens a terminal running `hc machine login`, or adds the new one under the
  same name. *Machines* (palette) lists and removes them; the programs keep
  running there. `[ui.sidebar] add_machine = false` hides the foot entry.
- Also from a shell: `hc machine add box`, or run the whole UI against a
  remote core with `herdr-tuios --remote box`.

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

Every row is backed by an automated check (all in this repo, all on
isolated herdr-core sessions): **screens** = `tools/parity/ui_compare.sh`
and `ui_compare_worktrees.sh` against herdr-tui itself; **API/CLI** =
`compare.py` / `diff_requests.py` against herdr-tui; **e2e** =
`tools/parity/features.py`; **unit** = `go test ./...`.

| herdr feature | herdr-tuios | evidence |
|---|---|---|
| spaces, tabs, splits, zoom, swap, resize, rename, close | yes; layout shared with the desktop app | screens, API/CLI, unit (`TestResizeAndSwap`, `TestSplitTabsClose`) |
| sidebar (spaces, agents grouped/priority, collapse, row tokens, `$custom` from `report-metadata`) | yes | screens, e2e (`sidebar $token`), worktree screens |
| tab bar, mode bar, mobile layout (narrow screens) | yes | screens at 60x20, 96x24, 140x40 |
| help + search, go to + filters, settings, rename / new-tab prompts, confirm | yes | screens |
| context menus (pane, space, tab) and the global menu | yes | screens |
| copy mode, search with match highlights and counter | yes | screens |
| mouse selection copy (OSC 52), edit scrollback in `$VISUAL` | yes | e2e |
| links: ctrl+click, plugin link handlers | yes | e2e |
| worktrees: new, open, delete, nested children, collapse/expand | yes | worktree screens (288/288 lines), e2e |
| agent states from the agent's report (`pane report-agent`) | yes, incl. done until seen | e2e, API |
| agent states from the screen (no report; tuios harness manifests) | yes | e2e (a process named claude), unit (`TestHarnessIdentifiesAndClassifies`, `TestDetectedTurnBecomesDone`) |
| notifications: in-app toast, terminal (OSC 777/9), off; blocked/done alerts | yes | e2e, unit (`TestNotificationDelivery`) |
| sounds: done / request, per-agent mute, droid muted by default | yes | unit (`TestSoundChoice`) |
| persistence: client restart keeps programs and layout | yes (herdr-core keeps them) | e2e |
| after a reboot: kept terminals come back as shells, claude/codex/opencode resume | yes | e2e (core stopped and restarted, the agent comes back in its pane) |
| popups and `[[keys.command]]` | yes | e2e |
| several machines in one sidebar | yes, through `hc machine` | e2e (a second core added with `hc machine add --via`) |
| plugins: actions, event hooks, panes, link handlers | yes, herdr's manifest | e2e, unit (`TestExamplePlugin`, `TestEventHookRuns`) |
| kitty graphics | yes, as Unicode placeholders | e2e (image reaches the outer terminal), unit |
| CLI / socket API | all of herdr's methods and CLI grammar; herdr's own CLI drives herdr-tuios | API 66/66, CLI 92/92 |

### Beyond herdr-tui: plugins and the desktop app's features

Every desktop command, mod and setting, mapped one by one:
[docs/desktop-parity.md](docs/desktop-parity.md). Highlights:

| feature | evidence |
|---|---|
| plugin panels docked beside the panes | e2e (`hello.files`) |
| plugin palette entries, key bindings, `ui prompt/confirm/pick` dialogs, `store` in herdr-core | e2e |
| plugin enable / disable / link / install | e2e (link, disable), unit |
| the desktop app's Changes panel, as a plugin (`examples/plugins/changes`) | e2e (lists the focused folder's git changes) |
| the desktop app's shared layout document (`herdr-app`) | e2e (`tools/hcdoc`), checked with the desktop app open (below) |
| the desktop app's themes (`~/.config/herdr-app/themes/*.json`) | e2e |
| pinned agents (`herdr.pinned`), mark unread, sub-agents with peek / keep as tab / park | e2e |
| settled tabs, select all, New menu (start an installed agent), `space.new` / `tab.new` with argv + task | e2e |
| machines dialog, add over ssh (hosts from `~/.ssh/config`, a terminal for hosts that ask), spaces on a remote machine in its home | e2e (real ssh), unit (`TestSSHHosts`) |
| drag to reorder spaces and tabs | screens (against herdr) |
| layouts: `herdr`, `terminals`, `focus` and your own (`~/.config/herdr-tuios/layouts/*.toml`): sidebar, tab bar, plugin panels; `layout.*` commands | e2e, unit |
| the desktop's Files panel (`examples/plugins/files`), core update (`update_core`) | e2e |
| plugins in JavaScript (`examples/plugins/agents-js`), the desktop's win98 / atom-one-dark themes | e2e |
| what's new, check for updates, update and restart, feedback drafts, welcome | e2e |
| window minimize / maximize, font size, hide others / show all (sent to the host terminal / macOS) | unit |

### Checked side by side with herdr-tui

`tools/parity/` runs both programs on fresh, isolated state and compares:

- **Screens**: `ui_compare.sh` types the same 65 keystroke and mouse steps
  into herdr 0.9.5 and herdr-tuios (splits, tabs, workspaces, help and its
  search, go to and its filters, settings, navigate/resize/copy modes, copy
  search with match highlights, rename, close, pane/space/tab/global menus,
  new/open worktree dialogs, tab clicks, dragging spaces and tabs). At 60x20 (herdr's mobile layout),
  96x24 and 140x40 every screen line and every visible cell's colour is
  identical (`ui_diff.py`, `style_diff.py`). The one random element, the
  branch name herdr suggests in the new-worktree dialog
  (`worktree/<adjective>-<noun>-<hex>`, herdr's generator, reimplemented
  and tested), is masked on both sides; the rest of those lines compares.
- **Welcome**: `ui_compare_onboarding.sh`: the first-run welcome, continue
  to settings, and no welcome after a restart (120/120 lines, every cell).
- **Worktrees**: `ui_compare_worktrees.sh` runs herdr first and herdr-tuios
  second on the same repo and paths: create two worktrees from the space
  menu, the nested sidebar, menus, collapse/expand, open dialog, delete.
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

Design: [docs/design.md](docs/design.md). Releases: push a `vX.Y.Z` tag
matching `version` in `cmd/herdr-tuios/main.go` and a CHANGELOG section;
`.github/workflows/release.yml` builds and publishes.

The demo GIF is recorded with [vhs](https://github.com/charmbracelet/vhs) in
a made-up home with pretend agents: `tools/demo/record.sh`.

MIT, see LICENSE. Key encoding adapted from tuios (MIT) and the bundled
desktop themes (Apache-2.0): see NOTICE.
