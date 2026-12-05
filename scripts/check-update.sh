#!/bin/sh
# Checks the update of gasho-hub as a machine runs it: releases of two versions are served by a local HTTP server as
# gasho.4rtofl.org/hub/ serves them (scripts/serve-releases.ts, with its two redirects), the first is installed with its
# install.sh, and a browser (scripts/hub-client.ts) asks the service's Gasho server to update (hub.update), as the
# screen does. CI runs it in the runner's own home (.github/workflows/ci.yml).
#
#   - to a release whose tarball does not match its manifest.json: the update fails, says so, and nothing changes
#   - to the second, its manifest.json saying it moves to gasho-web (gashoWeb): with hub.env's GASHO_HUB_PORT on
#     gasho-web's port, and then with no gasho-web to be had, the update fails, says why, and nothing changes: the
#     Gasho server stays on its port with its screen, and neither versions/ nor web-release/ keeps anything
#   - to the second: switched, restarted and confirmed after its trial; current, update.json, the copy of the database
#     from before, and the event in the operations log say so
#   - back to the first, told to fail as it starts (GASHO_HUB_FAIL_ON_START): it goes back to the second by itself,
#     the Gasho server says why (rolledBack), and the copy of the database from before it is kept
#   - back to the first: switched to without downloading it
#
#   sh scripts/check-update.sh <releases> <from> <to>
#
# <releases> holds <version>/ with manifest.json, install.sh and the tarballs, as pack.ts builds them in dist/release
# (scripts/next-release.ts builds another version). On Linux the service is run by a stand-in for systemctl
# (scripts/fake-systemd/), on macOS by launchd. Run it only where no Gasho server is installed (see check-install.sh).
set -eu

[ $# -eq 3 ] || {
  echo "usage: sh scripts/check-update.sh <releases> <from> <to>" >&2
  exit 2
}
releases=$1 from=$2 to=$3
here=$(cd "$(dirname "$0")" && pwd)
port=${GASHO_HUB_PORT:-7740}
url=http://127.0.0.1:$port
config_dir=${XDG_CONFIG_HOME:-$HOME/.config}/gasho
root=${GASHO_HUB_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/gasho/hub}
db=${GASHO_HUB_DB:-${XDG_DATA_HOME:-$HOME/.local/share}/gasho/hub.db}
bin=$HOME/.local/bin/gasho-hub
case $(uname -s) in
  Darwin) log="$HOME/Library/Logs/gasho-hub.log" ;;
  *)
    export FAKE_SYSTEMD_DIR=${FAKE_SYSTEMD_DIR:-$(mktemp -d)}
    PATH="$here/fake-systemd:$PATH"
    log="$FAKE_SYSTEMD_DIR/gasho-hub.log"
    ;;
esac
fail() {
  printf '✗ %s\n' "$*" >&2
  [ ! -f "$log" ] || tail -n 80 "$log" >&2
  exit 1
}
[ ! -e "$root" ] || fail "$root is there already: run this on a machine without gasho-hub"

