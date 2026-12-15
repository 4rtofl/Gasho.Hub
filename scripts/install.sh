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
# The screen is gasho-web's (4rtofl/Gasho.Web), on 7740; gasho-hub listens on 7742. Once gasho-hub is installed, the
# install.sh of gasho-web's latest release is run (GASHO_WEB_RELEASES, https://gasho.4rtofl.org/web by default, as
# gasho-web's own install.sh reads it). When it fails, gasho-hub stays installed and this ends with 1, saying how to
# install gasho-web.
#
# GASHO_HUB_VERSION installs another version than this one: install.sh downloads that release's install.sh
# (<GASHO_HUB_RELEASES>/<version>/install.sh), which has that version's SHA-256s, and runs it in its place. From 1.0.x or
# the TypeScript gasho-hub, 1.1.0 comes first, as it is the version that gets gasho-web ready (docs/install.md):
#
#   curl -fsSL https://gasho.4rtofl.org/hub/install.sh | GASHO_HUB_VERSION=1.1.0 sh
#
# GASHO_HUB_CHANNEL=stable (https://gasho.4rtofl.org/hub/stable/install.sh puts it in after the first line) starts the
# Gasho server on the Stable channel (`gasho-hub install` keeps it; Gasho.Epic#261), and installs gasho-web's Stable
# release (<GASHO_WEB_RELEASES>/stable/install.sh). Until gasho-web's Worker answers that (Gasho.Web#130), it is 404,
# and gasho-web's latest (Beta) release is installed in its place, said as such. Unset, or beta: the Beta channel, as
# before (an installed Gasho server keeps the channel it has).
#
# Beside what POSIX sh has, it uses curl, tar, uname, mktemp and sha256sum (shasum -a 256 on macOS) only.
set -eu

VERSION="@VERSION@"
SHA256_DARWIN_ARM64="@SHA256_DARWIN_ARM64@"
SHA256_LINUX_X64="@SHA256_LINUX_X64@"
RELEASES="${GASHO_HUB_RELEASES:-https://gasho.4rtofl.org/hub}"
WEB_RELEASES="${GASHO_WEB_RELEASES:-https://gasho.4rtofl.org/web}"
WANTED="${GASHO_HUB_VERSION:-}"
CHANNEL="${GASHO_HUB_CHANNEL:-}"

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

# Installs gasho-web, the screen, with its own install.sh (into $tmp), once gasho-hub is installed: its Stable release on
# the Stable channel, while there is one.
install_web() {
  web_url="${WEB_RELEASES%/}/install.sh"
  if [ "$CHANNEL" = stable ]; then
    stable_url="${WEB_RELEASES%/}/stable/install.sh"
    if curl -fsSL -o "$tmp/web-install.sh" "$stable_url"; then
      web_url=$stable_url
    else
      # Until gasho-web's Worker serves /web/stable/ (Gasho.Web#130).
      say "gasho-web has no Stable release at $stable_url yet: installing its latest (Beta) release in its place"
      rm -f "$tmp/web-install.sh"
    fi
  fi
  web_command="curl -fsSL $web_url | sh"
  say "installing gasho-web (the screen) with $web_url"
  if { [ -f "$tmp/web-install.sh" ] || curl -fsSL -o "$tmp/web-install.sh" "$web_url"; } && GASHO_WEB_RELEASES="$WEB_RELEASES" sh "$tmp/web-install.sh" </dev/null; then
    say "gasho-web serves the screen; gasho-hub listens on 7742 (docs/install.md)"
    return 0
  fi
  printf 'gasho-hub install.sh: gasho-hub %s は入りましたが、画面はまだ入っていません。%s で入れてください。\n' "$VERSION" "$web_command" >&2
  exit 1
}

main() {
  case "$CHANNEL" in
    "" | beta | stable) ;;
    *) fail "GASHO_HUB_CHANNEL is neither beta nor stable: $CHANNEL" ;;
  esac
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
  GASHO_HUB_CHANNEL="$CHANNEL" "$tmp/release/gasho-hub" install "$@" </dev/null || code=$?
  # gasho-hub not installed (or gone back to the version before, which serves the screen itself): gasho-web is not.
  [ "$code" = 0 ] || exit "$code"
  install_web
  exit 0
}

# All of it is read before any of it runs: a download cut short runs nothing.
main "$@"
