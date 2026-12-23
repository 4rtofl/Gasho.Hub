#!/bin/sh

# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Runs the install.sh of a release that pack.ts built (dist/release) as a machine would, from a folder laid out as
# gasho.4rtofl.org/hub/ is (<version>/<tarball>, GASHO_HUB_RELEASES=file://…), with gasho-web's releases laid out as
# gasho.4rtofl.org/web/ is (GASHO_WEB_RELEASES=file://…, from what scripts/gasho-web.ts builds), and checks what it did.
# CI runs it on a runner of each machine (.github/workflows/ci.yml), in the runner's own home:
#
#   - a tarball whose SHA-256 does not match: install.sh stops, and nothing is installed
#   - a database is there already (a Gasho server run by hand); install.sh keeps a copy of it. The port is held by
#     another program, on 0.0.0.0 for IPv4 alone (macOS would let gasho-hub open [::] beside it), and gasho-web has no
#     release yet: install.sh puts the release in place and sets the service up, says the port is in use, does not
#     start it, and ends with 1, saying how to install the screen (gasho-web); once the port is free, the service starts
#   - the release: versions/<version>/ (gasho-hub, and gasho-plugin-host when the release has it), `current`, ~/.local/bin/gasho-hub, the service's file
#     (/bin/sh, which starts current's gasho-hub)
#   - install.sh again: gasho-hub is installed already, and gasho-web is installed (0); gasho-web serves the screen on
#     7740 and says where the Gasho server is (7742), and the Gasho server shows the way to it; the service that runs is
#     not restarted; one stopped and disabled is started; `gasho-hub service install` restarts it
#
#   sh scripts/check-install.sh [dist/release] [dist/web-releases]
#
# On Linux the services are run by a stand-in for systemctl (scripts/fake-systemd/), not the user's systemd; on macOS
# by launchd. The Gasho server listens on 7742 and gasho-web on 7740; with GASHO_HUB_PORT (and GASHO_WEB_PORT), hub.env
# and web.env keep them where they say instead. Run it only where no Gasho server nor gasho-web is installed: a runner,
# or (on Linux) with HOME and XDG_* pointed at a temporary folder and other ports.
set -eu

dist=${1:-dist/release}
web_releases=${2:-dist/web-releases}
here=$(cd "$(dirname "$0")" && pwd)
if [ -n "${GASHO_HUB_PORT:-}" ]; then
  port=$GASHO_HUB_PORT web_port=${GASHO_WEB_PORT:?GASHO_WEB_PORT is needed with GASHO_HUB_PORT}
else
  port=7742 web_port=7740
fi
url=http://127.0.0.1:$port
web_url=http://127.0.0.1:$web_port
config_dir=${XDG_CONFIG_HOME:-$HOME/.config}/gasho
data_dir=${XDG_DATA_HOME:-$HOME/.local/share}/gasho
root=${GASHO_HUB_HOME:-$data_dir/hub}
db=${GASHO_HUB_DB:-$data_dir/hub.db}
bin=$HOME/.local/bin/gasho-hub
case $(uname -s) in
  Darwin)
    service="$HOME/Library/LaunchAgents/local.gasho.hub.plist"
    log="$HOME/Library/Logs/gasho-hub.log"
    web_log="$HOME/Library/Logs/gasho-web.log"
    ;;
  *)
    service="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/gasho-hub.service"
    export FAKE_SYSTEMD_DIR=${FAKE_SYSTEMD_DIR:-$(mktemp -d)}
    PATH="$here/fake-systemd:$PATH"
    log="$FAKE_SYSTEMD_DIR/gasho-hub.log"
    web_log="$FAKE_SYSTEMD_DIR/gasho-web.log"
    ;;
esac

fail() {
  printf '✗ %s\n' "$*" >&2
  [ ! -f "$log" ] || tail -n 60 "$log" >&2
  [ ! -f "$web_log" ] || { echo "--- gasho-web" >&2 && tail -n 30 "$web_log" >&2; }
  exit 1
}

version=$(sed -n 's/^VERSION="\(.*\)"$/\1/p' "$dist/install.sh")
[ -n "$version" ] || fail "$dist/install.sh has no version"
[ ! -e "$root" ] || fail "$root is there already: run this on a machine without gasho-hub"
[ ! -e "$service" ] || fail "$service is there already: run this on a machine without gasho-hub"
[ ! -e "$data_dir/web" ] || fail "$data_dir/web is there already: run this on a machine without gasho-web"
web_version=$(ls "$web_releases" | sort -t . -k1,1n -k2,2n -k3,3n | tail -n 1)
[ -f "$web_releases/$web_version/install.sh" ] || fail "no release of gasho-web in $web_releases"

