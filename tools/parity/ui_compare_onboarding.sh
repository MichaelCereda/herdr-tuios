#!/bin/sh
# herdr's first-run welcome side by side: fresh configs without
# `onboarding`, the welcome, continue (→ settings, integrations), and a
# restart that no longer shows it. usage: tools/parity/ui_compare_onboarding.sh
set -e
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DEV=$ROOT/.dev
OUT=$DEV/uio
W=${W:-96}; H=${H:-24}
export HC_SESSION=tuiob
go build -o "$DEV/herdr-tuios" "$ROOT/cmd/herdr-tuios"
go build -o "$DEV/hcshot" "$ROOT/tools/hcshot"
rm -rf "$OUT" "$DEV/obh" "$DEV/obt" "$DEV/obs"; mkdir -p "$OUT" "$DEV/obh/herdr" "$DEV/obt" "$DEV/obs"
: > "$DEV/obh/herdr/config.toml"; printf '[ui.sidebar]\nadd_machine = false\n' > "$DEV/obt/config.toml" # herdr has no "add machine"
P=tuiobp$(date +%s)
start() {
  hc run --bg --name oa --cwd "$DEV/repo" env XDG_CONFIG_HOME="$DEV/obh" XDG_STATE_HOME="$DEV/obs" herdr --session ob >/dev/null
  hc run --bg --name ob --cwd "$DEV/repo" env HC_SESSION=$P HERDR_TUIOS_HOME="$DEV/obt" "$DEV/herdr-tuios" >/dev/null
  "$DEV/hcshot" -w $W -h $H -wait 2500ms oa >/dev/null; "$DEV/hcshot" -w $W -h $H -wait 2500ms ob >/dev/null
}
stop() {
  hc kill oa >/dev/null 2>&1 || true; hc kill ob >/dev/null 2>&1 || true; sleep 1
  hc rm oa >/dev/null 2>&1 || true; hc rm ob >/dev/null 2>&1 || true
  XDG_CONFIG_HOME="$DEV/obh" herdr --session ob server stop >/dev/null 2>&1 || true
}
N=0
step() {
  name=$1; shift; N=$((N+1)); f=$(printf '%02d' $N); echo "$name" > "$OUT/$f-name.txt"
  for t in oa:herdr ob:tuios; do
    "$DEV/hcshot" -ansi -w $W -h $H -wait 1500ms "${t%%:*}" "$@" > "$OUT/$f-${t#*:}.ansi"
    python3 -I -c 'import re,sys; sys.stdout.write(re.sub(r"\x1b\[[0-9;:?]*[A-Za-z]", "", open(sys.argv[1], encoding="utf-8").read()))' "$OUT/$f-${t#*:}.ansi" > "$OUT/$f-${t#*:}.txt"
  done
}
stop; start
step "first start: the welcome"
step "a key other than enter does nothing" x
step "enter: settings on integrations" '<enter>'
step "close settings" '<esc>'
stop; start
step "restart: no welcome (onboarding = false saved)"
stop; HC_SESSION=$P hc server stop >/dev/null 2>&1 || true; hc server stop >/dev/null 2>&1 || true
echo "herdr config: $(cat "$DEV/obh/herdr/config.toml" | tr '\n' ' ')"
echo "tuios config: $(cat "$DEV/obt/config.toml" | tr '\n' ' ')"
