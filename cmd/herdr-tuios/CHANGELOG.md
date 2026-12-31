## 0.2.4 (2026-12-31)

- Security fix. Everyone on 0.2.0 to 0.2.3 should update.
- Pictures sent without a number show, and a picture is no longer drawn
  twice. Pictures in files and in parts are read within limits.

## 0.2.3 (2026-12-29)

- Pictures that programs print (kitty graphics) show again, in terminals
  that can draw them. A PNG no longer needs its size in the command.

## 0.2.2 (2026-11-28)

- Spaces nobody named are called after where their first terminal is now
  (its repo, else its folder, ~ at home), as herdr and the desktop app do;
  new spaces are no longer saved with their folder's name, and renaming to
  "" goes back to the automatic name.
- With other machines added, the sidebar groups spaces under a header per
  machine: fold / unfold, + for a new space there, connected or why not,
  and connect for one that needs a login or was rebuilt.
- "+ add machine" at the foot of the sidebar.
- API replies carry a new space's worktree details right away.

## 0.2.1 (2026-11-28)

- Add a machine is also in the New… menu; the README has a section on
  working with other machines.

## 0.2.0 (2026-11-28)

- The desktop app's features: pinned agents, mark unread, sub-agents under
  their parent with peek / keep as tab / park, settled tabs, select all,
  ctrl+click on a terminal address, the New menu (start an installed
  agent), space.new / tab.new with a program and its first message.
- Layouts: herdr, terminals, focus and your own
  (~/.config/herdr-tuios/layouts/*.toml), with the desktop's layout.*
  commands.
- Machines: add one from the hosts in ~/.ssh/config or by typing it; hosts
  that ask for a password or a host key get a terminal to answer in; a
  space on a remote machine starts in its home.
- Drag to reorder spaces and tabs, as herdr does.
- herdr's first-run welcome; update herdr-core; check for updates, update
  and restart, what's new, feedback drafts; window and font size commands
  for terminals that take them.
- Plugins can be written in JavaScript (examples/plugins/agents-js).
- The mouse works in every dialog, as in herdr: settings tabs and choices,
  buttons, go to, keybinds, worktree pickers, confirmations; the wheel
  scrolls them; a click outside closes them.
- The sidebar's spaces and agents lists scroll (wheel, ▕ scrollbar) when
  they don't fit, and the focused space is kept in view.
- Install with one line (install.sh, from GitHub releases); a release
  build checks for and installs updates from there.

## 0.1.0 (2026-11-24)

- herdr-tui on herdr-core and tuios: spaces, tabs, splits, the sidebar,
  agents and their states, notifications, copy mode, worktrees, popups,
  several machines, kitty graphics.
- herdr's socket API and CLI: herdr's own CLI, plugins and integrations
  drive herdr-tuios.
- Plugins: herdr's manifest, plus panels, palette entries, keys, dialogs
  and a store kept in herdr-core.
- The desktop app's shared layout document, done/seen and themes.
