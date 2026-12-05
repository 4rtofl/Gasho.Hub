#!/bin/sh
# Makes a macOS runner a machine without gasho-hub again, between the checks of the darwin-arm64 job of CI
# (.github/workflows/ci.yml), each of which wants one (scripts/check-install.sh, scripts/check-update.sh): the
# service is stopped and taken out of launchd, and what was installed is removed. Everything is in the runner's own
# home. CI only: it refuses to run anywhere but a GitHub Actions runner on macOS, as on a machine of one's own it would
# take away its Gasho server.
set -eu

[ "${GITHUB_ACTIONS:-}" = true ] || { echo "ci-darwin-reset.sh runs only on a GitHub Actions runner" >&2; exit 2; }
[ "$(uname -s)" = Darwin ] || { echo "ci-darwin-reset.sh is for macOS" >&2; exit 2; }

label=local.gasho.hub
launchctl bootout "gui/$(id -u)/$label" 2>/dev/null || true

port=${GASHO_HUB_PORT:-7740}
i=0
while nc -z 127.0.0.1 "$port" 2>/dev/null; do
  i=$((i + 1))
  [ "$i" -lt 50 ] || { echo "port $port is still in use after the service was stopped" >&2; exit 1; }
  sleep 0.2
done

rm -rf "$HOME/.local/share/gasho" "$HOME/.config/gasho"
rm -f "$HOME/Library/LaunchAgents/$label.plist" "$HOME/Library/Logs/gasho-hub.log" "$HOME/.local/bin/gasho-hub"
echo "✓ no gasho-hub on this machine"
