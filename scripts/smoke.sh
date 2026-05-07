#!/usr/bin/env bash
# Lightweight smoke test for the Go neoask binary. Mirrors what the Bun
# scripts/smoke.ts did for the TypeScript builds: every command must exit 0.
set -euo pipefail

if [ "${1-}" = "" ]; then
  echo "usage: $0 <path-to-neoask-binary>" >&2
  exit 1
fi
BIN="$1"

if [ ! -x "$BIN" ]; then
  echo "not executable: $BIN" >&2
  exit 1
fi

# Ensure smoke runs use a sandbox HOME so they cannot touch the developer's
# config / history files.
: "${HOME:=/tmp/neoask-smoke}"
mkdir -p "$HOME"
export HOME

run() {
  echo "==> $*"
  "$@"
}

run "$BIN" --help >/dev/null
run "$BIN" version
run "$BIN" --version
run "$BIN" doctor --offline
run "$BIN" safety status

echo "smoke ok: $BIN"
