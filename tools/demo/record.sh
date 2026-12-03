#!/bin/sh
# Records docs/demo.gif with vhs (brew install vhs) in a made-up home and
# isolated herdr-core sessions. usage: tools/demo/record.sh [work-folder]
set -e
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
D=${1:-$ROOT/.dev/demo}
"$ROOT/tools/demo/setup.sh" "$D" >/dev/null
export HOME=$D/h ZDOTDIR=$D/h SHELL=/bin/zsh PATH=$D/h/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin
export XDG_STATE_HOME=$D/s HERDR_TUIOS_HOME=$D/c HERDR_TUIOS_SOCKET=$D/c/ui.sock HC_SESSION=demo
export DEMO_GO=$D/go DEMO_SHOW=14 DEMO_STAGE=$ROOT/tools/demo/stage.sh
cd "$HOME/code/acme-api"
vhs "$ROOT/tools/demo/demo.tape"
mv demo.gif "$ROOT/docs/demo.gif"
hc machine rm build-box >/dev/null 2>&1 || true
HC_SESSION=demo2 hc server stop >/dev/null 2>&1 || true
hc server stop >/dev/null 2>&1 || true
echo "$ROOT/docs/demo.gif"
