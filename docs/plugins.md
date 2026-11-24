# Plugins

A plugin is a folder with a `herdr-plugin.toml`. herdr's plugins work
unchanged; herdr-tuios adds what the desktop app's mods can do that a
terminal can: panels docked beside the panes, palette entries, key
bindings, dialogs and storage.

Plugins are programs (any language). Every command is an argv run without
a shell, in the plugin's folder. They drive the app with the `herdr-tuios`
CLI (`$HERDR_BIN_PATH`).

## Install

```sh
herdr-tuios plugin link ./my-plugin          # local, live edits
herdr-tuios plugin install owner/repo[/dir]  # from GitHub, runs [[build]]
herdr-tuios plugin list | enable | disable | uninstall | reload
```

Installed plugins live in `~/.config/herdr-tuios/plugins/<id>`; links and
on/off state in `plugins/plugins.json`. Settings → Plugins toggles them too.

## Manifest

```toml
id = "hello"                 # required
name = "Hello"               # required
version = "0.1.0"
min_herdr_version = "0.9.0"
description = "…"
platforms = ["macos", "linux"]   # optional, also per entry

[[build]]                    # GitHub installs only
command = ["make"]

[[startup]]                  # once when the app starts
command = ["./start.sh"]

[[actions]]                  # plugin.id.action: palette, menus, keys, CLI
id = "greet"
title = "Say hello"
contexts = ["global", "workspace", "tab", "pane", "selection"]
key = "prefix+alt+h"         # herdr-tuios: bind a key
command = ["sh", "-c", "$HERDR_BIN_PATH notification show hi"]

[[events]]                   # hooks
on = "pane.agent_status_changed"   # or "*"
command = ["./on-status.sh"]

[[panes]]                    # a program shown on demand
id = "clock"
title = "Clock"
placement = "popup"          # overlay (default) | popup | split | tab | zoomed
width = "60%"
height = "20"
command = ["./clock.sh"]

[[link_handlers]]            # ctrl+click on a matching URL
id = "issues"
pattern = "^https://github\\.com/.+/issues/[0-9]+$"
action = "greet"

# herdr-tuios additions

[[panels]]                   # docked beside the panes, like a desktop mod
id = "files"
title = "Files"
place = "right"              # left | right | bottom
size = "32"                  # cells or "30%"
key = "prefix+alt+f"         # toggles it
command = ["./files.sh"]

[[palette]]                  # only in the command palette (prefix :)
id = "pick"
title = "Hello: pick a greeting"
command = ["./pick.sh"]

[[keys]]                     # bind keys to actions (yours or another plugin's)
key = "prefix+alt+g"
action = "greet"
```

## Events

`workspace.created|closed|focused`, `tab.created|closed|focused`,
`pane.created|closed|focused|exited`, `pane.agent_status_changed`,
`worktree.created|opened|removed`. The hook gets `HERDR_PLUGIN_EVENT` and
`HERDR_PLUGIN_EVENT_JSON` (`{"event": …, "data": {…}}`).

## Environment

Every command gets herdr's variables: `HERDR_ENV=1`, `HERDR_BIN_PATH`,
`HERDR_SOCKET_PATH`, `HERDR_PLUGIN_ID`, `HERDR_PLUGIN_ROOT`,
`HERDR_PLUGIN_CONFIG_DIR`, `HERDR_PLUGIN_STATE_DIR`,
`HERDR_PLUGIN_CONTEXT_JSON` (`workspace_id/label/cwd`, `tab_id/label`,
`focused_pane_id/cwd/agent/status`, `selected_text`, `invocation_source`,
`clicked_url`, …), `HERDR_WORKSPACE_ID`, `HERDR_TAB_ID`, `HERDR_PANE_ID`;
per kind `HERDR_PLUGIN_ACTION_ID`, `HERDR_PLUGIN_EVENT(_JSON)`,
`HERDR_PLUGIN_ENTRYPOINT_ID`, `HERDR_PLUGIN_CLICKED_URL`.

## What a plugin can call

```sh
herdr-tuios workspace|tab|pane|agent …     # list, create, focus, split, read, send-text …
herdr-tuios notification show "Title" --body "…" --sound done
herdr-tuios action invoke <action>         # any key-bindable action
herdr-tuios ui prompt "Branch?" --value main     # prints the answer; exit 1 on cancel
herdr-tuios ui confirm "Delete it?" --detail "…" # exit 0 yes, 1 no
herdr-tuios ui pick "Choose" a b c               # prints the choice
herdr-tuios store set key '{"json": true}'      # kept in herdr-core, per plugin
herdr-tuios store get key
herdr-tuios plugin pane open|close <id.pane> · plugin panel toggle <id.panel>
herdr-tuios api call <method> '<json>'           # the socket API directly
```

The socket (`$HERDR_SOCKET_PATH`) takes one JSON request per line,
`{"id":1,"method":"pane.list","params":{}}`, and answers
`{"id":1,"result":…}` — herdr's shape and method names.

Plugin logs: `herdr-tuios plugin log [--plugin id]`.

## Compared with desktop mods

| desktop mod | here |
|---|---|
| block in a layout (`place: right`) | `[[panels]]` with `place` |
| `palette` entries | `[[actions]]` / `[[palette]]` |
| keys.json `mod.command` | `key =` on an action, `[[keys]]` |
| `openOverlay` dialog / popup | `[[panes]]` popup, `ui prompt/confirm/pick` |
| `notify` | `notification show` |
| `shared` / `localStorage` | `store` |
| `exec`, `hc(...)` | any program; `hc` is on PATH |
| live `agents()`, `spaces()` | `agent list`, `workspace list`, event hooks |
| themes/*.json | read directly from `~/.config/herdr-app/themes` |

GPUI elements can't draw in a terminal, so a panel is a terminal program:
anything from a shell loop to a Bubble Tea app.
