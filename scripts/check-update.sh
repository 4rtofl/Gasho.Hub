#!/bin/sh

# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Checks the update of gasho-hub as a machine runs it, from a published version that has gasho-web beside it (1.128.0) to
# this source, which has none (4rtofl/Gasho.Hub#411): releases of both and gasho-web's are served by a local HTTP server
# as gasho.4rtofl.org/hub/ and /web/ serve them (scripts/serve-releases.ts), the first is installed with its install.sh,
# which installs gasho-web too, and a browser (scripts/hub-client.ts) asks the service's Gasho server to update
# (hub.update), as the screen does. CI runs it in the runner's own home (.github/workflows/ci.yml, macos.yml).
#
#   - to a release whose tarball does not match its manifest.json: the update fails, says so, and nothing changes
#   - to the second, told to fail as it starts (GASHO_HUB_FAIL_ON_START): it goes back to the first by itself, and says
#     why (rolledBack)
#   - to the second: switched, restarted on its port and confirmed after its trial
#   - through all of these gasho-web runs on as it was, never started again, and none of its files and settings changes
#   - gasho-web stopped as docs/install.md says: the second takes its port, without being started again
#   - back to the first, told to fail as it starts: it goes back to the second by itself, which takes the port again
#   - back to the first (「前の版に戻す」), without downloading it: the first starts gasho-web again, on its port
#
#   sh scripts/check-update.sh <releases> <from> <to> <web-releases>
#
# <releases> holds <version>/ with manifest.json, install.sh and the tarballs: <from> as published (scripts/published.ts),
# <to> as pack.ts builds it from this source (scripts/next-release.ts); <web-releases> holds gasho-web's, as published.
# Where it may be run, and on which ports: scripts/check-lib.sh.
set -eu

[ $# -eq 4 ] || {
  echo "usage: sh scripts/check-update.sh <releases> <from> <to> <web-releases>" >&2
  exit 2
}
releases=$1 from=$2 to=$3 web_releases=$4
here=$(cd "$(dirname "$0")" && pwd)
. "$here/check-lib.sh"

