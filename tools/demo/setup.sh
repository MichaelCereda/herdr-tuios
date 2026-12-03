#!/bin/sh
# Builds a made-up home for the README recording: fake projects, a plain
# prompt, the pretend agent. Nothing from your own home shows up.
# usage: tools/demo/setup.sh <folder>   (then vhs tools/demo/demo.tape)
set -e
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
D=${1:?folder}
rm -rf "$D"; mkdir -p "$D/h/code" "$D/h/bin" "$D/c"
H=$D/h
cp "$ROOT/tools/demo/agent" "$H/bin/claude"
hc=$(command -v hc); mkdir -p "$H/.local/bin" # the second machine looks for herdr-core here
for b in hc herdr-core; do ln -s "$hc" "$H/bin/$b"; ln -s "$hc" "$H/.local/bin/$b"; done
go build -o "$H/bin/herdr-tuios" "$ROOT/cmd/herdr-tuios"

cat > "$H/.zshrc" <<'EOF'
PROMPT='%F{blue}%1~%f %F{magenta}❯%f '
unsetopt PROMPT_SP
EOF
printf 'onboarding = false\n[ui.sound]\nenabled = false\n' > "$D/c/config.toml"

repo() {
	r=$H/code/$1; shift; mkdir -p "$r"; git init -q -b main "$r"
	for f in "$@"; do mkdir -p "$r/$(dirname "$f")"; echo "// $f" > "$r/$f"; done
	git -C "$r" add -A
	GIT_AUTHOR_DATE=2026-11-20T10:00:00 GIT_COMMITTER_DATE=2026-11-20T10:00:00 \
		git -C "$r" -c user.name=demo -c user.email=demo@example.com commit -qm "first version"
}
repo acme-api src/orders/handler.go src/orders/routes.go src/middleware/auth.go go.mod
repo weather-app src/screens/Home.tsx src/api/forecast.ts package.json
repo dotfiles zshrc gitconfig
repo infra ci/nightly.yml ci/release.yml terraform/main.tf
git -C "$H/code/acme-api" worktree add -q -b rate-limit "$H/code/acme-api-rate-limit"
echo "$D"
