#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT_DIR"

if ! command -v go >/dev/null 2>&1; then
  echo "Go compiler not found in PATH. Please install Go first."
  exit 1
fi

echo "Building Go backend..."
go build -o clash-speedtest .

ELECTRON_DIR="$ROOT_DIR/electron"
if [ ! -x "$ELECTRON_DIR/node_modules/.bin/electron" ]; then
  echo "Electron runtime not found. Please run \"npm install\" in \"$ELECTRON_DIR\"."
  exit 1
fi

exec "$ELECTRON_DIR/node_modules/.bin/electron" "$ELECTRON_DIR"