work=$(mktemp -d)
server=
cleanup() {
  [ -z "$server" ] || kill "$server" || true
  if [ "$(uname -s)" != Darwin ]; then systemctl --user stop gasho-hub || true; fi
  rm -rf "$work"
}
trap cleanup EXIT
cp -R "$releases/$from" "$releases/$to" "$work/"
# 1.99.0: the second release, with a SHA-256 that does not match its tarball.
bad=1.99.0
mkdir "$work/$bad"
cp "$releases/$to"/*.tar.gz "$work/$bad/"
sed -e "s/\"version\": \"$to\"/\"version\": \"$bad\"/" -e 's/"sha256": "[0-9a-f]*"/"sha256": "0000000000000000000000000000000000000000000000000000000000000000"/' \
  "$releases/$to/manifest.json" >"$work/$bad/manifest.json"

node "$here/serve-releases.ts" "$work" --latest "$to" >"$work/server.log" 2>&1 &
server=$!
i=0
until base=$(head -n 1 "$work/server.log") && [ -n "$base" ]; do
  i=$((i + 1))
  [ "$i" -lt 50 ] || fail "serve-releases.ts did not start: $(cat "$work/server.log")"
  sleep 0.1
done
echo "releases at $base"

# The service reads hub.env: where the releases are (gasho-web's: none, 404), its port, and a short trial.
mkdir -p "$config_dir"
printf 'GASHO_HUB_RELEASES=%s\nGASHO_WEB_RELEASES=%s/web\nGASHO_HUB_PORT=%s\nGASHO_HUB_PROBATION_MS=5000\n' "$base" "$base" "$port" >>"$config_dir/hub.env"

client() {
  node "$here/hub-client.ts" "$@"
}
info() {
  client server "$url" "$cookie"
}

echo "--- install $from"
GASHO_HUB_RELEASES=$base sh <"$work/$from/install.sh" || fail "install.sh $from failed"
[ "$("$bin" version)" = "$from" ] || fail "gasho-hub version is not $from"
cookie=$(GASHO_HUB_BIN="$bin" client pair "$url") || fail "could not register a browser"
client wait "$url" "$cookie" "$from" 60 >/dev/null || fail "the service does not run $from"

echo "--- a release that does not match"
client update "$url" "$cookie" "$bad" >/dev/null || fail "hub.update $bad was refused"
i=0
until info | grep -q "\"failed\":{[^}]*\"version\":\"$bad\""; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || fail "the update to $bad did not fail: $(info)"
  sleep 1
done
info | grep -q "SHA-256" || fail "the failure does not say the SHA-256 does not match: $(info)"
[ "$(readlink "$root/current")" = "versions/$from" ] || fail "current changed with a release that does not match"
[ ! -e "$root/versions/$bad" ] || fail "versions/$bad is there"
[ -z "$(find "$root/versions" -mindepth 1 -maxdepth 1 -name '.*')" ] || fail "something is left hidden in versions/"

# Waits until the update to $1 fails, and checks that it says $2 and changed nothing.
refused() {
  i=0
  until info | grep -q "\"failed\":{[^}]*\"version\":\"$1\""; do
    i=$((i + 1))
    [ "$i" -lt 60 ] || fail "the update to $1 did not fail: $(info)"
    sleep 1
  done
  info | grep -q "$2" || fail "the failure does not say \"$2\": $(info)"
  [ "$(readlink "$root/current")" = "versions/$from" ] || fail "current changed"
  [ ! -e "$root/versions/$1" ] || fail "versions/$1 is there"
  [ ! -e "$root/web-release" ] || fail "web-release/ is there: $(ls -a "$root/web-release")"
  [ -z "$(find "$root/versions" -mindepth 1 -maxdepth 1 -name '.*')" ] || fail "something is left hidden in versions/"
  client wait "$url" "$cookie" "$from" 10 >/dev/null || fail "$from does not answer any more"
}

echo "--- a release that moves to gasho-web"
cp "$work/$to/manifest.json" "$work/manifest.json"
sed -e 's/"version": /"gashoWeb": true, "version": /' "$work/manifest.json" >"$work/$to/manifest.json"
grep -q '"gashoWeb": true' "$work/$to/manifest.json" || fail "could not mark $to as moving to gasho-web"
# hub.env says the Gasho server's port, which gasho-web takes by default.
client update "$url" "$cookie" "$to" >/dev/null || fail "hub.update $to was refused"
refused "$to" "GASHO_HUB_PORT=$port があるので、画面を gasho-web に分ける更新をやめました"
# gasho-web on another port, told where the Gasho server is: the move may go on, but there is no gasho-web to be had.
printf 'GASHO_WEB_PORT=%s\nGASHO_HUB_URL=http://127.0.0.1:%s\n' "$((port + 10))" "$port" >"$config_dir/web.env"
client update "$url" "$cookie" "$to" >/dev/null || fail "hub.update $to was refused"
refused "$to" "画面を受け持つ gasho-web を用意できなかったので、更新をやめました（Gasho サーバーは $from のまま、画面もこれまでどおり動いています）：gasho-web のリリースがまだありません"
mv "$work/manifest.json" "$work/$to/manifest.json"
rm "$config_dir/web.env"
echo "✓ an update that moves to gasho-web changed nothing when it could not"

echo "--- update to $to"
client update "$url" "$cookie" "$to" || fail "hub.update $to was refused"
client wait "$url" "$cookie" "$to" 120 >/dev/null || fail "the service did not become $to"
[ "$(readlink "$root/current")" = "versions/$to" ] || fail "current links to $(readlink "$root/current"), not versions/$to"
i=0
until [ ! -e "$root/trial.json" ]; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || fail "$to is not confirmed: $(cat "$root/trial.json")"
  sleep 1
done
grep -q "\"to\": \"$to\"" "$root/update.json" || fail "update.json does not say $to: $(cat "$root/update.json")"
[ -f "$db.before-$to" ] || fail "the database from before ($db.before-$to) is not kept"
[ "$("$bin" version)" = "$to" ] || fail "~/.local/bin/gasho-hub version is not $to"
grep -q "GET /assets/$to/" "$work/server.log" || fail "the tarball of $to was not downloaded through the redirects"
events=$(client events "$url" "$cookie")
echo "$events" | grep -q "Gasho:hub.update" || fail "the operations log has no Gasho:hub.update: $events"
echo "✓ updated to $to: $(cat "$root/update.json")"

echo "--- back to $from, told to fail as it starts"
printf 'GASHO_HUB_FAIL_ON_START=%s\n' "$from" >>"$config_dir/hub.env"
client update "$url" "$cookie" "$from" || fail "hub.update $from was refused"
i=0
until [ -e "$root/rollback.json" ]; do
  i=$((i + 1))
  [ "$i" -lt 120 ] || fail "$from did not go back to $to"
  sleep 1
done
client wait "$url" "$cookie" "$to" 60 >/dev/null || fail "the service did not go back to $to"
[ "$(readlink "$root/current")" = "versions/$to" ] || fail "current links to $(readlink "$root/current"), not versions/$to"
info | grep -q "\"rolledBack\":{[^}]*GASHO_HUB_FAIL_ON_START" || fail "the server does not say it went back, and why: $(info)"
# The copy from before the version that failed (it may have migrated hub.db) outlives the start of the one it went
# back to.
[ -f "$db.before-$from" ] || fail "$db.before-$from is gone after going back to $to"
echo "✓ $from went back to $to: $(cat "$root/rollback.json")"
sed -i.bak '/GASHO_HUB_FAIL_ON_START/d' "$config_dir/hub.env"

echo "--- back to $from"
asked=$(grep -c "GET /assets/" "$work/server.log")
client update "$url" "$cookie" "$from" || fail "hub.update $from was refused"
client wait "$url" "$cookie" "$from" 120 >/dev/null || fail "the service did not become $from"
[ "$(readlink "$root/current")" = "versions/$from" ] || fail "current links to $(readlink "$root/current"), not versions/$from"
[ "$(grep -c "GET /assets/" "$work/server.log")" -eq "$asked" ] || fail "$from was downloaded again"
echo "✓ gasho-hub $from updated itself to $to, went back from a version that failed, and back to $from"
