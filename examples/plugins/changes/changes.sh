#!/bin/sh
# Redraws the focused pane's git status every 2 s. Asks herdr-tuios which
# pane is focused, so it follows you between spaces.
while :; do
  dir=$("$HERDR_BIN_PATH" pane current 2>/dev/null | sed -n 's/.*"cwd": *"\([^"]*\)".*/\1/p')
  [ -n "$dir" ] || dir=$PWD
  out=$(cd "$dir" 2>/dev/null && {
    printf '\033[1m%s\033[0m  %s\n\n' "$(basename "$(git rev-parse --show-toplevel 2>/dev/null || echo "$dir")")" "$(git branch --show-current 2>/dev/null)"
    git -c color.status=always status --short 2>/dev/null || echo "not a git repository"
    printf '\n'
    git -c color.ui=always diff --stat HEAD 2>/dev/null | tail -n 25
  })
  printf '\033[H\033[2J%s' "$out"
  sleep 2
done
