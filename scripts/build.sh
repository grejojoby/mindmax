#!/bin/sh
set -eu

task_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$task_root"
go_binary=${GO_BINARY:-/Users/grejo.j/.gvm/gos/go1.25.5/bin/go}
if [ ! -x "$go_binary" ]; then
    printf '%s\n' 'Set GO_BINARY to the absolute path of a Go 1.25.5 or compatible toolchain.' >&2
    exit 1
fi
npm --prefix web ci --ignore-scripts
npm --prefix web run build
GO_BINARY="$go_binary" sh scripts/build-markdown-codec.sh
mkdir -p dist
"$go_binary" build -trimpath -o dist/mindmax ./cmd/mindmax
printf '%s\n' 'Built dist/mindmax with embedded web assets.'
