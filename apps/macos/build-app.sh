#!/bin/sh
# Builds apps/macos/Mindmax.app (ad-hoc signed, local use only; not notarized).
set -eu
task_root=$(CDPATH= cd -- "$(dirname "$0")/../.." && pwd)
cd "$task_root"
if [ ! -d web/node_modules ]; then npm --prefix web ci --ignore-scripts; fi
npm --prefix web run build
sh scripts/build-markdown-codec.sh
cd apps/macos
swift build -c release
app=Mindmax.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources/MarkdownEditor"
cp "$task_root/web/dist/markdown.html" "$app/Contents/Resources/MarkdownEditor/"
cp -R "$task_root/web/dist/assets" "$app/Contents/Resources/MarkdownEditor/"
cp .build/release/MindmaxMac "$app/Contents/MacOS/MindmaxMac"
cp Support/Info.plist "$app/Contents/Info.plist"
codesign --force --sign - --entitlements Support/Mindmax.entitlements "$app"
echo "Built $(pwd)/$app"
