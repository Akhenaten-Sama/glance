#!/usr/bin/env bash
# Redraws docs/dashboard.png from the real dashboard running over demo projects.
set -euo pipefail
cd "$(dirname "$0")/../dashboard"
PATH="$PATH:$HOME/.local/go/bin"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
GLANCE_SCREENSHOT="$TMP/screen.txt" go test -count=1 -run '^TestScreenshot$' .
swift ../docs/render.swift "$TMP/screen.txt" ../docs/dashboard.png
echo "Wrote docs/dashboard.png"
