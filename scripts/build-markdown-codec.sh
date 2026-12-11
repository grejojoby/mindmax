#!/bin/sh
set -eu
task_root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
cd "$task_root"
go_binary=${GO_BINARY:-/Users/grejo.j/.gvm/gos/go1.25.5/bin/go}
output=${1:-web/dist/assets}
mkdir -p "$output"
GOOS=js GOARCH=wasm "$go_binary" build -trimpath -ldflags="-s -w" -o "$output/markdown-codec.wasm" ./cmd/markdown-codec
go_root=$("$go_binary" env GOROOT)
cp "$go_root/lib/wasm/wasm_exec.js" "$output/markdown-wasm.js"
cp "$go_root/LICENSE" "$output/markdown-wasm-LICENSE.txt"
