#!/usr/bin/env bash
set -euo pipefail

REPO="thezzisu/msu2driver"
BIN_NAME="msu2driver"
INSTALL_DIR="${MSU2_INSTALL_DIR:-$HOME/.local/bin}"

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
arch="$(uname -m)"
case "$arch" in
  x86_64|amd64) arch="amd64" ;;
  aarch64|arm64) arch="arm64" ;;
  *) echo "Unsupported architecture: $arch" >&2; exit 1 ;;
esac
case "$os" in
  linux|darwin) ;;
  *) echo "Unsupported OS: $os (use install.ps1 on Windows)" >&2; exit 1 ;;
esac

version="${MSU2_VERSION:-}"
if [[ -z "$version" ]]; then
  version="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1)"
fi
if [[ -z "$version" ]]; then
  echo "Failed to determine latest release for ${REPO}" >&2
  exit 1
fi
ver_nov="${version#v}"
asset="${BIN_NAME}_${ver_nov}_${os}_${arch}.tar.gz"
base_url="https://github.com/${REPO}/releases/download/${version}"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading ${asset}..."
curl -fsSL -o "${tmp}/${asset}" "${base_url}/${asset}"
curl -fsSL -o "${tmp}/checksums.txt" "${base_url}/checksums.txt"

want="$(grep " ${asset}\$" "${tmp}/checksums.txt" | awk '{print $1}')"
if [[ -z "$want" ]]; then
  echo "Checksum entry not found for ${asset}" >&2
  exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
  got="$(sha256sum "${tmp}/${asset}" | awk '{print $1}')"
else
  got="$(shasum -a 256 "${tmp}/${asset}" | awk '{print $1}')"
fi
if [[ "$got" != "$want" ]]; then
  echo "Checksum mismatch: got ${got}, want ${want}" >&2
  exit 1
fi

tar -xzf "${tmp}/${asset}" -C "$tmp"
mkdir -p "$INSTALL_DIR"
install -m 0755 "${tmp}/${BIN_NAME}" "${INSTALL_DIR}/${BIN_NAME}"
echo "Installed ${BIN_NAME} ${version} to ${INSTALL_DIR}/${BIN_NAME}"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "Note: add ${INSTALL_DIR} to your PATH" ;;
esac