work=$(mktemp -d)
holder=
# It ends with the status the check ended with: macOS's sh would end a check that failed with the last command's here.
cleanup() {
  code=$?
  [ -z "$holder" ] || kill "$holder" 2>/dev/null || true
  if [ "$(uname -s)" != Darwin ]; then
    systemctl --user stop gasho-hub || true
    systemctl --user stop gasho-web || true
  fi
  rm -rf "$work"
  exit "$code"
}
trap cleanup EXIT
mkdir -p "$work/good/$version" "$work/bad/$version" "$work/web" "$work/no-web"
for f in "$dist"/*.tar.gz; do
  cp "$f" "$work/good/$version/"
  cp "$f" "$work/bad/$version/"
  printf x >>"$work/bad/$version/$(basename "$f")"
done
# gasho-web's latest release, as gasho.4rtofl.org/web/ gives it: install.sh at the top.
cp -R "$web_releases/$web_version" "$work/web/"
cp "$web_releases/$web_version/install.sh" "$work/web/install.sh"
export GASHO_WEB_RELEASES="file://$work/web"

mkdir -p "$config_dir"
printf 'GASHO_HUB_PROBATION_MS=5000\n' >>"$config_dir/hub.env"
if [ -n "${GASHO_HUB_PORT:-}" ]; then
  printf 'GASHO_HUB_PORT=%s\n' "$port" >>"$config_dir/hub.env"
  printf 'GASHO_WEB_PORT=%s\nGASHO_HUB_URL=http://127.0.0.1:%s\n' "$web_port" "$port" >"$config_dir/web.env"
fi

# Until the Gasho server on $1 answers, and says `want` ($2, a version) when given one.
answers() {
  at=$1 want=${2:-}
  i=0
  until curl -fs -o /dev/null "$at/api/health" && { [ -z "$want" ] || [ "$(node "$here/hub-client.ts" server "$at" "$cookie" 2>/dev/null | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')" = "$want" ]; }; do
    i=$((i + 1))
    [ "$i" -lt 60 ] || fail "the Gasho server on $at does not answer${want:+ as $want}"
    sleep 1
  done
}

# How many times the service's gasho-hub took its port, by its log.
starts() {
  grep -c "gasho-hub $version listening on" "$log" || true
}
# Until it did once more than $1 times, and answers.
started_after() {
  i=0
  until [ "$(starts)" -gt "$1" ]; do
    i=$((i + 1))
    [ "$i" -lt 60 ] || fail "the service was not started again"
    sleep 1
  done
  answers "$url"
}

echo "--- a tarball that does not match"
if GASHO_HUB_RELEASES="file://$work/bad" sh <"$dist/install.sh"; then
  fail "install.sh went on with a tarball that does not match"
fi
[ ! -e "$root/versions/$version" ] || fail "install.sh installed $version with a tarball that does not match"
[ ! -e "$bin" ] || fail "install.sh linked ~/.local/bin/gasho-hub with a tarball that does not match"
[ ! -e "$data_dir/web" ] || fail "install.sh installed gasho-web with a tarball that does not match"

cookie=
echo "--- the release, with a database there already, the port held and no gasho-web"
# A Gasho server run before by hand: the release's own gasho-hub makes its database (and registers a browser).
mkdir "$work/unpacked"
case $(uname -s) in
  Darwin) mine=darwin-arm64 ;;
  *) mine=linux-x64 ;;
esac
tar -xzf "$work/good/$version/gasho-hub-$mine.tar.gz" -C "$work/unpacked"
"$work/unpacked/gasho-hub" pair >/dev/null || fail "could not make a database"
[ -f "$db" ] || fail "no database in $db"
# The port held by another program, on 0.0.0.0 for IPv4 alone.
node -e 'const s = require("node:net").createServer(); s.listen(Number(process.argv[1]), "0.0.0.0", () => console.log("held"));' "$port" >"$work/holder.log" 2>&1 &
holder=$!
i=0
until grep -q held "$work/holder.log"; do
  i=$((i + 1))
  [ "$i" -lt 50 ] || fail "could not hold port $port: $(cat "$work/holder.log")"
  sleep 0.1
done
set +e
GASHO_HUB_RELEASES="file://$work/good" GASHO_WEB_RELEASES="file://$work/no-web" sh <"$dist/install.sh" >"$work/held.log" 2>&1
code=$?
set -e
cat "$work/held.log"
[ "$code" -eq 1 ] || fail "install.sh without gasho-web ended with $code, not 1"
grep -q "port $port is in use" "$work/held.log" || fail "install.sh did not say the port is in use"
grep -q "gasho-hub $version は入りましたが、画面はまだ入っていません。curl -fsSL file://$work/no-web/install.sh | sh で入れてください。" "$work/held.log" ||
  fail "install.sh did not say how to install gasho-web"
[ -f "$db.before-$version" ] || fail "the database there before ($db.before-$version) is not kept"
[ "$(readlink "$root/current")" = "versions/$version" ] || fail "current links to $(readlink "$root/current"), not versions/$version"
[ -e "$service" ] || fail "$service was not written"
[ ! -e "$data_dir/web" ] || fail "gasho-web was installed"
kill "$holder"
wait "$holder" 2>/dev/null || true
holder=
case $(uname -s) in
  Darwin) launchctl bootstrap "gui/$(id -u)" "$service" || fail "launchctl bootstrap failed" ;;
  *) systemctl --user start gasho-hub || fail "systemctl --user start gasho-hub failed" ;;
esac
answers "$url"
echo "✓ set up while the port was held, said how to install gasho-web, and started once the port was free"

[ "$(readlink "$root/current")" = "versions/$version" ] || fail "current links to $(readlink "$root/current"), not versions/$version"
[ -x "$root/versions/$version/gasho-hub" ] || fail "versions/$version/gasho-hub is not there"
# gasho-plugin-host beside it, when the release has it (4rtofl/Gasho.Hub#335): the hub parts of plugins run in it.
if tar -tzf "$work/good/$version/gasho-hub-$mine.tar.gz" | grep -qx '\(\./\)\{0,1\}gasho-plugin-host'; then
  [ -x "$root/versions/$version/gasho-plugin-host" ] || fail "versions/$version/gasho-plugin-host is not there"
  echo "✓ gasho-plugin-host is beside gasho-hub in versions/$version"
fi
[ ! -e "$root/versions/$version/web" ] || fail "versions/$version has a screen"
[ ! -e "$root/trial.json" ] || fail "trial.json is left: $version is not confirmed"
[ -z "$(find "$root/versions" -mindepth 1 -maxdepth 1 -name '.*')" ] || fail "a hidden folder is left in versions/"
said=$("$bin" version)
[ "$said" = "$version" ] || fail "~/.local/bin/gasho-hub version says $said, not $version"
grep -q "/bin/sh" "$service" || fail "$service does not run /bin/sh"
grep -q "$root" "$service" || fail "$service does not run $root"
echo "✓ installed gasho-hub $version; $service runs $root/current"

echo "--- install.sh again: gasho-web"
before=$(starts)
GASHO_HUB_RELEASES="file://$work/good" sh <"$dist/install.sh" | tee "$work/again.log" || fail "install.sh again failed"
grep -q "installed already" "$work/again.log" || fail "install.sh again did not say gasho-hub is installed already"
[ "$(starts)" -eq "$before" ] || fail "install.sh again restarted the service that runs"
[ -x "$data_dir/web/current/gasho-web" ] || fail "gasho-web is not installed"
i=0
until curl -fs -o /dev/null "$web_url/web/config.json"; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || fail "gasho-web does not answer on $web_port"
  sleep 1
done
hub=$(curl -fs "$web_url/.well-known/gasho-hub") || fail "gasho-web does not say where the Gasho server is"
echo "$hub" | grep -q ":$port\"" || fail "gasho-web says the Gasho server is $hub, not on $port"
curl -fs "$web_url/" | grep -q "<title>gasho-web</title>" || fail "gasho-web does not serve the screen (scripts/gasho-web.ts puts a stand-in): $(curl -s "$web_url/" | head -c 300)"
echo "✓ gasho-web $web_version serves the screen on $web_port ($hub)"

echo "--- the service"
cookie=$(GASHO_HUB_BIN="$bin" node "$here/hub-client.ts" pair "$url") || fail "could not register a browser"
answers "$url" "$version"
info=$(node "$here/hub-client.ts" server "$url" "$cookie")
echo "$info" | grep -q '"canUpdate":true' || fail "the service's Gasho server cannot be updated: $info"
curl -fs "$url/" | grep -q "<a href=\"http://127.0.0.1:$web_port/\">" || fail "the Gasho server does not show the way to gasho-web: $(curl -s "$url/" | head -c 400)"
[ "$(curl -s -o /dev/null -w '%{http_code}' "$url/build.json")" = 404 ] || fail "the Gasho server serves a file of the screen"
echo "✓ the service runs gasho-hub $version on $port and shows the way to gasho-web"

echo "--- install.sh again, with the service stopped and disabled"
case $(uname -s) in
  Darwin)
    target="gui/$(id -u)/local.gasho.hub"
    # It may end with an error while the service is still ending.
    launchctl bootout "$target" || true
    launchctl disable "$target" || fail "launchctl disable failed"
    i=0
    while launchctl print "$target" >/dev/null 2>&1; do
      i=$((i + 1))
      [ "$i" -lt 100 ] || fail "launchd did not let the service go"
      sleep 0.2
    done
    ;;
  *)
    systemctl --user stop gasho-hub || fail "systemctl --user stop gasho-hub failed"
    systemctl --user disable gasho-hub || fail "systemctl --user disable gasho-hub failed"
    ;;
esac
before=$(starts)
GASHO_HUB_RELEASES="file://$work/good" sh <"$dist/install.sh" | tee "$work/stopped.log" || fail "install.sh with the service stopped failed"
grep -q "gasho-hub $version was installed already, but did not run; started it" "$work/stopped.log" || fail "install.sh did not say it started the service"
started_after "$before"
echo "✓ install.sh again started the service that was stopped"

echo "--- gasho-hub service install, with the service running"
before=$(starts)
"$bin" service install || fail "gasho-hub service install failed"
started_after "$before"
echo "✓ gasho-hub service install restarted the service"
