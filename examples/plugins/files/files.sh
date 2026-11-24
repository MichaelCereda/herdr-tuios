#!/bin/sh
# A live listing of the focused pane's folder.
while :; do
  dir=$("$HERDR_BIN_PATH" pane current 2>/dev/null | sed -n 's/.*"cwd": "\(.*\)".*/\1/p')
  [ -n "$dir" ] || dir=$PWD
  printf '\033[H\033[2J\033[1m%s\033[0m\n' "$(basename "$dir")"
  ls -1p "$dir" 2>/dev/null | head -n 200
  sleep 2
done
