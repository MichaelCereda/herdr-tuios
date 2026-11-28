#!/bin/sh
# Worktree flows side by side: herdr-tui runs the steps first, the worktrees
# it made are removed, then herdr-tuios runs the same steps on the same
# paths (both programs would otherwise create the same checkout).
# Isolated cores and config folders; worktrees go to .dev/wt, never ~/.herdr.
# usage: tools/parity/ui_compare_worktrees.sh   (then ui_diff.py .dev/uiw)
set -e
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DEV=$ROOT/.dev
REPO=$DEV/wtrepo
OUT=$DEV/uiw
W=${W:-96}; H=${H:-24}
export HC_SESSION=tuiwt
go build -o "$DEV/herdr-tuios" "$ROOT/cmd/herdr-tuios"
go build -o "$DEV/hcshot" "$ROOT/tools/hcshot"
rm -rf "$OUT"; mkdir -p "$OUT"

fresh() {
  rm -rf "$REPO" "$DEV/wt" "$DEV/wth" "$DEV/wtt" "$DEV/wts"
  mkdir -p "$REPO" "$DEV/wth/herdr" "$DEV/wtt" "$DEV/wts"
  git -C "$REPO" init -q -b main
  echo hi > "$REPO/README.md"
  git -C "$REPO" -c user.email=t@t -c user.name=t add . >/dev/null
  git -C "$REPO" -c user.email=t@t -c user.name=t commit -qm init
  cfg="onboarding = false
[worktrees]
directory = \"$DEV/wt\""
  printf '%s\n' "$cfg" > "$DEV/wth/herdr/config.toml"
  printf '%s\n[ui.sidebar]\nadd_machine = false\n' "$cfg" > "$DEV/wtt/config.toml" # herdr has no "add machine"
}

shot() { "$DEV/hcshot" -ansi -w $W -h $H -wait 1500ms "$@"; }
run_steps() { # $1: terminal name, $2: side
  N=0
  step() {
    name=$1; shift; N=$((N+1)); f=$(printf '%02d' $N)
    echo "$name" > "$OUT/$f-name.txt"
    shot "$T" "$@" > "$OUT/$f-$SIDE.ansi"
    python3 -I -c 'import re,sys; sys.stdout.write(re.sub(r"\x1b\[[0-9;:?]*[A-Za-z]", "", open(sys.argv[1], encoding="utf-8").read()))' "$OUT/$f-$SIDE.ansi" > "$OUT/$f-$SIDE.txt"
  }
  T=$1; SIDE=$2
  step "start"
  step "new worktree feat-x from the space menu" "$(printf '\033[<2;5;3M\033[<2;5;3m')" '<sleep400ms>' '<down>' '<sleep200ms>' '<down>' '<sleep200ms>' '<enter>' '<sleep400ms>' feat-x '<sleep200ms>' '<enter>' '<sleep2500ms>'
  step "second worktree feat-y" "$(printf '\033[<2;5;3M\033[<2;5;3m')" '<sleep400ms>' '<down>' '<sleep200ms>' '<down>' '<sleep200ms>' '<enter>' '<sleep400ms>' feat-y '<sleep200ms>' '<enter>' '<sleep2500ms>'
  step "menu of a worktree child" "$(printf '\033[<2;8;5M\033[<2;8;5m')" '<sleep400ms>'
  step "close the menu" '<esc>'
  step "open worktree dialog" "$(printf '\033[<2;5;3M\033[<2;5;3m')" '<sleep400ms>' '<down>' '<sleep200ms>' '<down>' '<sleep200ms>' '<down>' '<sleep200ms>' '<enter>' '<sleep800ms>'
  step "close it" '<esc>'
  step "click the ▾ marker (herdr: selects the space)" "$(printf '\033[<0;24;3M\033[<0;24;3m')" '<sleep400ms>'
  step "collapse from the space menu" "$(printf '\033[<2;5;3M\033[<2;5;3m')" '<sleep400ms>' '<down>' '<sleep150ms>' '<down>' '<sleep150ms>' '<down>' '<sleep150ms>' '<down>' '<sleep150ms>' '<enter>' '<sleep600ms>'
  step "expand from the space menu" "$(printf '\033[<2;5;3M\033[<2;5;3m')" '<sleep400ms>' '<down>' '<sleep150ms>' '<down>' '<sleep150ms>' '<down>' '<sleep150ms>' '<down>' '<sleep150ms>' '<enter>' '<sleep600ms>'
  step "delete a worktree checkout from its menu" "$(printf '\033[<2;8;6M\033[<2;8;6m')" '<sleep400ms>' '<down>' '<sleep150ms>' '<down>' '<sleep150ms>' '<enter>' '<sleep600ms>'
  step "confirm delete" '<enter>' '<sleep2000ms>'
}

# herdr-tui
fresh
XDG_CONFIG_HOME="$DEV/wth" herdr --session wt server stop >/dev/null 2>&1 || true
hc run --bg --name wa --cwd "$REPO" env XDG_CONFIG_HOME="$DEV/wth" XDG_STATE_HOME="$DEV/wts" herdr --session wt >/dev/null
shot wa >/dev/null
run_steps wa herdr
hc kill wa >/dev/null 2>&1 || true
XDG_CONFIG_HOME="$DEV/wth" herdr --session wt server stop >/dev/null 2>&1 || true
hc server stop >/dev/null 2>&1 || true

# herdr-tuios, same paths, fresh repo and core
fresh
hc run --bg --name wb --cwd "$REPO" env HC_SESSION=tuiwtp$(date +%s) HERDR_TUIOS_HOME="$DEV/wtt" "$DEV/herdr-tuios" >/dev/null
shot wb >/dev/null
run_steps wb tuios
hc kill wb >/dev/null 2>&1 || true
hc server stop >/dev/null 2>&1 || true
echo "captured $N steps in $OUT"
