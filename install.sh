#!/bin/sh
set -eu

REPO="NCG77/relic"
INSTALL_DIR="${RELIC_INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${RELIC_VERSION:-}"
DOWNLOAD_BASE_URL="${RELIC_DOWNLOAD_BASE_URL:-}"
TMP_DIR=""

cleanup() {
  if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
    rm -rf "$TMP_DIR"
  fi
}

trap cleanup EXIT INT TERM

fail() {
  printf 'error: %s\n' "$1" >&2
  exit 1
}

require_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    fail "required command '$1' was not found in PATH"
  fi
}

detect_os() {
  raw_os="$(uname -s)"
  case "$raw_os" in
    Linux)  printf 'linux' ;;
    Darwin) printf 'darwin' ;;
    *)      fail "unsupported operating system: ${raw_os} (supported: Linux, Darwin)" ;;
  esac
}

detect_arch() {
  raw_arch="$(uname -m)"
  case "$raw_arch" in
    x86_64|amd64)  printf 'amd64' ;;
    arm64|aarch64) printf 'arm64' ;;
    *)             fail "unsupported architecture: ${raw_arch} (supported: amd64, arm64)" ;;
  esac
}

validate_version() {
  ver="$1"
  case "$ver" in
    v*) ;;
    *)  ver="v${ver}" ;;
  esac

  case "$ver" in
    v)
      fail "RELIC_VERSION cannot be empty"
      ;;
    *[!A-Za-z0-9._-]*|*..*)
      fail "invalid RELIC_VERSION '${ver}'"
      ;;
  esac

  printf '%s' "$ver"
}

resolve_latest_version() {
  latest_url=""
  if latest_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest" 2>/dev/null)"; then
    case "$latest_url" in
      */releases/tag/v*)
        tag="${latest_url##*/releases/tag/}"
        tag="${tag%%\?*}"
        tag="${tag%%#*}"
        if [ -n "$tag" ]; then
          printf '%s' "$tag"
          return 0
        fi
        ;;
    esac
  fi

  api_body=""
  if api_body="$(curl -fsSL -H "Accept: application/vnd.github+json" "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null)"; then
    tag="$(printf '%s\n' "$api_body" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
    if [ -n "$tag" ]; then
      printf '%s' "$tag"
      return 0
    fi
  fi

  fail "failed to resolve latest Relic release from GitHub (network error or API rate limit). Set RELIC_VERSION=vX.Y.Z to pin a release tag."
}

compute_sha256() {
  file_path="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file_path" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file_path" | awk '{print tolower($1)}'
  else
    fail "neither sha256sum nor shasum is installed; cannot verify binary checksum"
  fi
}

main() {
  require_cmd curl
  require_cmd awk
  require_cmd mktemp

  os="$(detect_os)"
  arch="$(detect_arch)"

  if [ -n "$VERSION" ]; then
    VERSION="$(validate_version "$VERSION")"
  else
    VERSION="$(validate_version "$(resolve_latest_version)")"
  fi

  asset_name="relic_${VERSION}_${os}_${arch}"
  if [ -n "$DOWNLOAD_BASE_URL" ]; then
    base_url="${DOWNLOAD_BASE_URL%/}"
  else
    base_url="https://github.com/${REPO}/releases/download/${VERSION}"
  fi

  binary_url="${base_url}/${asset_name}"
  checksums_url="${base_url}/checksums.txt"

  TMP_DIR="$(mktemp -d)"
  binary_path="${TMP_DIR}/${asset_name}"
  checksums_path="${TMP_DIR}/checksums.txt"

  printf 'Downloading %s...\n' "$asset_name"
  if ! curl -fsSL "$binary_url" -o "$binary_path"; then
    fail "failed to download ${binary_url}"
  fi

  printf 'Downloading checksums.txt...\n'
  if ! curl -fsSL "$checksums_url" -o "$checksums_path"; then
    fail "failed to download ${checksums_url}"
  fi

  expected_sha="$(awk -v target="$asset_name" '
    {
      f = $2
      sub(/^\*/, "", f)
      sub(/\r$/, "", f)
      if (f == target) {
        print tolower($1)
        exit
      }
    }
  ' "$checksums_path")"

  if [ -z "$expected_sha" ]; then
    fail "no checksum entry found for ${asset_name} in checksums.txt"
  fi

  actual_sha="$(compute_sha256 "$binary_path")"
  if [ "$actual_sha" != "$expected_sha" ]; then
    fail "SHA-256 mismatch for ${asset_name} (expected ${expected_sha}, got ${actual_sha}); aborting installation"
  fi

  printf 'Verified SHA-256 checksum for %s\n' "$asset_name"

  mkdir -p "$INSTALL_DIR"
  staged_path="${INSTALL_DIR}/.relic.tmp.$$"
  cp "$binary_path" "$staged_path"
  chmod 0755 "$staged_path"
  mv -f "$staged_path" "${INSTALL_DIR}/relic"

  printf 'Installed relic %s to %s/relic\n' "$VERSION" "$INSTALL_DIR"

  case ":${PATH:-}:" in
    *":${INSTALL_DIR}:"*)
      ;;
    *)
      printf '\n%s is not currently on your PATH.\n' "$INSTALL_DIR"
      printf 'Add it to your shell profile (e.g. ~/.bashrc or ~/.zshrc):\n'
      printf "  export PATH=\"%s:\$PATH\"\n" "$INSTALL_DIR"
      ;;
  esac
}

main
