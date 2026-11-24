# herdr-tuios — design

## Intent

A new Herdr terminal interface. Same job as `herdr` 0.9.x (the TUI): spaces,
tabs, split panes, agent awareness, keyboard + mouse, in whatever terminal
you already use. Two changes underneath:

1. **herdr-core (`hc`) is the runtime.** The TUI owns no PTYs and no server.
   Every pane is an `hc` terminal; the TUI is a viewer, like the desktop app.
2. **tuios is the toolkit.** Terminal emulation, key encoding, themes and the
   program-status codec come from the published `tuios.dev/*` Go modules.

Then: desktop-app-style extensibility (plugins, palette, layouts, keys, themes)
for the terminal.

## Goals

- Parity with herdr-tui's user-facing features (see Parity checklist).
- Same spaces/tabs as the desktop app, live: both read and write the core
  document `herdr-app` and the `herdr.space` / `herdr.tab` / `herdr.seen` /
  `herdr.pinned` labels. Open a tab in one, it appears in the other.
- Terminals survive the TUI quitting, updating, crashing (core keeps them).
- Plugins: herdr-plugin.toml compatible, plus desktop-like palette entries,
  keybinds, panels (a plugin pane is a program in an hc terminal), themes.

## Non-goals

- Running desktop mods (QuickJS + GPUI). No GPU UI in a terminal.
- Re-implementing herdr's own server, socket API or session.json.
- Forking tuios.

## Anti-goals

- Breaking the user's live desktop setup. The TUI must never rewrite the shared
  document in a way the desktop app can't read: unknown fields are preserved,
  writes are compare-and-swap on the doc version.
- Killing terminals it didn't create without an explicit close.

## Approaches considered

1. **Fork tuios, add a herdr-core pane source in its daemon** (`paneIO` seam,
   modelled on `remote_pane.go`). Most features arrive free (tuios already
   clones herdr's API and plugins). But tuios's daemon stays the source of
   truth, so spaces never match the desktop app; three emulators per pane;
   and a permanent fork of ~750k fast-moving lines.
2. **Fork tuios, swap the client backend to talk to hc.** 72 client methods
   over ~100 files, most with no hc equivalent. Rejected.
3. **New Go client on tuios libraries + hc (chosen).** Bubble Tea v2 app,
   `tuios.dev/vt` emulator per pane, tuios key encoding, swatch themes; hc is
   the only runtime; shared document with the desktop app. Cost: we build the
   window-manager UX ourselves, but herdr-tui's UX (sidebar, tab bar, BSP
   splits, overlays) is small next to tuios's.

Chosen: 3. Decided autonomously (user set this as an unattended goal).

## Architecture

```
cmd/herdr-tuios        main, CLI flags
internal/hc            hc client: spawn `hc connect`, hello framed, channel
                       mux, RPC, events.subscribe, terminal.attach streams
                       with credit flow control
internal/doc           shared `herdr-app` document: Space/Tab/Node tree with
                       unknown-field preservation, CAS writes, tree ops
                       (split, close, swap, resize, move)
internal/view          this screen's private state (~/.config/herdr-tuios/view.json)
internal/pane          one attached terminal: vt emulator, stream pump,
                       key/mouse encoding, render into a cell buffer
internal/ui            Bubble Tea model: layout, sidebar, tab bar, modes
                       (terminal, prefix, navigate, resize, copy), overlays
internal/config        config.toml (herdr-tui compatible keys/ui/theme subset)
internal/plugin        herdr-plugin.toml loader + runner (phase 2)
```

Agent state comes only from core `status`/`turn` facts (OSC 7501 emitted by
the agents), mapped like the desktop app: blocked/error → blocked, working →
working, else done when `turn > herdr.seen`, else idle.

## Isolation for development

All tests and manual runs use `HC_SESSION=tuidev` (a separate core). Never
the user's default core.

## Parity checklist (herdr-tui 0.9.5)

P0 (usable daily): spaces, tabs, BSP splits right/down, close, focus h/j/k/l,
cycle, zoom, resize mode, swap, rename (space/tab/pane), sidebar (spaces +
agents with state), tab bar, prefix keys (ctrl+b) with herdr's default map,
mouse focus/click/scroll, scrollback, detach (`q`), agent states + done/seen.

P1: navigate mode, Go To picker, help overlay, confirm close, context menus,
copy mode (vi motions, search, yank via OSC 52), notifications (toast,
terminal, system, sound), worktrees (create/open/remove), themes + custom,
config reload, window title, collapsible sidebar, custom key commands
(shell/pane/popup), popups.

P2: remote machines (hc `machine.*`, `on:`), settings overlay, edit scrollback,
link ctrl+click, plugin system, command palette, status entries.

What's left to the builder: visuals details, exact defaults where herdr's
config has no hc equivalent.
