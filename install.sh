#!/usr/bin/env sh
set -eu

REPO="${NEOASK_REPO:-hwasub/neoask}"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${NEOASK_VERSION:-latest}"

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"

case "$os" in
  darwin) platform="darwin" ;;
  linux) platform="linux" ;;
  *) echo "Unsupported OS: $os" >&2; exit 1 ;;
esac

case "$arch" in
  arm64|aarch64) cpu="arm64" ;;
  x86_64|amd64) cpu="x64" ;;
  *) echo "Unsupported architecture: $arch" >&2; exit 1 ;;
esac

artifact="neoask-$platform-$cpu"
base_url="https://github.com/$REPO/releases"
if [ "$VERSION" = "latest" ]; then
  download_url="$base_url/latest/download"
else
  download_url="$base_url/download/$VERSION"
fi

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT

curl -fsSL "$download_url/checksums.txt" -o "$tmp_dir/checksums.txt"
# Releases before 0.6.1 have no compressed binaries.
if grep -q "  $artifact\.gz\$" "$tmp_dir/checksums.txt" && command -v gzip >/dev/null 2>&1; then
  curl -fsSL "$download_url/$artifact.gz" -o "$tmp_dir/$artifact.gz"
  gzip -d "$tmp_dir/$artifact.gz"
else
  curl -fsSL "$download_url/$artifact" -o "$tmp_dir/$artifact"
fi

expected="$(grep "  $artifact\$" "$tmp_dir/checksums.txt" | awk '{print $1}')"
if [ -z "$expected" ]; then
  echo "Checksum for $artifact not found; refusing install." >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$tmp_dir/$artifact" | awk '{print $1}')"
else
  actual="$(shasum -a 256 "$tmp_dir/$artifact" | awk '{print $1}')"
fi

if [ "$actual" != "$expected" ]; then
  echo "Checksum mismatch for $artifact; refusing install." >&2
  exit 1
fi

mkdir -p "$INSTALL_DIR"
chmod +x "$tmp_dir/$artifact"
mv "$tmp_dir/$artifact" "$INSTALL_DIR/neoask"

echo "Installed neoask to $INSTALL_DIR/neoask"
