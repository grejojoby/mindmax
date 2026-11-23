#!/bin/sh
# Builds apps/macos/Mindmax.app (ad-hoc signed, local use only; not notarized).
set -eu
cd "$(dirname "$0")"
swift build -c release
app=Mindmax.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp .build/release/MindmaxMac "$app/Contents/MacOS/MindmaxMac"
cp Support/Info.plist "$app/Contents/Info.plist"
codesign --force --sign - --entitlements Support/Mindmax.entitlements "$app"
echo "Built $(pwd)/$app"
