#!/usr/bin/env sh
set -eu

REPO="lanlan-wzz/remora"
INSTALL_DIR="${REMORA_INSTALL_DIR:-$HOME/.local/bin}"

fail() {
  echo "Error: $*" >&2
  exit 1
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || fail "Missing required command: $1"
}

need_cmd curl
need_cmd tar
need_cmd mktemp

case "$(uname -s)" in
  Linux) OS="linux" ;;
  Darwin) OS="darwin" ;;
  *) fail "Unsupported OS: $(uname -s). Use install.ps1 on Windows." ;;
esac

case "$(uname -m)" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) fail "Unsupported architecture: $(uname -m)" ;;
esac

if [ -n "${REMORA_VERSION:-}" ]; then
  case "$REMORA_VERSION" in
    v*) TAG="$REMORA_VERSION" ;;
    *) TAG="v$REMORA_VERSION" ;;
  esac
else
  LATEST_URL="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")"
  TAG="${LATEST_URL##*/}"
  TAG="${TAG%%\?*}"
fi

case "$TAG" in
  v[0-9]*) VERSION="${TAG#v}" ;;
  *) fail "Failed to resolve release tag (got '$TAG')" ;;
esac

ARCHIVE="remora_${VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/$REPO/releases/download/$TAG"

TMPDIR="$(mktemp -d)"
cleanup() {
  rm -rf "$TMPDIR"
}
trap cleanup EXIT INT TERM

echo "Downloading Remora $TAG ($OS/$ARCH)..."
curl -fsSL "$BASE_URL/$ARCHIVE" -o "$TMPDIR/$ARCHIVE"
curl -fsSL "$BASE_URL/checksums.txt" -o "$TMPDIR/checksums.txt"

EXPECTED="$(awk -v file="$ARCHIVE" '$2 == file { print $1; exit }' "$TMPDIR/checksums.txt")"
[ -n "$EXPECTED" ] || fail "Checksum entry not found for $ARCHIVE"

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "$TMPDIR/$ARCHIVE" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "$TMPDIR/$ARCHIVE" | awk '{print $1}')"
else
  fail "Missing sha256sum or shasum for checksum verification"
fi

[ "$EXPECTED" = "$ACTUAL" ] || fail "Checksum mismatch for $ARCHIVE (expected $EXPECTED, got $ACTUAL)"

tar -xzf "$TMPDIR/$ARCHIVE" -C "$TMPDIR" remora
[ -f "$TMPDIR/remora" ] || fail "Extracted archive missing remora binary"

mkdir -p "$INSTALL_DIR"
DEST="$INSTALL_DIR/remora"
STAGE="$(mktemp "$INSTALL_DIR/.remora.XXXXXX")"
cp "$TMPDIR/remora" "$STAGE"
chmod 755 "$STAGE"
mv -f "$STAGE" "$DEST"

echo "Installed $("$DEST" --version) to $DEST"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "Add $INSTALL_DIR to your PATH if it is not already there." ;;
esac
echo "Next steps:"
echo "  First time: remora setup"
echo "  Upgrade:    remora setup --reload"
