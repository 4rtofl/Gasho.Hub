#!/bin/sh

# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Checks the update of gasho-hub as a machine runs it, from a version that serves the screen itself (1.1.0) to one that
# leaves it to gasho-web (this source, gashoWeb: Gasho.Hub#29): releases of both and gasho-web's are served by a local
# HTTP server as gasho.4rtofl.org/hub/ and /web/ serve them (scripts/serve-releases.ts), the first is installed with its
# install.sh, and a browser (scripts/hub-client.ts) asks the service's Gasho server to update (hub.update), as the
# screen does. CI runs it in the runner's own home (.github/workflows/ci.yml).
#
#   - to a release whose tarball does not match its manifest.json: the update fails, says so, and nothing changes
#   - to the second, with no gasho-web to be had: the update fails, says why, and nothing changes: the Gasho server
#     stays on its port with its screen, and neither versions/ nor web-release/ keeps anything
#   - to the second, with gasho-web telling of another Gasho server (GASHO_HUB_URL in web.env): the second installs
#     and starts gasho-web, finds it wrong on its trial (asked there, it is not this Gasho server), stops it and goes
#     back to the first, which serves the screen on its port again and says why (rolledBack)
#   - to the second, with gasho-web telling of a relay before it on another port (scripts/fake-relay.ts, as Tailscale
#     Serve is: Gasho.Hub#36): switched, restarted on its port (7742) and confirmed after its trial, once gasho-web
#     serves the screen (7740) and tells of a URL that reaches it; web-release/ is gone, the second shows the way to
#     gasho-web
#   - back to the first, told to fail as it starts (GASHO_HUB_FAIL_ON_START): gasho-web is stopped for it; it goes back
#     to the second by itself, which starts gasho-web again, now telling of the Gasho server's own port
#   - back to the first (「前の版に戻す」): gasho-web is stopped, and the first serves the screen on its port, without
#     downloading it
#
#   sh scripts/check-update.sh <releases> <from> <to> <web-releases>
#
# <releases> holds <version>/ with manifest.json, install.sh and the tarballs, as pack.ts builds them in dist/release
# (scripts/next-release.ts builds them: <from> from the commit of 1.1.0 with --from-ref, <to> from this source);
# <web-releases> holds gasho-web's, as scripts/gasho-web.ts builds them. The Gasho server moves from 7740 to 7742 and
# gasho-web takes 7740. With GASHO_HUB_PORT (and GASHO_WEB_PORT), hub.env and web.env keep both where they say instead
# (on a machine where 7740 or 7742 is taken). On Linux the services are run by a stand-in for systemctl
# (scripts/fake-systemd/), on macOS by launchd. Run it only where no Gasho server nor gasho-web is installed (see
# check-install.sh).
set -eu

[ $# -eq 4 ] || {
  echo "usage: sh scripts/check-update.sh <releases> <from> <to> <web-releases>" >&2
  exit 2
}
releases=$1 from=$2 to=$3 web_releases=$4
here=$(cd "$(dirname "$0")" && pwd)
if [ -n "${GASHO_HUB_PORT:-}" ]; then
  from_port=$GASHO_HUB_PORT to_port=$GASHO_HUB_PORT web_port=${GASHO_WEB_PORT:?GASHO_WEB_PORT is needed with GASHO_HUB_PORT}
else
  from_port=7740 to_port=7742 web_port=7740
fi
from_url=http://127.0.0.1:$from_port
to_url=http://127.0.0.1:$to_port
web_url=http://127.0.0.1:$web_port
config_dir=${XDG_CONFIG_HOME:-$HOME/.config}/gasho
data_dir=${XDG_DATA_HOME:-$HOME/.local/share}/gasho
root=${GASHO_HUB_HOME:-$data_dir/hub}
db=${GASHO_HUB_DB:-$data_dir/hub.db}
bin=$HOME/.local/bin/gasho-hub
case $(uname -s) in
  Darwin)
    log="$HOME/Library/Logs/gasho-hub.log"
    web_log="$HOME/Library/Logs/gasho-web.log"
    ;;
  *)
    export FAKE_SYSTEMD_DIR=${FAKE_SYSTEMD_DIR:-$(mktemp -d)}
    PATH="$here/fake-systemd:$PATH"
    log="$FAKE_SYSTEMD_DIR/gasho-hub.log"
    web_log="$FAKE_SYSTEMD_DIR/gasho-web.log"
    ;;