cp -R "$releases/$from" "$releases/$to" "$work/"
# 1.999.999: the second release, with a SHA-256 that does not match its tarball.
bad=1.999.999
mkdir "$work/$bad"
cp "$releases/$to"/*.tar.gz "$work/$bad/"
sed -e "s/\"version\": \"$to\"/\"version\": \"$bad\"/" -e 's/"sha256": "[0-9a-f]*"/"sha256": "0000000000000000000000000000000000000000000000000000000000000000"/' \
  "$releases/$to/manifest.json" >"$work/$bad/manifest.json"
mkdir "$work/web"
cp -R "$web_releases"/. "$work/web/"
serve_releases "$to"
settings

web_answers() {
  curl -fs -o /dev/null "$web_url/web/config.json"
}
# gasho-web's process, and how many times it was started.
web_run() {
  case $(uname -s) in
    Darwin) launchctl print "gui/$(id -u)/local.gasho.web" | sed -n -e 's/^[[:space:]]*pid = /pid /p' -e 's/^[[:space:]]*runs = /runs /p' ;;
    *) echo "pid $(cat "$FAKE_SYSTEMD_DIR/gasho-web.pid") runs $(grep -c '^\[fake-systemd\] starting' "$web_log")" ;;
  esac
}
# Every file of gasho-web and of its settings, by its bytes, and what its links point to.
web_files() {
  find "$data_dir/web" "$config_dir/web.env" "$web_service" "$HOME/.local/bin/gasho-web" -type f -exec cksum {} + | sort
  find "$data_dir/web" "$HOME/.local/bin/gasho-web" -type l -exec sh -c 'for l; do echo "$l -> $(readlink "$l")"; done' sh {} + | sort
}
web_as_it_was() {
  web_answers || fail "gasho-web does not answer on $web_port"
  [ "$(web_run)" = "$run_before" ] || fail "gasho-web was started again: $(web_run), before: $run_before"
  web_files >"$work/web-files.now"
  diff "$work/web-files" "$work/web-files.now" >&2 || fail "gasho-web's files changed"
}
current_is() {
  [ "$(readlink "$root/current")" = "versions/$1" ] || fail "current links to $(readlink "$root/current"), not versions/$1"
}
rolled_back() {
  [ -e "$root/rollback.json" ]
}
fail_on_start() {
  printf 'GASHO_HUB_FAIL_ON_START=%s\n' "$1" >>"$config_dir/hub.env"
}
no_fail_on_start() {
  sed -i.bak '/GASHO_HUB_FAIL_ON_START/d' "$config_dir/hub.env"
}

echo "--- install $from, and gasho-web with it"
GASHO_HUB_RELEASES=$base GASHO_WEB_RELEASES=$web_base sh <"$work/$from/install.sh" || fail "install.sh $from failed"
[ "$("$bin" version)" = "$from" ] || fail "gasho-hub version is not $from"
cookie=$(GASHO_HUB_BIN="$bin" client pair "$url") || fail "could not register a browser"
client wait "$url" "$cookie" "$from" 60 >/dev/null || fail "the service does not run $from"
until_ok 60 "gasho-web does not answer on $web_port" web_answers
# The trial of its own is over: it changes no file of its own from here on.
sleep 7
run_before=$(web_run)
web_files >"$work/web-files"
[ "$(wc -l <"$work/web-files")" -gt 3 ] || fail "gasho-web's files are not found: $(cat "$work/web-files")"
hub_env=$(cksum <"$config_dir/hub.env")

echo "--- a release that does not match"
client update "$url" "$cookie" "$bad" >/dev/null || fail "hub.update $bad was refused"
bad_failed() {
  info "$url" | grep -q "\"failed\":{[^}]*\"version\":\"$bad\""
}
until_ok 60 "the update to $bad did not fail" bad_failed
info "$url" | grep -q "SHA-256" || fail "the failure does not say SHA-256: $(info "$url")"
current_is "$from"
gone "$root/versions/$bad" || fail "versions/$bad is there"
[ -z "$(find "$root/versions" -mindepth 1 -maxdepth 1 -name '.*')" ] || fail "something is left hidden in versions/"
web_as_it_was
echo "✓ a release that does not match changed nothing"

echo "--- $to, told to fail as it starts: back to $from"
fail_on_start "$to"
client update "$url" "$cookie" "$to" >/dev/null || fail "hub.update $to was refused"
until_ok 120 "$to did not go back to $from" rolled_back
client wait "$url" "$cookie" "$from" 120 >/dev/null || fail "the service did not go back to $from"
current_is "$from"
info "$url" | grep -q "\"rolledBack\":{[^}]*GASHO_HUB_FAIL_ON_START" || fail "the server does not say it went back, and why: $(info "$url")"
web_as_it_was
echo "✓ $to went back to $from: $(cat "$root/rollback.json")"
no_fail_on_start
rm -f "$root/rollback.json"

echo "--- update to $to"
client update "$url" "$cookie" "$to" || fail "hub.update $to was refused"
client wait "$url" "$cookie" "$to" 240 >/dev/null || fail "the service did not become $to on $port"
current_is "$to"
until_ok 120 "$to is not confirmed" gone "$root/trial.json"
grep -q "\"to\": \"$to\"" "$root/update.json" || fail "update.json does not say $to: $(cat "$root/update.json")"
[ -f "$db.before-$to" ] || fail "the database from before ($db.before-$to) is not kept"
[ "$("$bin" version)" = "$to" ] || fail "~/.local/bin/gasho-hub version is not $to"
[ "$(cksum <"$config_dir/hub.env")" = "$hub_env" ] || fail "hub.env changed"
# The update puts the gasho-plugin-host of $to beside its gasho-hub, when its release has one (4rtofl/Gasho.Hub#335).
if tar -tzf "$releases/$to/gasho-hub-$mine.tar.gz" | grep -qx '\(\./\)\{0,1\}gasho-plugin-host'; then
  [ -x "$root/versions/$to/gasho-plugin-host" ] || fail "versions/$to/gasho-plugin-host is not there"
  echo "✓ the update put gasho-plugin-host of $to beside gasho-hub"
fi
client events "$url" "$cookie" | grep -q "Gasho:hub.update" || fail "the operations log has no Gasho:hub.update: $(client events "$url" "$cookie")"
curl -fs "$url/" | grep -q "Gasho Canary" || fail "$to does not show how to get the app: $(curl -s "$url/" | head -c 400)"
grep -q "port $web_port (gasho-web's) is in use" "$log" || fail "$to did not say gasho-web's port is in use"
web_as_it_was
echo "✓ updated to $to on $port; gasho-web runs on $web_port as it did"

echo "--- gasho-web stopped: $to takes its port"
listening=$(grep -c "gasho-hub $to listening on" "$log")
case $(uname -s) in
  Darwin)
    launchctl bootout "gui/$(id -u)/local.gasho.web" || true
    launchctl disable "gui/$(id -u)/local.gasho.web"
    ;;
  *) systemctl --user disable gasho-web && systemctl --user stop gasho-web ;;
esac
until_ok 90 "$to did not take port $web_port" hub_on_web_port
[ "$(grep -c "gasho-hub $to listening on" "$log")" -eq "$listening" ] || fail "$to was started again"
web_files | diff "$work/web-files" - >&2 || fail "gasho-web's files changed"
echo "✓ $to took port $web_port"

echo "--- back to $from, told to fail as it starts: back to $to"
fail_on_start "$from"
client update "$url" "$cookie" "$from" || fail "hub.update $from was refused"
until_ok 120 "$from did not go back to $to" rolled_back
client wait "$url" "$cookie" "$to" 120 >/dev/null || fail "the service did not go back to $to"
current_is "$to"
info "$url" | grep -q "\"rolledBack\":{[^}]*GASHO_HUB_FAIL_ON_START" || fail "the server does not say it went back, and why: $(info "$url")"
until_ok 90 "$to did not take port $web_port again" hub_on_web_port
echo "✓ $from went back to $to: $(cat "$root/rollback.json")"
no_fail_on_start

echo "--- back to $from"
asked=$(grep -c "GET /assets/" "$work/server.log")
client update "$url" "$cookie" "$from" || fail "hub.update $from was refused"
client wait "$url" "$cookie" "$from" 120 >/dev/null || fail "the service did not become $from"
current_is "$from"
[ "$(grep -c "GET /assets/" "$work/server.log")" -eq "$asked" ] || fail "$from was downloaded again"
until_ok 120 "$from is not confirmed" gone "$root/trial.json"
until_ok 60 "$from did not start gasho-web again on $web_port" web_answers
echo "✓ gasho-hub $from was updated to $to with gasho-web left as it was, and went back to $from, which started gasho-web again"
