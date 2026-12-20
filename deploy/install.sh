#!/usr/bin/env sh
# ZeroBlocks installer for Linux and macOS (amd64 / arm64) with SHA-256 verification.
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/ahmadmirzamasood/zeroblocks/main/deploy/install.sh | sh
#   ZEROBLOCKS_VERSION=v1.0.0 ZEROBLOCKS_INSTALL_DIR=$HOME/.local/bin sh install.sh

set -eu

REPO="ahmadmirzamasood/zeroblocks"
INSTALL_DIR="${ZEROBLOCKS_INSTALL_DIR:-/usr/local/bin}"
VERSION="${ZEROBLOCKS_VERSION:-}"

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "error: required command '$1' not found" >&2
    exit 1
  fi
}

need_cmd curl
need_cmd tar

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  linux|darwin) ;;
  *)
    echo "error: unsupported operating system '$OS' (expected linux or darwin)" >&2
    exit 1
    ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *)
    echo "error: unsupported architecture '$ARCH' (expected amd64 or arm64)" >&2
    exit 1
    ;;
esac

if [ -z "$VERSION" ]; then
  echo "Resolving latest ZeroBlocks release..."
  VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
    | head -n 1)"
  if [ -z "$VERSION" ]; then
    echo "error: failed to resolve latest release tag from GitHub" >&2
    exit 1
  fi
fi

VERSION_NO_V="${VERSION#v}"
ARCHIVE="zeroblocks_${VERSION_NO_V}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading ${ARCHIVE} (${VERSION})..."
curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt"

EXPECTED_SHA="$(awk -v file="$ARCHIVE" '$2 == file { print $1 }' "${TMP_DIR}/checksums.txt")"
if [ -z "$EXPECTED_SHA" ]; then
  echo "error: checksum entry for '${ARCHIVE}' not found in checksums.txt" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL_SHA="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL_SHA="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
else
  echo "error: neither sha256sum nor shasum is available to verify checksum" >&2
  exit 1
fi

if [ "$EXPECTED_SHA" != "$ACTUAL_SHA" ]; then
  echo "error: SHA-256 checksum mismatch for ${ARCHIVE}" >&2
  echo "  expected: ${EXPECTED_SHA}" >&2
  echo "  actual:   ${ACTUAL_SHA}" >&2
  exit 1
fi
echo "SHA-256 checksum verified."

tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "${TMP_DIR}"

mkdir -p "$INSTALL_DIR"
if [ -w "$INSTALL_DIR" ]; then
  install -m 0755 "${TMP_DIR}/zeroblocks" "${INSTALL_DIR}/zeroblocks"
else
  need_cmd sudo
  sudo install -m 0755 "${TMP_DIR}/zeroblocks" "${INSTALL_DIR}/zeroblocks"
fi

echo "Installed ZeroBlocks ${VERSION} to ${INSTALL_DIR}/zeroblocks"
"${INSTALL_DIR}/zeroblocks" version || true
