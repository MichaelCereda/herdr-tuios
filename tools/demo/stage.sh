#!/bin/sh
# Runs beside herdr-tuios while the recording is hidden: adds a second
# machine and opens the spaces and agents shown in the recording.
set -e
api() { # method json-params: one request on herdr-tuios's socket
	python3 -I -c 'import json,socket,sys
s=socket.socket(socket.AF_UNIX); s.connect(sys.argv[1])
s.sendall((json.dumps({"id":1,"method":sys.argv[2],"params":json.loads(sys.argv[3])})+"\n").encode())
b=b""
while not b.endswith(b"\n"): b+=s.recv(65536)
print(b.decode().strip())' "$HERDR_TUIOS_SOCKET" "$1" "$2"
}
pane() { api "$@" | python3 -I -c 'import json,sys; r=json.load(sys.stdin)["result"]; w=r.get("root_pane") or r.get("pane") or {}; print(w.get("pane_id", ""))'; }
run() { api pane.send_text "{\"pane_id\":\"$1\",\"text\":\"$2\"}" >/dev/null; api pane.send_keys "{\"pane_id\":\"$1\",\"keys\":[\"Enter\"]}" >/dev/null; }

start=$(date +%s)
while [ ! -S "$HERDR_TUIOS_SOCKET" ]; do sleep 0.2; done
hc machine add --via "sh -c" --name build-box --session "${HC_SESSION}2" >/dev/null 2>&1 || true

p=$(pane pane.current '{}') # the space herdr-tuios opened, in ~/code/acme-api
run "$p" "claude work"
q=$(pane pane.split "{\"pane_id\":\"$p\",\"direction\":\"down\",\"ratio\":0.62,\"cwd\":\"$HOME/code/acme-api-rate-limit\",\"focus\":false}")
run "$q" "git log --oneline --decorate"
w=$(pane workspace.create "{\"cwd\":\"$HOME/code/weather-app\",\"focus\":false}"); run "$w" "claude ask"
pane workspace.create "{\"cwd\":\"$HOME/code/dotfiles\",\"focus\":false}" >/dev/null
b=$(pane workspace.create "{\"machine\":\"build-box\",\"cwd\":\"$HOME/code/infra\",\"focus\":false}"); run "$b" "claude done"
# The agents start as the recording shows: DEMO_SHOW seconds after this began.
while [ $(($(date +%s) - start)) -lt "${DEMO_SHOW:-0}" ]; do sleep 0.2; done
touch "$DEMO_GO"
