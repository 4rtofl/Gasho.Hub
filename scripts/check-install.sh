#!/bin/sh
# Runs the install.sh of a release that pack.ts built (dist/release) as a machine would, from a folder laid out as
# gasho.4rtofl.org/hub/ is (<version>/<tarball>, GASHO_HUB_RELEASES=file://…), and checks what it did. CI runs it on a
# runner of each machine (.github/workflows/ci.yml), in the runner's own home:
#
#   - a tarball whose SHA-256 does not match: install.sh stops, and nothing is installed
#   - with --from-ts: the TypeScript gasho-hub (npm's 0.x, built by scripts/ts-hub-package.ts) is installed and runs
#     first, with a browser registered; then
#       - the release, told to fail as it starts (GASHO_HUB_FAIL_ON_START): install.sh ends with 1, the TypeScript one
#         runs again, and rollback.json says why
#       - the release: install.sh ends with 0 once its trial is over; the browser registered under the TypeScript one
#         is still registered (the database carried over), and hub.db.before-<version> is kept
#   - without --from-ts: a database is there already (a Gasho server run by hand); install.sh keeps a copy of it. The
#     port is held by another program, on 0.0.0.0 for IPv4 alone (gasho-web, which serves the screen on 7740; macOS
#     would let gasho-hub open [::] beside it): install.sh puts the release in place and sets the service up, says the
#     port is in use, and does not start it; once the port is free, the service starts
#   - the release: versions/<version>/ (gasho-hub and web/), `current`, ~/.local/bin/gasho-hub, the service's file
#     (/bin/sh, which starts current's gasho-hub); the service's Gasho server says its version, and serves the screen
#   - install.sh again: it is installed already (0)
#   - with --from-ts: back to the TypeScript one, as the screen's 「前の版に戻す」 asks (hub.update): it runs again, its
#     package not downloaded, and the browser registered under it is still registered
#
#   sh scripts/check-install.sh [--from-ts] [dist/release]
#
# On Linux the service is run by a stand-in for systemctl (scripts/fake-systemd/), not the user's systemd; on macOS by
# launchd. GASHO_HUB_PORT (7740 by default) is written into hub.env. Run it only where no Gasho server is installed: a
# runner, or (on Linux) with HOME and XDG_* pointed at a temporary folder and another GASHO_HUB_PORT.
set -eu

from_ts=
if [ "${1:-}" = --from-ts ]; then
  from_ts=1
  shift
fi
dist=${1:-dist/release}
here=$(cd "$(dirname "$0")" && pwd)
port=${GASHO_HUB_PORT:-7740}
url=http://127.0.0.1:$port
config_dir=${XDG_CONFIG_HOME:-$HOME/.config}/gasho
root=${GASHO_HUB_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/gasho/hub}
db=${GASHO_HUB_DB:-${XDG_DATA_HOME:-$HOME/.local/share}/gasho/hub.db}
bin=$HOME/.local/bin/gasho-hub
case $(uname -s) in
  Darwin)
    service="$HOME/Library/LaunchAgents/local.gasho.hub.plist"
    log="$HOME/Library/Logs/gasho-hub.log"
    ;;
  *)
    service="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/gasho-hub.service"
    export FAKE_SYSTEMD_DIR=${FAKE_SYSTEMD_DIR:-$(mktemp -d)}
    PATH="$here/fake-systemd:$PATH"
    log="$FAKE_SYSTEMD_DIR/gasho-hub.log"
    ;;
esac

fail() {
  printf '✗ %s\n' "$*" >&2
  [ ! -f "$log" ] || tail -n 60 "$log" >&2
  exit 1
}

version=$(sed -n 's/^VERSION="\(.*\)"$/\1/p' "$dist/install.sh")
[ -n "$version" ] || fail "$dist/install.sh has no version"
[ ! -e "$root" ] || fail "$root is there already: run this on a machine without gasho-hub"
[ ! -e "$service" ] || fail "$service is there already: run this on a machine without gasho-hub"

