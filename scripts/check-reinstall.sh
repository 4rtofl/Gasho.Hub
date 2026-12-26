#!/bin/sh

# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Checks what a machine meets that still has a version from before 1.2.0, which serves the screen itself (1.1.0, as
# published), now that this source does not take over from one (4rtofl/Gasho.Hub#411, docs/compatibility.md):
#
#   - updated from its screen to this source: this one goes back to it before it takes a port, and leaves why; the first
#     serves its screen again
#   - install.sh of this source: puts this one in its place, on its own port and gasho-web's, with no trial and no way
#     back by itself; the browsers stay registered, the database from before is kept, and no gasho-web is installed
#
#   sh scripts/check-reinstall.sh <releases> <from> <to> <web-releases>
#
# The arguments are those of scripts/check-update.sh. Where it may be run, and on which ports: scripts/check-lib.sh.
set -eu

[ $# -eq 4 ] || {
  echo "usage: sh scripts/check-reinstall.sh <releases> <from> <to> <web-releases>" >&2
  exit 2
}
releases=$1 from=$2 to=$3 web_releases=$4
here=$(cd "$(dirname "$0")" && pwd)
. "$here/check-lib.sh"
# The first serves everything on 7740, unless told its port.
from_url=http://127.0.0.1:${GASHO_HUB_PORT:-7740}

cp -R "$releases/$from" "$releases/$to" "$work/"
mkdir "$work/web"
cp -R "$web_releases"/. "$work/web/"
# gasho-web's latest, which the first gets ready as it updates.
serve_releases "$to"
settings

first_serves_the_screen() {
  client wait "$from_url" "$cookie" "$from" 120 >/dev/null || fail "the service did not become $from"
  [ "$(readlink "$root/current")" = "versions/$from" ] || fail "current links to $(readlink "$root/current"), not versions/$from"
  curl -fs "$from_url/" | grep -q "<title>Gasho" || fail "$from does not serve its screen: $(curl -s "$from_url/" | head -c 300)"
}

echo "--- install $from"
GASHO_HUB_RELEASES=$base sh <"$work/$from/install.sh" || fail "install.sh $from failed"
cookie=$(GASHO_HUB_BIN="$bin" client pair "$from_url") || fail "could not register a browser"
first_serves_the_screen

echo "--- $to, from the screen of $from: back to $from"
client update "$from_url" "$cookie" "$to" || fail "hub.update $to was refused"
went_back() {
  [ -e "$root/rollback.json" ]
}
until_ok 240 "$to did not go back to $from" went_back
first_serves_the_screen
grep -q "画面での更新では上げられません" "$root/rollback.json" || fail "rollback.json does not say why: $(cat "$root/rollback.json")"
info "$from_url" | grep -q "\"rolledBack\":{[^}]*install.sh" || fail "$from does not say why $to went back, and how to install it: $(info "$from_url")"
if grep -q "gasho-hub $to listening on" "$log"; then fail "$to took a port"; fi
gone "$data_dir/web" || fail "gasho-web was installed"
echo "✓ $to went back to $from, which serves its screen: $(cat "$root/rollback.json")"

echo "--- install.sh of $to"
GASHO_HUB_RELEASES=$base sh <"$releases/$to/install.sh" || fail "install.sh $to failed"
client wait "$url" "$cookie" "$to" 120 >/dev/null || fail "the service did not become $to on $port"
[ "$(readlink "$root/current")" = "versions/$to" ] || fail "current links to $(readlink "$root/current"), not versions/$to"
gone "$root/trial.json" || fail "$to is on trial: $(cat "$root/trial.json")"
[ -f "$db.before-$to" ] || fail "the database from before ($db.before-$to) is not kept"
until_ok 60 "gasho-hub does not answer on $web_port" hub_on_web_port
until_ok 30 "web-release/ is left" gone "$root/web-release"
if info "$url" | grep -q "\"$from\""; then fail "$to offers to go back to $from: $(info "$url")"; fi
gone "$data_dir/web" || fail "gasho-web was installed"
echo "✓ install.sh put $to in the place of $from, with its registrations"
