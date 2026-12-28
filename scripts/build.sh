#!/usr/bin/env bash
# Builds pixelsound for the browser.
# Usage: scripts/build.sh [output-dir]   (default: dist)
# Writes pixelsound.wasm, the matching wasm_exec.js, and VERSION.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
out="$(mkdir -p "${1:-$root/dist}" && cd "${1:-$root/dist}" && pwd)"
cd "$root"

if ! command -v go >/dev/null 2>&1; then
  echo "pixelsound: go is not on PATH; install Go from https://go.dev/dl/" >&2
  exit 1
fi

version="$(git describe --always --dirty 2>/dev/null || echo unknown)"

GOOS=js GOARCH=wasm go build -trimpath \
  -ldflags="-s -w -X main.version=$version" \
  -o "$out/pixelsound.wasm" ./wasm

# wasm_exec.js must come from the same Go toolchain that built the binary.
# go.mod's toolchain line selects that toolchain, so ask it for GOROOT.
goroot="$(go env GOROOT)"
for f in "$goroot/lib/wasm/wasm_exec.js" "$goroot/misc/wasm/wasm_exec.js"; do
  if [[ -f "$f" ]]; then cp "$f" "$out/wasm_exec.js"; break; fi
done
[[ -f "$out/wasm_exec.js" ]] || { echo "pixelsound: wasm_exec.js not found in $goroot" >&2; exit 1; }

echo "$version" > "$out/VERSION"
echo "pixelsound $version -> $out ($(du -h "$out/pixelsound.wasm" | cut -f1))"
