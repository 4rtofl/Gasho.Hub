#!/bin/sh

# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Makes a macOS runner a machine without gasho-hub again, between the checks of the darwin-arm64 job of CI
# (.github/workflows/ci.yml), each of which wants one (scripts/check-install.sh, scripts/check-update.sh): the
# services (gasho-hub's and gasho-web's) are stopped and taken out of launchd, and what was installed is removed. Everything is in the runner's own
# home. CI only: it refuses to run anywhere but a GitHub Actions runner on macOS, as on a machine of one's own it would
# take away its Gasho server.
set -eu

[ "${GITHUB_ACTIONS:-}" = true ] || { echo "ci-darwin-reset.sh runs only on a GitHub Actions runner" >&2; exit 2; }
[ "$(uname -s)" = Darwin ] || { echo "ci-darwin-reset.sh is for macOS" >&2; exit 2; }

for label in local.gasho.hub local.gasho.web; do
  launchctl bootout "gui/$(id -u)/$label" 2>/dev/null || true
  # Gone back to a version that serves the screen, gasho-hub disabled gasho-web's: a new one would not load.
  launchctl enable "gui/$(id -u)/$label" 2>/dev/null || true
done

for port in 7740 7742; do
  i=0
  while nc -z 127.0.0.1 "$port" 2>/dev/null; do
    i=$((i + 1))
    [ "$i" -lt 50 ] || { echo "port $port is still in use after the services were stopped" >&2; exit 1; }
    sleep 0.2
  done
done

rm -rf "$HOME/.local/share/gasho" "$HOME/.config/gasho"
rm -f "$HOME/Library/LaunchAgents/local.gasho.hub.plist" "$HOME/Library/LaunchAgents/local.gasho.web.plist" \
  "$HOME/Library/Logs/gasho-hub.log" "$HOME/Library/Logs/gasho-web.log" "$HOME/.local/bin/gasho-hub" "$HOME/.local/bin/gasho-web"
echo "✓ no gasho-hub nor gasho-web on this machine"
