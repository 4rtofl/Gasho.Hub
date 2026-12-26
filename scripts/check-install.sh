#!/bin/sh

# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Runs the install.sh of a release that pack.ts built (dist/release) as a machine would, from a folder laid out as
# gasho.4rtofl.org/hub/ is (<version>/<tarball>, GASHO_HUB_RELEASES=file://…), and checks what it did. CI runs it on a
# runner of each machine (.github/workflows/ci.yml, macos.yml), in the runner's own home:
#
#   - a tarball whose SHA-256 does not match: install.sh stops, and nothing is installed
#   - a database is there already (a Gasho server run by hand); install.sh keeps a copy of it. The port is held by
#     another program, on 0.0.0.0 for IPv4 alone (macOS would let gasho-hub open [::] beside it): install.sh puts the
#     release in place and sets the service up, says the port is in use, and does not start it; once the port is free,
#     the service starts
#   - the release: versions/<version>/ (gasho-hub, and gasho-plugin-host when the release has it), `current`,
#     ~/.local/bin/gasho-hub, the service's file (/bin/sh, which starts current's gasho-hub)
#   - gasho-hub alone: no gasho-web is installed, and nothing is asked of where its releases are; gasho-hub answers on
#     gasho-web's port (7740) where the Gasho server is (7742), and shows how to get the app on both
#   - install.sh again: gasho-hub is installed already, and the service that runs is not restarted; one stopped and
#     disabled is started; `gasho-hub service install` restarts it
#
#   sh scripts/check-install.sh [dist/release]
#
# Where it may be run, and on which ports: scripts/check-lib.sh.
set -eu

dist=${1:-dist/release}
here=$(cd "$(dirname "$0")" && pwd)
. "$here/check-lib.sh"

version=$(sed -n 's/^VERSION="\(.*\)"$/\1/p' "$dist/install.sh")
[ -n "$version" ] || fail "$dist/install.sh has no version"

