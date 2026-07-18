#!/usr/bin/env bash
# Smoke test for the Go neoask binary. Mirrors what scripts/smoke.ts did for
# the TypeScript builds: every command must exit 0 (except the safety block
# check, which deliberately exits 1).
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

# These commands must exit 0.
run "$BIN" --help >/dev/null
run "$BIN" version
run "$BIN" --version
run "$BIN" config path
run "$BIN" config show >/dev/null
run "$BIN" history
run "$BIN" safety status

# Doctor exits 0 when hard checks pass (an offline run with an API key set),
# and 1 when they fail (no API key configured anywhere).
run env OPENROUTER_API_KEY=smoke-test-key "$BIN" doctor --offline >/dev/null
echo "==> $BIN doctor --offline (no API key)"
if env -u OPENROUTER_API_KEY "$BIN" doctor --offline >/dev/null 2>&1; then
  echo "smoke: expected exit 1 for doctor without API key, got 0" >&2
  exit 1
fi

# Safety check on a clearly safe command must exit 0.
run "$BIN" safety check 'ls' >/dev/null

# Safety check on a clearly destructive command must exit 1 (verdict block).
echo "==> $BIN safety check 'rm -rf /'"
if "$BIN" safety check 'rm -rf /' >/dev/null 2>&1; then
  echo "smoke: expected exit 1 for blocked command, got 0" >&2
  exit 1
fi

echo "smoke ok: $BIN"