esac
fail() {
  printf '✗ %s\n' "$*" >&2
  [ ! -f "$log" ] || tail -n 80 "$log" >&2
  [ ! -f "$web_log" ] || { echo "--- gasho-web" >&2 && tail -n 30 "$web_log" >&2; }
  exit 1
}
[ ! -e "$root" ] || fail "$root is there already: run this on a machine without gasho-hub"
[ ! -e "$data_dir/web" ] || fail "$data_dir/web is there already: run this on a machine without gasho-web"

work=$(mktemp -d)
server= relay= another=
# It ends with the status the check ended with: macOS's sh would end a check that failed with the last command's here.
cleanup() {
  code=$?
  for p in $server $relay $another; do kill "$p" || true; done
  if [ "$(uname -s)" != Darwin ]; then
    systemctl --user stop gasho-hub || true
    systemctl --user stop gasho-web || true
  fi
  rm -rf "$work"
  exit "$code"
}
trap cleanup EXIT
cp -R "$releases/$from" "$releases/$to" "$work/"
# 1.99.0: the second release, with a SHA-256 that does not match its tarball.
bad=1.99.0
mkdir "$work/$bad"
cp "$releases/$to"/*.tar.gz "$work/$bad/"
sed -e "s/\"version\": \"$to\"/\"version\": \"$bad\"/" -e 's/"sha256": "[0-9a-f]*"/"sha256": "0000000000000000000000000000000000000000000000000000000000000000"/' \
  "$releases/$to/manifest.json" >"$work/$bad/manifest.json"
# gasho-web's releases: none until they are copied in.
mkdir "$work/web"

node "$here/serve-releases.ts" "$work" --latest "$to" --web "$work/web" >"$work/server.log" 2>&1 &
server=$!
i=0
until base=$(head -n 1 "$work/server.log") && [ -n "$base" ]; do
  i=$((i + 1))
  [ "$i" -lt 50 ] || fail "serve-releases.ts did not start: $(cat "$work/server.log")"
  sleep 0.1
done
web_base=${base%/hub}/web
echo "releases at $base, gasho-web's at $web_base"

# Starts scripts/fake-relay.ts with $2 into $work/$1.log; its URL is the first line there.
start_relay() {
  node "$here/fake-relay.ts" "$2" >"$work/$1.log" 2>&1 &
  i=0
  until head -n 1 "$work/$1.log" | grep -q '^http'; do
    i=$((i + 1))
    [ "$i" -lt 50 ] || fail "fake-relay.ts did not start: $(cat "$work/$1.log")"
    sleep 0.1
  done
}
# A relay before the second's port (as Tailscale Serve is), and another Gasho server.
start_relay relay "$to_url"
relay=$!
relay_url=$(head -n 1 "$work/relay.log")
start_relay another --another
another=$!
another_url=$(head -n 1 "$work/another.log")
echo "a relay to $to_url at $relay_url, another Gasho server at $another_url"

# The service reads hub.env: where the releases are, and a short trial (gasho-web's own too).
mkdir -p "$config_dir"
printf 'GASHO_HUB_RELEASES=%s\nGASHO_WEB_RELEASES=%s\nGASHO_HUB_PROBATION_MS=5000\n' "$base" "$web_base" >>"$config_dir/hub.env"
# web.env: gasho-web's port and where it says the Gasho server is ($1: that URL; the Gasho server's own port when not
# given and the ports are pinned, else gasho-web's own default).
web_env() {
  printf 'GASHO_WEB_PROBATION_MS=5000\n' >"$config_dir/web.env"
  [ -z "${GASHO_HUB_PORT:-}" ] || printf 'GASHO_WEB_PORT=%s\n' "$web_port" >>"$config_dir/web.env"
  said=${1:-${GASHO_HUB_PORT:+$to_url}}
  [ -z "$said" ] || printf 'GASHO_HUB_URL=%s\n' "$said" >>"$config_dir/web.env"
}
if [ -n "${GASHO_HUB_PORT:-}" ]; then
  printf 'GASHO_HUB_PORT=%s\n' "$GASHO_HUB_PORT" >>"$config_dir/hub.env"
fi
web_env

client() {
  node "$here/hub-client.ts" "$@"
}
info() {
  client server "$1" "$cookie"
}
# Says whether gasho-web answers on its port.
web_answers() {
  curl -fs -o /dev/null "$web_url/web/config.json"
}
# Checks that the first serves the screen on its port, and gasho-web does not run.
first_serves_the_screen() {
  client wait "$from_url" "$cookie" "$from" 120 >/dev/null || fail "the service did not become $from on $from_port"
  [ "$(readlink "$root/current")" = "versions/$from" ] || fail "current links to $(readlink "$root/current"), not versions/$from"
  curl -fs "$from_url/" | grep -q "<title>Gasho</title>" || fail "$from does not serve its screen on $from_port: $(curl -s "$from_url/" | head -c 300)"
  if [ "$web_port" != "$from_port" ] && web_answers; then fail "gasho-web still runs on $web_port"; fi
  if [ "$(uname -s)" != Darwin ] && systemctl --user is-active gasho-web; then fail "gasho-web's service still runs"; fi
}

echo "--- install $from"
GASHO_HUB_RELEASES=$base sh <"$work/$from/install.sh" || fail "install.sh $from failed"
[ "$("$bin" version)" = "$from" ] || fail "gasho-hub version is not $from"
cookie=$(GASHO_HUB_BIN="$bin" client pair "$from_url") || fail "could not register a browser"
client wait "$from_url" "$cookie" "$from" 60 >/dev/null || fail "the service does not run $from"
first_serves_the_screen

# Waits until the update to $1 fails, and checks that it says $2 and changed nothing.
refused() {
  i=0
  until info "$from_url" | grep -q "\"failed\":{[^}]*\"version\":\"$1\""; do
    i=$((i + 1))
    [ "$i" -lt 60 ] || fail "the update to $1 did not fail: $(info "$from_url")"
    sleep 1
  done
  info "$from_url" | grep -q "$2" || fail "the failure does not say \"$2\": $(info "$from_url")"
  [ "$(readlink "$root/current")" = "versions/$from" ] || fail "current changed"
  [ ! -e "$root/versions/$1" ] || fail "versions/$1 is there"
  [ ! -e "$root/web-release" ] || fail "web-release/ is there: $(ls -a "$root/web-release")"
  [ -z "$(find "$root/versions" -mindepth 1 -maxdepth 1 -name '.*')" ] || fail "something is left hidden in versions/"
  first_serves_the_screen
}

echo "--- a release that does not match"
client update "$from_url" "$cookie" "$bad" >/dev/null || fail "hub.update $bad was refused"
refused "$bad" "SHA-256"

echo "--- $to, with no gasho-web to be had"
client update "$from_url" "$cookie" "$to" >/dev/null || fail "hub.update $to was refused"
refused "$to" "画面を受け持つ gasho-web を用意できなかったので、更新をやめました（Gasho サーバーは $from のまま、画面もこれまでどおり動いています）：gasho-web のリリースがまだありません"
echo "✓ the update to $to changed nothing without gasho-web"

cp -R "$web_releases"/. "$work/web/"

echo "--- $to, with gasho-web telling of another Gasho server: back to $from"
web_env "$another_url"
client update "$from_url" "$cookie" "$to" >/dev/null || fail "hub.update $to was refused"
i=0
until [ -e "$root/rollback.json" ]; do
  i=$((i + 1))
  [ "$i" -lt 240 ] || fail "$to did not go back to $from"
  sleep 1
done
grep -q "gasho-web が教える Gasho サーバー（${another_url}）が、この Gasho サーバー（ポート ${to_port}）ではありません" "$root/rollback.json" || fail "rollback.json does not say why: $(cat "$root/rollback.json")"
first_serves_the_screen
info "$from_url" | grep -q "\"rolledBack\":{[^}]*gasho-web" || fail "the Gasho server does not say it went back, and why: $(info "$from_url")"
[ -x "$data_dir/web/current/gasho-web" ] || fail "gasho-web was not installed"
echo "✓ $to went back to $from, which serves the screen again: $(cat "$root/rollback.json")"
web_env "$relay_url"

echo "--- update to $to, gasho-web telling of a relay before it on another port"
client update "$from_url" "$cookie" "$to" || fail "hub.update $to was refused"
client wait "$to_url" "$cookie" "$to" 240 >/dev/null || fail "the service did not become $to on $to_port"
[ "$(readlink "$root/current")" = "versions/$to" ] || fail "current links to $(readlink "$root/current"), not versions/$to"
i=0
until [ ! -e "$root/trial.json" ]; do
  i=$((i + 1))
  [ "$i" -lt 120 ] || fail "$to is not confirmed: $(cat "$root/trial.json")"
  sleep 1
done
grep -q "\"to\": \"$to\"" "$root/update.json" || fail "update.json does not say $to: $(cat "$root/update.json")"
[ -f "$db.before-$to" ] || fail "the database from before ($db.before-$to) is not kept"
[ "$("$bin" version)" = "$to" ] || fail "~/.local/bin/gasho-hub version is not $to"
[ ! -e "$root/versions/$to/web" ] || fail "versions/$to has a screen"
# The update puts the gasho-plugin-host of $to beside its gasho-hub, when its release has one (4rtofl/Gasho.Hub#335).
if tar -tzf "$(ls "$releases/$to"/*.tar.gz | head -n 1)" | grep -qx '\(\./\)\{0,1\}gasho-plugin-host'; then
  [ -x "$root/versions/$to/gasho-plugin-host" ] || fail "versions/$to/gasho-plugin-host is not there"
  echo "✓ the update put gasho-plugin-host of $to beside gasho-hub"
fi
[ ! -e "$root/web-release" ] || fail "web-release/ is left: $(ls -a "$root/web-release")"
web_answers || fail "gasho-web does not answer on $web_port"
hub=$(curl -fs "$web_url/.well-known/gasho-hub") || fail "gasho-web does not say where the Gasho server is"
echo "$hub" | grep -q "\"$relay_url\"" || fail "gasho-web says the Gasho server is $hub, not $relay_url"
grep -q "gasho-web tells of $relay_url, which reaches this Gasho server" "$log" || fail "$to did not check that $relay_url reaches it"
grep -q "GET /api/health" "$work/relay.log" || fail "$to did not ask through the relay: $(cat "$work/relay.log")"
curl -fs "$to_url/" | grep -q "<a href=\"http://127.0.0.1:$web_port/\">" || fail "$to does not show the way to gasho-web: $(curl -s "$to_url/" | head -c 400)"
events=$(client events "$to_url" "$cookie")
echo "$events" | grep -q "Gasho:hub.update" || fail "the operations log has no Gasho:hub.update: $events"
echo "✓ updated to $to on $to_port through a relay, gasho-web serves the screen on $web_port ($hub)"
# gasho-web, started again below, tells of the Gasho server's own port (its default when the ports are not pinned).
web_env

echo "--- back to $from, told to fail as it starts"
printf 'GASHO_HUB_FAIL_ON_START=%s\n' "$from" >>"$config_dir/hub.env"
rm -f "$root/rollback.json"
client update "$to_url" "$cookie" "$from" || fail "hub.update $from was refused"
i=0
until [ -e "$root/rollback.json" ]; do
  i=$((i + 1))
  [ "$i" -lt 120 ] || fail "$from did not go back to $to"
  sleep 1
done
client wait "$to_url" "$cookie" "$to" 120 >/dev/null || fail "the service did not go back to $to"
[ "$(readlink "$root/current")" = "versions/$to" ] || fail "current links to $(readlink "$root/current"), not versions/$to"
info "$to_url" | grep -q "\"rolledBack\":{[^}]*GASHO_HUB_FAIL_ON_START" || fail "the server does not say it went back, and why: $(info "$to_url")"
[ -f "$db.before-$from" ] || fail "$db.before-$from is gone after going back to $to"
i=0
until web_answers; do
  i=$((i + 1))
  [ "$i" -lt 120 ] || fail "gasho-web was not started again"
  sleep 1
done
hub=$(curl -fs "$web_url/.well-known/gasho-hub") || fail "gasho-web does not say where the Gasho server is"
echo "$hub" | grep -q ":$to_port\"" || fail "gasho-web says the Gasho server is $hub, not on $to_port"
i=0
until grep -q "gasho-web tells of http://[^ ]*:$to_port, which reaches this Gasho server" "$log"; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || fail "$to did not check that gasho-web tells of it ($hub)"
  sleep 1
done
echo "✓ $from went back to $to, and gasho-web serves the screen again ($hub): $(cat "$root/rollback.json")"
sed -i.bak '/GASHO_HUB_FAIL_ON_START/d' "$config_dir/hub.env"

echo "--- back to $from"
asked=$(grep -c "GET /assets/" "$work/server.log")
client update "$to_url" "$cookie" "$from" || fail "hub.update $from was refused"
first_serves_the_screen
[ "$(grep -c "GET /assets/" "$work/server.log")" -eq "$asked" ] || fail "$from was downloaded again"
i=0
until [ ! -e "$root/trial.json" ]; do
  i=$((i + 1))
  [ "$i" -lt 120 ] || fail "$from is not confirmed: $(cat "$root/trial.json")"
  sleep 1
done
first_serves_the_screen
echo "✓ gasho-hub $from moved to gasho-web with $to, came back from a version that failed, and back to $from with its screen"