work=$(mktemp -d)
holder=
cleanup() {
  [ -z "$holder" ] || kill "$holder" 2>/dev/null || true
  if [ "$(uname -s)" != Darwin ]; then systemctl --user stop gasho-hub || true; fi
  rm -rf "$work"
}
trap cleanup EXIT
mkdir -p "$work/good/$version" "$work/bad/$version"
for f in "$dist"/*.tar.gz; do
  cp "$f" "$work/good/$version/"
  cp "$f" "$work/bad/$version/"
  printf x >>"$work/bad/$version/$(basename "$f")"
done

mkdir -p "$config_dir"
printf 'GASHO_HUB_PORT=%s\nGASHO_HUB_PROBATION_MS=5000\n' "$port" >>"$config_dir/hub.env"

# Until the Gasho server on the port answers, and says `want` (a version) when given one.
answers() {
  want=${1:-}
  i=0
  until curl -fs -o /dev/null "$url/api/health" && { [ -z "$want" ] || [ "$(node "$here/hub-client.ts" server "$url" "$cookie" 2>/dev/null | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')" = "$want" ]; }; do
    i=$((i + 1))
    [ "$i" -lt 60 ] || fail "the Gasho server on $url does not answer${want:+ as $want}"
    sleep 1
  done
}

echo "--- a tarball that does not match"
if GASHO_HUB_RELEASES="file://$work/bad" sh <"$dist/install.sh"; then
  fail "install.sh went on with a tarball that does not match"
fi
[ ! -e "$root/versions/$version" ] || fail "install.sh installed $version with a tarball that does not match"
[ ! -e "$bin" ] || fail "install.sh linked ~/.local/bin/gasho-hub with a tarball that does not match"

cookie=
if [ -n "$from_ts" ]; then
  echo "--- the TypeScript gasho-hub"
  ts=$(node "$here/ts-hub-package.ts") || fail "could not install the TypeScript gasho-hub"
  answers
  cookie=$(GASHO_HUB_BIN="$root/current/node_modules/@4rtofl/gasho-hub/lib/cli.js" node "$here/hub-client.ts" pair "$url") ||
    fail "could not register a browser with the TypeScript gasho-hub"
  answers "$ts"
  echo "✓ the TypeScript gasho-hub $ts runs, with a browser registered"

  echo "--- $version, told to fail as it starts: back to $ts"
  printf 'GASHO_HUB_FAIL_ON_START=%s\n' "$version" >>"$config_dir/hub.env"
  set +e
  GASHO_HUB_RELEASES="file://$work/good" sh <"$dist/install.sh"
  code=$?
  set -e
  [ "$code" -eq 1 ] || fail "install.sh of a version that fails ended with $code, not 1"
  [ "$(readlink "$root/current")" = "versions/$ts" ] || fail "current links to $(readlink "$root/current"), not versions/$ts"
  grep -q "GASHO_HUB_FAIL_ON_START" "$root/rollback.json" || fail "rollback.json does not say why: $(cat "$root/rollback.json")"
  [ ! -e "$root/trial.json" ] || fail "trial.json is left"
  answers "$ts"
  echo "✓ $version went back to $ts: $(cat "$root/rollback.json")"
  sed -i.bak '/GASHO_HUB_FAIL_ON_START/d' "$config_dir/hub.env"

  echo "--- from $ts to $version"
  GASHO_HUB_RELEASES="file://$work/good" sh <"$dist/install.sh" || fail "install.sh from $ts failed"
  [ -f "$db.before-$version" ] || fail "the database from before ($db.before-$version) is not kept"
  grep -q "\"from\": \"$ts\"" "$root/update.json" || fail "update.json does not say it came from $ts: $(cat "$root/update.json")"
  [ ! -e "$root/rollback.json" ] || fail "rollback.json is left"
else
  echo "--- the release, with a database there already"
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
  GASHO_HUB_RELEASES="file://$work/good" sh <"$dist/install.sh" | tee "$work/held.log" || fail "install.sh failed with the port held"
  grep -q "port $port is in use" "$work/held.log" || fail "install.sh did not say the port is in use"
  [ -f "$db.before-$version" ] || fail "the database there before ($db.before-$version) is not kept"
  [ "$(readlink "$root/current")" = "versions/$version" ] || fail "current links to $(readlink "$root/current"), not versions/$version"
  [ -e "$service" ] || fail "$service was not written"
  kill "$holder"
  wait "$holder" 2>/dev/null || true
  holder=
  case $(uname -s) in
    Darwin) launchctl bootstrap "gui/$(id -u)" "$service" || fail "launchctl bootstrap failed" ;;
    *) systemctl --user start gasho-hub || fail "systemctl --user start gasho-hub failed" ;;
  esac
  answers
  echo "✓ set up while the port was held, and started once it was free"
fi

[ "$(readlink "$root/current")" = "versions/$version" ] || fail "current links to $(readlink "$root/current"), not versions/$version"
for f in gasho-hub web/index.html web/build.json; do
  [ -e "$root/versions/$version/$f" ] || fail "versions/$version/$f is not there"
done
[ ! -e "$root/trial.json" ] || fail "trial.json is left: $version is not confirmed"
[ -z "$(find "$root/versions" -mindepth 1 -maxdepth 1 -name '.*')" ] || fail "a hidden folder is left in versions/"
said=$("$bin" version)
[ "$said" = "$version" ] || fail "~/.local/bin/gasho-hub version says $said, not $version"
grep -q "/bin/sh" "$service" || fail "$service does not run /bin/sh"
grep -q "$root" "$service" || fail "$service does not run $root"
echo "✓ installed gasho-hub $version; $service runs $root/current"

echo "--- the service"
[ -n "$cookie" ] || cookie=$(GASHO_HUB_BIN="$bin" node "$here/hub-client.ts" pair "$url") || fail "could not register a browser"
answers "$version"
info=$(node "$here/hub-client.ts" server "$url" "$cookie")
echo "$info" | grep -q '"canUpdate":true' || fail "the service's Gasho server cannot be updated: $info"
curl -fs "$url/" | grep -qi "<html" || fail "the service's Gasho server does not serve the screen"
build=$(curl -fs "$url/build.json") || fail "the service's Gasho server does not serve build.json"
echo "$build" | grep -q "hub-$version" || fail "the screen's build.json is not hub-$version: $build"
echo "✓ the service runs gasho-hub $version and serves the screen ($build)"

echo "--- install.sh again"
GASHO_HUB_RELEASES="file://$work/good" sh <"$dist/install.sh" | tee "$work/again.log" || fail "install.sh again failed"
grep -q "installed already" "$work/again.log" || fail "install.sh again did not say it is installed already"
answers "$version"
echo "✓ gasho-hub $version${from_ts:+ (from the TypeScript one)}"

if [ -n "$from_ts" ]; then
  echo "--- back to $ts"
  previous=$(node "$here/hub-client.ts" server "$url" "$cookie" | sed -n 's/.*"previous":"\([^"]*\)".*/\1/p')
  [ "$previous" = "$ts" ] || fail "the Gasho server does not offer to go back to $ts (previous: $previous)"
  node "$here/hub-client.ts" update "$url" "$cookie" "$ts" || fail "hub.update $ts was refused"
  node "$here/hub-client.ts" wait "$url" "$cookie" "$ts" 120 >/dev/null || fail "the service did not become $ts"
  [ "$(readlink "$root/current")" = "versions/$ts" ] || fail "current links to $(readlink "$root/current"), not versions/$ts"
  [ -e "$root/versions/$version/gasho-hub" ] || fail "versions/$version is gone after going back to $ts"
  echo "✓ back to the TypeScript gasho-hub $ts, with the browser still registered"
fi
