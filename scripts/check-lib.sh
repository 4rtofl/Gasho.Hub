# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# What scripts/check-install.sh, check-update.sh and check-reinstall.sh share: they run install.sh and the update as a
# machine does, in the home of whom runs them. Read with `.` by a script that set $here (the folder of scripts/).
#
# On Linux the services are run by a stand-in for systemctl (scripts/fake-systemd/), not the user's systemd; on macOS by
# launchd. The Gasho server listens on 7742 (one before 1.2.0 on 7740), and gasho-web's port is 7740; with GASHO_HUB_PORT
# (and GASHO_WEB_PORT), hub.env and web.env keep them where they say instead. Run them only where no Gasho server nor
# gasho-web is installed: a runner, a container, or (on Linux) with HOME and XDG_* pointed at a temporary folder and other
# ports.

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
    mine=darwin-arm64
    service="$HOME/Library/LaunchAgents/local.gasho.hub.plist"
    web_service="$HOME/Library/LaunchAgents/local.gasho.web.plist"
    log="$HOME/Library/Logs/gasho-hub.log"
    web_log="$HOME/Library/Logs/gasho-web.log"
    ;;
  *)
    mine=linux-x64
    service="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/gasho-hub.service"
    web_service="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/gasho-web.service"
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
[ ! -e "$service" ] || fail "$service is there already: run this on a machine without gasho-hub"
[ ! -e "$data_dir/web" ] || fail "$data_dir/web is there already: run this on a machine without gasho-web"

work=$(mktemp -d)
# The processes of the check's own, stopped as it ends.
pids=
# It ends with the status the check ended with: macOS's sh would end a check that failed with the last command's here.
cleanup() {
  code=$?
  for p in $pids; do kill "$p" 2>/dev/null || true; done
  if [ "$(uname -s)" != Darwin ]; then
    systemctl --user stop gasho-hub || true
    systemctl --user stop gasho-web || true
  fi
  rm -rf "$work"
  exit "$code"
}
trap cleanup EXIT

# until_ok <seconds> <what> <command...>: until the command succeeds, or fails saying <what>.
until_ok() {
  tries=$1 what=$2
  shift 2
  i=0
  until "$@"; do
    i=$((i + 1))
    [ "$i" -lt "$tries" ] || fail "$what"
    sleep 1
  done
}
gone() {
  [ ! -e "$1" ]
}

client() {
  node "$here/hub-client.ts" "$@"
}
info() {
  client server "$1" "$cookie"
}

# Checks that gasho-hub answers on gasho-web's port in its place: where the Gasho server is, and how to get the app, and
# nothing of the Gasho server's own.
hub_on_web_port() {
  hub=$(curl -fs "$web_url/.well-known/gasho-hub") || return 1
  [ "$hub" = "{\"hub\":\"$url\"}" ] || fail "port $web_port says the Gasho server is $hub, not $url"
  curl -fs "$web_url/" | grep -q "Gasho Canary" || fail "port $web_port does not show how to get the app: $(curl -s "$web_url/" | head -c 300)"
  for p in api/health ws/daemon plugins/x staging/idle; do
    [ "$(curl -s -o /dev/null -w '%{http_code}' "$web_url/$p")" = 404 ] || fail "port $web_port answers /$p of the Gasho server"
  done
}

# Serves $work (a release per version) and $work/web (gasho-web's) as gasho.4rtofl.org/hub/ and /web/ do: $base, $web_base.
serve_releases() {
  mkdir -p "$work/web"
  node "$here/serve-releases.ts" "$work" --latest "$1" --web "$work/web" >"$work/server.log" 2>&1 &
  pids="$pids $!"
  i=0
  until base=$(head -n 1 "$work/server.log") && [ -n "$base" ]; do
    i=$((i + 1))
    [ "$i" -lt 50 ] || fail "serve-releases.ts did not start: $(cat "$work/server.log")"
    sleep 0.1
  done
  web_base=${base%/hub}/web
  echo "releases at $base, gasho-web's at $web_base"
}

# hub.env and web.env: where the releases are, short trials, and the ports when they are told.
settings() {
  mkdir -p "$config_dir"
  printf 'GASHO_HUB_RELEASES=%s\nGASHO_WEB_RELEASES=%s\nGASHO_HUB_PROBATION_MS=5000\n' "$base" "$web_base" >>"$config_dir/hub.env"
  printf 'GASHO_WEB_PROBATION_MS=5000\n' >"$config_dir/web.env"
  if [ -n "${GASHO_HUB_PORT:-}" ]; then
    printf 'GASHO_HUB_PORT=%s\n' "$port" >>"$config_dir/hub.env"
    printf 'GASHO_WEB_PORT=%s\nGASHO_HUB_URL=%s\n' "$web_port" "$url" >>"$config_dir/web.env"
  fi
}