mkdir -p "$work/good/$version" "$work/bad/$version" "$work/bin"
for f in "$dist"/*.tar.gz; do
  cp "$f" "$work/good/$version/"
  cp "$f" "$work/bad/$version/"
  printf x >>"$work/bad/$version/$(basename "$f")"
done
# curl says what it is asked for.
curl=$(command -v curl)
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >>"%s"\nexec "%s" "$@"\n' "$work/curl.log" "$curl" >"$work/bin/curl"
chmod +x "$work/bin/curl"
export GASHO_WEB_RELEASES="file://$work/no-web"
run_install() {
  PATH="$work/bin:$PATH" GASHO_HUB_RELEASES="file://$work/$1" sh <"$dist/install.sh"
}

mkdir -p "$config_dir"
printf 'GASHO_HUB_PROBATION_MS=5000\n' >>"$config_dir/hub.env"
if [ -n "${GASHO_HUB_PORT:-}" ]; then
  printf 'GASHO_HUB_PORT=%s\nGASHO_WEB_PORT=%s\n' "$port" "$web_port" >>"$config_dir/hub.env"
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
if run_install bad; then
  fail "install.sh went on with a tarball that does not match"
fi
[ ! -e "$root/versions/$version" ] || fail "install.sh installed $version with a tarball that does not match"
[ ! -e "$bin" ] || fail "install.sh linked ~/.local/bin/gasho-hub with a tarball that does not match"

cookie=
echo "--- the release, with a database there already, and the port held"
# A Gasho server run before by hand: the release's own gasho-hub makes its database (and registers a browser).
mkdir "$work/unpacked"
tar -xzf "$work/good/$version/gasho-hub-$mine.tar.gz" -C "$work/unpacked"
"$work/unpacked/gasho-hub" pair >/dev/null || fail "could not make a database"
[ -f "$db" ] || fail "no database in $db"
# The port held by another program, on 0.0.0.0 for IPv4 alone.
node -e 'const s = require("node:net").createServer(); s.listen(Number(process.argv[1]), "0.0.0.0", () => console.log("held"));' "$port" >"$work/holder.log" 2>&1 &
holder=$!
pids="$pids $holder"
i=0
until grep -q held "$work/holder.log"; do
  i=$((i + 1))
  [ "$i" -lt 50 ] || fail "could not hold port $port: $(cat "$work/holder.log")"
  sleep 0.1
done
set +e
run_install good >"$work/held.log" 2>&1
code=$?
set -e
cat "$work/held.log"
[ "$code" -eq 0 ] || fail "install.sh with the port held ended with $code"
grep -q "port $port is in use" "$work/held.log" || fail "install.sh did not say the port is in use"
[ -f "$db.before-$version" ] || fail "the database there before ($db.before-$version) is not kept"
[ "$(readlink "$root/current")" = "versions/$version" ] || fail "current links to $(readlink "$root/current"), not versions/$version"
[ -e "$service" ] || fail "$service was not written"
kill "$holder"
wait "$holder" 2>/dev/null || true
case $(uname -s) in
  Darwin) launchctl bootstrap "gui/$(id -u)" "$service" || fail "launchctl bootstrap failed" ;;
  *) systemctl --user start gasho-hub || fail "systemctl --user start gasho-hub failed" ;;
esac
answers "$url"
echo "✓ set up while the port was held, and started once the port was free"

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

echo "--- install.sh again"
before=$(starts)
run_install good >"$work/again.log" 2>&1 || fail "install.sh again failed: $(cat "$work/again.log")"
cat "$work/again.log"
grep -q "installed already" "$work/again.log" || fail "install.sh again did not say gasho-hub is installed already"
[ "$(starts)" -eq "$before" ] || fail "install.sh again restarted the service that runs"

echo "--- gasho-hub alone, on gasho-web's port too"
until_ok 60 "gasho-hub does not answer on $web_port" hub_on_web_port
for f in "$data_dir/web" "$web_service" "$HOME/.local/bin/gasho-web"; do
  [ ! -e "$f" ] || fail "$f is there: gasho-web was installed"
done
grep -q "file://$work/good/$version/gasho-hub-$mine.tar.gz" "$work/curl.log" || fail "curl was not asked for the release: $(cat "$work/curl.log")"
if grep -v "file://$work/\(good\|bad\)/$version/gasho-hub-$mine.tar.gz" "$work/curl.log"; then
  fail "install.sh asked for something else than gasho-hub's release"
fi
echo "✓ gasho-hub $version is installed without gasho-web, and answers on $web_port where the Gasho server is"

echo "--- the service"
cookie=$(GASHO_HUB_BIN="$bin" node "$here/hub-client.ts" pair "$url") || fail "could not register a browser"
answers "$url" "$version"
info=$(node "$here/hub-client.ts" server "$url" "$cookie")
echo "$info" | grep -q '"canUpdate":true' || fail "the service's Gasho server cannot be updated: $info"
curl -fs "$url/" | grep -q "Gasho Canary" || fail "the Gasho server does not show how to get the app: $(curl -s "$url/" | head -c 400)"
[ "$(curl -s -o /dev/null -w '%{http_code}' "$url/build.json")" = 404 ] || fail "the Gasho server serves a file of the screen"
echo "✓ the service runs gasho-hub $version on $port and shows how to get the app"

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
run_install good >"$work/stopped.log" 2>&1 || fail "install.sh with the service stopped failed: $(cat "$work/stopped.log")"
cat "$work/stopped.log"
grep -q "gasho-hub $version was installed already, but did not run; started it" "$work/stopped.log" || fail "install.sh did not say it started the service"
started_after "$before"
echo "✓ install.sh again started the service that was stopped"

echo "--- gasho-hub service install, with the service running"
before=$(starts)
"$bin" service install || fail "gasho-hub service install failed"
started_after "$before"
echo "✓ gasho-hub service install restarted the service"
