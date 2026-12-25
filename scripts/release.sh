#!/usr/bin/env bash
# scripts/release.sh — Go release builder for neoask.
#
# Replaces scripts/release.ts. Builds all six cross-platform binaries, copies
# LICENSE + THIRD_PARTY_NOTICES.md into dist/, and verifies every artifact
# exists and is non-empty before printing success. Each binary is also
# published gzip-compressed, which is what the installers download.
#
# Usage:
#   scripts/release.sh [version]
#   scripts/release.sh --dry-run
#
# When `version` is omitted the script reads internal/version/version.go.
# A clean working tree is required unless --dry-run is passed.

set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$repo_root"

dry_run=0
version=""

for arg in "$@"; do
  case "$arg" in
    --dry-run) dry_run=1 ;;
    -*) echo "unknown flag: $arg" >&2; exit 2 ;;
    *)  version="$arg" ;;
  esac
done

if [ -z "$version" ]; then
  version="$(sed -n 's/^var Version = "\(.*\)"$/\1/p' internal/version/version.go)"
fi
if [ -z "$version" ]; then
  echo "release: unable to determine version" >&2
  exit 1
fi

required_artifacts=(
  "neoask-darwin-arm64"
  "neoask-darwin-x64"
  "neoask-linux-x64"
  "neoask-linux-arm64"
  "neoask-linux-x64-musl"
  "neoask-windows-x64.exe"
  "neoask-darwin-arm64.gz"
  "neoask-darwin-x64.gz"
  "neoask-linux-x64.gz"
  "neoask-linux-arm64.gz"
  "neoask-linux-x64-musl.gz"
  "neoask-windows-x64.exe.gz"
  "checksums.txt"
  "LICENSE"
  "THIRD_PARTY_NOTICES.md"
)

if [ "$dry_run" -eq 1 ]; then
  echo "release: would build version $version with artifacts:"
  for a in "${required_artifacts[@]}"; do
    echo "  - dist/$a"
  done
  exit 0
fi

# Refuse to release with a dirty working tree (mirrors release.ts).
if ! git diff --quiet || ! git diff --cached --quiet; then
  echo "release: working tree is dirty; refusing release." >&2
  exit 1
fi

echo "==> make release"
make release

for a in "${required_artifacts[@]}"; do
  target="dist/$a"
  if [ ! -f "$target" ]; then
    echo "release: missing artifact: $target" >&2
    exit 1
  fi
  size=$(wc -c <"$target")
  if [ "$size" -le 0 ]; then
    echo "release: empty artifact: $target" >&2
    exit 1
  fi
done

echo "release $version prepared in dist/"
