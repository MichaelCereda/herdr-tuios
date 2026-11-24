#!/bin/sh
# Pick a file from the focused pane's folder, then open it in a popup editor.
dir=$("$HERDR_BIN_PATH" pane current | sed -n 's/.*"cwd": "\(.*\)".*/\1/p')
[ -n "$dir" ] || exit 0
# shellcheck disable=SC2046
file=$("$HERDR_BIN_PATH" ui pick "Open in $(basename "$dir")" $(cd "$dir" && ls -1p | grep -v /$ | head -n 60)) || exit 0
"$HERDR_BIN_PATH" pane split --cwd "$dir" --command "${EDITOR:-vi} '$file'"
