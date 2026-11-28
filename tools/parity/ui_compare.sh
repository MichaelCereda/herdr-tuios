#!/bin/sh
# Same keystrokes into herdr-tui and herdr-tuios, fresh state each, same
# terminal size; prints both screens after each step, side by side.
# Runs in an isolated herdr-core session (HC_SESSION=tuiui) and isolated
# config folders. usage: tools/parity/ui_compare.sh <work-folder>
set -e
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
WORK=${1:?work folder}
DEV=$ROOT/.dev
export HC_SESSION=tuiui
PANES=tuiuip$(date +%s) # a fresh core: herdr-core keeps documents across stops
W=${W:-100}; H=${H:-26}
hc server stop >/dev/null 2>&1 || true
[ -d "$DEV/uih" ] && XDG_CONFIG_HOME="$DEV/uih" herdr --session ui server stop >/dev/null 2>&1 || true
rm -rf "$DEV/uih" "$DEV/uit" "$DEV/uis"; mkdir -p "$DEV/uih/herdr" "$DEV/uit" "$DEV/uis"
printf 'onboarding = false\n' > "$DEV/uih/herdr/config.toml"
cp "$DEV/uih/herdr/config.toml" "$DEV/uit/config.toml" # the same (default) config on both sides
printf '[ui.sidebar]\nadd_machine = false\n' >> "$DEV/uit/config.toml" # herdr has no "add machine" at the sidebar's foot
go build -o "$DEV/herdr-tuios" "$ROOT/cmd/herdr-tuios"
hc run --bg --name ha --cwd "$WORK" env XDG_CONFIG_HOME="$DEV/uih" XDG_STATE_HOME="$DEV/uis" herdr --session ui >/dev/null
hc run --bg --name hb --cwd "$WORK" env HC_SESSION=$PANES HERDR_TUIOS_HOME="$DEV/uit" "$DEV/herdr-tuios" >/dev/null
shot() { t=$1; shift; if [ "$1" = -ansi ]; then shift; go run "$ROOT/tools/hcshot" -ansi -w $W -h $H -wait 600ms "$t" "$@"; else go run "$ROOT/tools/hcshot" -w $W -h $H -wait 1200ms "$t" "$@"; fi; }
OUT=$DEV/ui; rm -rf "$OUT"; mkdir -p "$OUT"; N=0
step() {
  name=$1; shift
  N=$((N+1)); f=$(printf '%02d' $N)
  echo "$name" > "$OUT/$f-name.txt"
  if [ -n "$STYLED" ]; then
    # One attach per side: the styled screen is the one the keys produced.
    for t in ha:herdr hb:tuios; do
      go run "$ROOT/tools/hcshot" -ansi -w $W -h $H -wait 1200ms "${t%%:*}" "$@" > "$OUT/$f-${t#*:}.ansi"
      python3 -I -c 'import re,sys; sys.stdout.write(re.sub(r"\x1b\[[0-9;:?]*[A-Za-z]", "", open(sys.argv[1], encoding="utf-8").read()))' "$OUT/$f-${t#*:}.ansi" > "$OUT/$f-${t#*:}.txt"
    done
  else
    shot ha "$@" > "$OUT/$f-herdr.txt"; shot hb "$@" > "$OUT/$f-tuios.txt"
  fi
  echo "captured $f $name"
}
step "start"
step "styled glyphs" "printf '\\033[2J\\033[H\\033[38;2;10;20;30;48;2;200;100;50mA\\356\\202\\260B\\033[0m\\033[38;2;254;231;97m\\356\\202\\260\\033[0m end\\n'" '<enter>' '<sleep500ms>'
step "clear again" 'clear' '<enter>' '<sleep500ms>'
step "split right (ctrl+b v)" '<c-b>' v
step "new tab named work (ctrl+b c)" '<c-b>' c '<sleep300ms>' work '<enter>'
step "split down (ctrl+b -)" '<c-b>' -
step "help (ctrl+b ?)" '<c-b>' '?'
step "go to (ctrl+b g)" '<esc>' '<sleep400ms>' '<c-b>' g
step "settings (ctrl+b s)" '<esc>' '<sleep400ms>' '<c-b>' s
step "zoom (ctrl+b z)" '<esc>' '<sleep400ms>' '<c-b>' z
step "collapse sidebar (ctrl+b b)" '<c-b>' z '<c-b>' b
step "expand sidebar again" '<c-b>' b
step "rename tab (ctrl+b T)" '<c-b>' T
step "type a tab name" 'renamed'
step "confirm rename" '<enter>'
step "navigate mode (ctrl+b w)" '<c-b>' w
step "leave navigate mode" '<esc>'
step "resize mode (ctrl+b r)" '<c-b>' r
step "resize right" l l l
step "leave resize mode" '<esc>'
step "copy mode (ctrl+b [)" '<sleep300ms>' '<c-b>' '['
step "leave copy mode" q
step "close pane (ctrl+b x)" '<sleep300ms>' '<c-b>' x
step "close tab asks (ctrl+b X)" '<c-b>' X
step "cancel close" n
step "new workspace (ctrl+b N)" '<sleep300ms>' '<c-b>' N
step "previous tab (ctrl+b p)" '<c-b>' p
step "next tab (ctrl+b n)" '<c-b>' n
step "switch tab 1 (ctrl+b 1)" '<c-b>' 1
step "help search (ctrl+b ? /zoom)" '<sleep300ms>' '<c-b>' '?' '<sleep300ms>' / zoom
step "close help" '<esc>' '<sleep300ms>' '<esc>'
step "go to, working filter (w)" '<sleep300ms>' '<c-b>' g '<sleep300ms>' w
step "go to, all (a)" a
step "close go to" '<esc>'
step "right-click a pane" '<sleep300ms>' "$(printf '\033[<2;60;10M\033[<2;60;10m')"
step "close menu" '<esc>'
step "click menu in sidebar" '<sleep300ms>' "$(printf '\033[<0;22;12M\033[<0;22;12m')"
step "close global menu" '<esc>'
step "right-click a space" '<sleep300ms>' "$(printf '\033[<2;5;3M\033[<2;5;3m')"
step "close space menu" '<esc>'
step "click tab 1" '<sleep300ms>' "$(printf '\033[<0;30;1M\033[<0;30;1m')"
step "click tab 2" "$(printf '\033[<0;38;1M\033[<0;38;1m')"
step "close new tab prompt" '<esc>'
step "right-click a tab" '<sleep300ms>' "$(printf '\033[<2;30;1M\033[<2;30;1m')"
step "close tab menu" '<esc>'
step "space menu, new worktree" '<sleep300ms>' "$(printf '\033[<2;5;3M\033[<2;5;3m')" '<sleep300ms>' '<down>' '<sleep200ms>' '<down>' '<sleep200ms>' '<enter>'
step "type a worktree name" 'feat-x'
step "cancel new worktree" '<esc>'
step "space menu, open worktree" '<sleep300ms>' "$(printf '\033[<2;5;3M\033[<2;5;3m')" '<sleep300ms>' '<down>' '<sleep200ms>' '<down>' '<sleep200ms>' '<down>' '<sleep200ms>' '<enter>'
step "cancel open worktree" '<esc>'
step "pane menu, rename pane" '<sleep300ms>' "$(printf '\033[<2;60;10M\033[<2;60;10m')" '<sleep300ms>' '<enter>'
step "cancel rename pane" '<esc>'
step "copy mode search" '<sleep300ms>' '<c-b>' '[' '<sleep300ms>' / repo
step "run copy search" '<enter>'
step "leave copy search" '<esc>' '<sleep300ms>' q
step "two matches on one line" '<sleep300ms>' 'clear; echo xx abcdef abc yy' '<enter>' '<sleep500ms>'
step "copy search finds both" '<c-b>' '[' '<sleep300ms>' / abc '<sleep200ms>' '<enter>'
step "next match (n)" n
step "esc clears the search" '<esc>'
step "q leaves copy mode" q
step "rename this space zz" '<sleep300ms>' '<c-b>' W '<sleep300ms>' '<c-u>' zz '<sleep200ms>' '<enter>'
step "drag the first space below the second" '<sleep300ms>' "$(printf '\033[<0;5;3M')" '<sleep150ms>' "$(printf '\033[<32;5;4M')" '<sleep150ms>' "$(printf '\033[<32;5;5M')" '<sleep150ms>' "$(printf '\033[<32;5;6M')" '<sleep150ms>' "$(printf '\033[<0;5;6m')" '<sleep500ms>'
step "a second tab named t2" '<sleep300ms>' '<c-b>' c '<sleep300ms>' t2 '<sleep200ms>' '<enter>' '<sleep500ms>'
step "drag tab 1 onto tab 2" '<sleep300ms>' "$(printf '\033[<0;30;1M')" '<sleep150ms>' "$(printf '\033[<32;34;1M')" '<sleep150ms>' "$(printf '\033[<32;38;1M')" '<sleep150ms>' "$(printf '\033[<0;38;1m')" '<sleep500ms>'
step "drag t2 before tab 1" '<sleep300ms>' "$(printf '\033[<0;40;1M')" '<sleep150ms>' "$(printf '\033[<32;34;1M')" '<sleep150ms>' "$(printf '\033[<32;27;1M')" '<sleep150ms>' "$(printf '\033[<0;27;1m')" '<sleep500ms>'

hc kill ha >/dev/null; hc kill hb >/dev/null
XDG_CONFIG_HOME="$DEV/uih" herdr --session ui server stop >/dev/null 2>&1 || true
HC_SESSION=$PANES hc server stop >/dev/null 2>&1 || true
