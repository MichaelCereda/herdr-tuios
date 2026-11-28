#!/bin/sh
# Install herdr-tuios from its GitHub releases:
#   curl -fsSL https://raw.githubusercontent.com/MichaelCereda/herdr-tuios/main/install.sh | sh
# HERDR_TUIOS_VERSION=0.2.0 picks a version (default: the latest);
# HERDR_TUIOS_BIN is where the binary goes (default: ~/.local/bin/herdr-tuios).
set -eu
REPO=MichaelCereda/herdr-tuios
BIN=${HERDR_TUIOS_BIN:-$HOME/.local/bin/herdr-tuios}
VERSION=${HERDR_TUIOS_VERSION:-latest}

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $os in darwin | linux) ;; *) echo "herdr-tuios: no build for $os" >&2; exit 1 ;; esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) echo "herdr-tuios: no build for $(uname -m)" >&2; exit 1 ;;
esac
if [ "$VERSION" = latest ]; then
	base=https://github.com/$REPO/releases/latest/download
else
	base=https://github.com/$REPO/releases/download/v${VERSION#v}
fi
base=${HERDR_TUIOS_RELEASES:-$base} # a mirror, or a local folder (file://) for testing
asset=herdr-tuios-$os-$arch.tar.gz

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL "$base/$asset" -o "$tmp/$asset"
curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"
(
	cd "$tmp"
	grep "  $asset\$" checksums.txt >want || { echo "herdr-tuios: $asset is not in checksums.txt" >&2; exit 1; }
	if command -v sha256sum >/dev/null 2>&1; then sha256sum -c want; else shasum -a 256 -c want; fi
) >/dev/null || { echo "herdr-tuios: checksum mismatch for $asset" >&2; exit 1; }
tar -xzf "$tmp/$asset" -C "$tmp"
mkdir -p "$(dirname "$BIN")"
mv -f "$tmp/herdr-tuios" "$BIN"
chmod 755 "$BIN"
echo "installed $BIN ($("$BIN" --version 2>/dev/null || echo "$VERSION"))"

if ! command -v hc >/dev/null 2>&1 && [ ! -x "$HOME/.local/bin/hc" ]; then
	echo
	echo "herdr-tuios runs on herdr-core (hc), which isn't installed. Install it with:"
	echo "  curl -fsSL https://releases.herdr.dev/core/install.sh | sh"
fi
case ":$PATH:" in *":$(dirname "$BIN"):"*) ;; *) echo "add $(dirname "$BIN") to your PATH" ;; esac
