#!/usr/bin/env bash
# Builds the dashboard into bin/glance. Needs Go, on the PATH or in ~/.local/go.
set -euo pipefail
cd "$(dirname "$0")/dashboard"
PATH="$PATH:$HOME/.local/go/bin"
command -v go >/dev/null || { echo "Go is needed to build the dashboard: https://go.dev/dl" >&2; exit 1; }
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ../bin/glance .
echo "Built bin/glance"
