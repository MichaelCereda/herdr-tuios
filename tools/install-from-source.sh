#!/bin/sh
# Build herdr-tuios from this checkout into ~/.local/bin (or $1), recording
# the checkout so "check for updates" / "update" can pull and rebuild.
set -e
ROOT=$(cd "$(dirname "$0")/.." && pwd)
DEST=${1:-$HOME/.local/bin}
mkdir -p "$DEST"
cd "$ROOT"
go build -ldflags "-X github.com/MichaelCereda/herdr-tuios/internal/ui.SourceDir=$ROOT" -o "$DEST/herdr-tuios" ./cmd/herdr-tuios
echo "installed $DEST/herdr-tuios (source: $ROOT)"
