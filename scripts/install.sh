#!/bin/sh

# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Installs gasho-hub (the Gasho server, 1.x, built with Laravel Go), or switches a machine from the TypeScript
# gasho-hub (npm's 0.x) to it:
#
#   curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh
#
# It downloads the release of this machine (darwin-arm64, linux-x64) into a temporary folder, checks its SHA-256,
# unpacks it, and runs its `gasho-hub install` with the arguments given here, which puts it in
# ~/.local/share/gasho/hub/versions/<version>/ and keeps it running as a service (docs/install.md). The release writes
# its version and the SHA-256 of each tarball below (scripts/pack.ts). GASHO_HUB_RELEASES changes where it downloads
# from (to try a release from elsewhere); the tarball is <GASHO_HUB_RELEASES>/<version>/<file>.
#
# It installs gasho-hub alone, on 7742: the screen is the Gasho Canary app's (docs/install.md). A gasho-web installed
# before (4rtofl/Gasho.Web) is neither installed anew nor touched.
#
# GASHO_HUB_VERSION installs another version than this one: install.sh downloads that release's install.sh
# (<GASHO_HUB_RELEASES>/<version>/install.sh), which has that version's SHA-256s, and runs it in its place:
#
#   curl -fsSL https://gasho.4rtofl.org/hub/install.sh | GASHO_HUB_VERSION=1.128.0 sh
#
# The Gasho server has no release channel any more (4rtofl/Gasho.Hub#333, docs/compatibility.md): GASHO_HUB_CHANNEL
# is not looked at nor passed on.
#
# The temporary folder is in TMPDIR when that is given, else in /tmp. Where programs cannot run in /tmp (some servers
# mount it noexec), it is beside the folder gasho-hub is installed in.
#
# Beside what POSIX sh has, it uses curl, tar, uname, mktemp and sha256sum (shasum -a 256 on macOS) only.
set -eu

VERSION="@VERSION@"
SHA256_DARWIN_ARM64="@SHA256_DARWIN_ARM64@"
SHA256_LINUX_X64="@SHA256_LINUX_X64@"
RELEASES="${GASHO_HUB_RELEASES:-https://gasho.4rtofl.org/hub}"
WANTED="${GASHO_HUB_VERSION:-}"
unset GASHO_HUB_CHANNEL

say() {
  printf '%s\n' "$*"
}

fail() {
  printf 'gasho-hub install.sh: %s\n' "$*" >&2
  exit 1
}

# This machine as a release names it.
platform() {
  os=$(uname -s)
  arch=$(uname -m)
  # A shell under Rosetta on Apple silicon says x86_64.
  if [ "$os" = Darwin ] && [ "$arch" = x86_64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
    arch=arm64
  fi
  case "$os-$arch" in
    Darwin-arm64 | Darwin-aarch64) echo darwin-arm64 ;;
    Linux-x86_64 | Linux-amd64) echo linux-x64 ;;
    *) fail "gasho-hub has no release for this machine ($os $arch); it runs on macOS (Apple silicon) and Linux (x86_64)" ;;
  esac
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  else
    fail "neither sha256sum nor shasum is installed, so the download cannot be checked"
  fi
}

# Whether programs in the folder $1 can run: not where it is mounted noexec.
runs_programs() {
  printf '#!/bin/sh\nexit 0\n' >"$1/probe" && chmod 700 "$1/probe" && "$1/probe" 2>/dev/null
}

# Runs the install.sh of the version GASHO_HUB_VERSION names, with the arguments given here.
other_version() {
  case "$WANTED" in
    *[!0-9.]* | .* | *. | *..*) fail "GASHO_HUB_VERSION is not a version (x.y.z): $WANTED" ;;
  esac
  case "$WANTED" in
    *.*.*.*) fail "GASHO_HUB_VERSION is not a version (x.y.z): $WANTED" ;;
    *.*.*) ;;
    *) fail "GASHO_HUB_VERSION is not a version (x.y.z): $WANTED" ;;
  esac
  for tool in curl mktemp; do
    command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed"
  done
  url="${RELEASES%/}/$WANTED/install.sh"
  tmp=$(mktemp -d "${TMPDIR:-/tmp}/gasho-hub.XXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  say "downloading install.sh of gasho-hub $WANTED from $url"
  curl -fsSL -o "$tmp/install.sh" "$url" || fail "could not download $url: is gasho-hub $WANTED released?"
  code=0
  GASHO_HUB_VERSION="" sh "$tmp/install.sh" "$@" </dev/null || code=$?
  exit "$code"
}

main() {
  if [ -n "$WANTED" ] && [ "$WANTED" != "$VERSION" ]; then
    other_version "$@"
  fi
  case "$VERSION" in
    @*) fail "this is the template of install.sh; a release writes its version into it (scripts/pack.ts)" ;;
  esac
  p=$(platform)
  case "$p" in
    darwin-arm64) want=$SHA256_DARWIN_ARM64 ;;
    linux-x64) want=$SHA256_LINUX_X64 ;;
  esac
  case "$want" in
    "" | @*) fail "gasho-hub $VERSION has no release for $p" ;;
  esac
  for tool in curl tar mktemp; do
    command -v "$tool" >/dev/null 2>&1 || fail "$tool is not installed"
  done

  file="gasho-hub-$p.tar.gz"
  url="${RELEASES%/}/$VERSION/$file"
  tmp=$(mktemp -d "${TMPDIR:-/tmp}/gasho-hub.XXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  if ! runs_programs "$tmp"; then
    if [ -n "${TMPDIR:-}" ]; then
      fail "programs cannot run in $TMPDIR (is it mounted noexec?), so nothing was changed: set TMPDIR to a folder where they can"
    fi
    rm -rf "$tmp"
    # Where GASHO_HUB_HOME is (LayoutOf in go/internal/install): gasho-hub is to run there in any case.
    beside=$(dirname "${GASHO_HUB_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/gasho/hub}")
    mkdir -p "$beside" && tmp=$(mktemp -d "$beside/.gasho-hub.XXXXXX") ||
      fail "programs cannot run in /tmp (is it mounted noexec?), and no folder could be made in $beside"
    runs_programs "$tmp" ||
      fail "programs can run neither in /tmp nor in $beside (are they mounted noexec?), so gasho-hub cannot be installed there"
    say "programs cannot run in /tmp, so the release is unpacked in $beside"
  fi

  say "downloading gasho-hub $VERSION for $p from $url"
  curl -fsSL -o "$tmp/$file" "$url" || fail "could not download $url"
  got=$(sha256 "$tmp/$file")
  if [ "$got" != "$want" ]; then
    fail "$file has SHA-256 $got, not $want: it is not the release of gasho-hub $VERSION, so nothing was changed"
  fi
  say "checked its SHA-256 ($want)"
  mkdir "$tmp/release"
  tar -xzf "$tmp/$file" -C "$tmp/release" || fail "could not unpack $file"
  [ -x "$tmp/release/gasho-hub" ] || fail "$file has no gasho-hub"

  # Not from this script's stdin (curl … | sh reads the script from it).
  code=0
  "$tmp/release/gasho-hub" install "$@" </dev/null || code=$?
  exit "$code"
}

# All of it is read before any of it runs: a download cut short runs nothing.
main "$@"
