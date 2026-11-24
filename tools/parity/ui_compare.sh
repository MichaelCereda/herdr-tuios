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
go build -o "$DEV/herdr-tuios" "$ROOT/cmd/herdr-tuios"
hc run --bg --name ha --cwd "$WORK" env XDG_CONFIG_HOME="$DEV/uih" XDG_STATE_HOME="$DEV/uis" herdr --session ui >/dev/null
hc run --bg --name hb --cwd "$WORK" env HC_SESSION=$PANES HERDR_TUIOS_HOME="$DEV/uit" "$DEV/herdr-tuios" >/dev/null
shot() { t=$1; shift; if [ "$1" = -ansi ]; then shift; go run "$ROOT/tools/hcshot" -ansi -w $W -h $H -wait 600ms "$t" "$@"; else go run "$ROOT/tools/hcshot" -w $W -h $H -wait 1200ms "$t" "$@"; fi; }
OUT=$DEV/ui; rm -rf "$OUT"; mkdir -p "$OUT"; N=0
step() {
  name=$1; shift
  N=$((N+1)); f=$(printf '%02d' $N)
  echo "$name" > "$OUT/$f-name.txt"
  shot ha "$@" > "$OUT/$f-herdr.txt"; shot hb "$@" > "$OUT/$f-tuios.txt"
  if [ -n "$STYLED" ]; then shot ha -ansi > "$OUT/$f-herdr.ansi"; shot hb -ansi > "$OUT/$f-tuios.ansi"; fi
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

hc kill ha >/dev/null; hc kill hb >/dev/null
XDG_CONFIG_HOME="$DEV/uih" herdr --session ui server stop >/dev/null 2>&1 || true
HC_SESSION=$PANES hc server stop >/dev/null 2>&1 || true
