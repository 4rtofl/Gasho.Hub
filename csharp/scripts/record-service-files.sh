#!/bin/sh
# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Records what the Go gasho-hub writes as the service's files (its systemd unit and launchd plist) into
# csharp/tests/GashoHub.Tests/Service/testdata, which the C# one's tests compare with its own, byte for byte
# (4rtofl/Gasho.Hub#212). record-service-files.go runs as a test of go/internal/service, put beside it by go test's
# -overlay: go/ is left as it is. Run it again when the Go one's files change. Usage:
#
#   sh csharp/scripts/record-service-files.sh
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out="$root/csharp/tests/GashoHub.Tests/Service/testdata"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"
printf '{"Replace":{"%s":"%s"}}\n' "$root/go/internal/service/record_service_files_test.go" "$here/record-service-files.go" >"$work/overlay.json"
GASHO_SERVICE_FILES_OUT="$out" go -C "$root/go" test -count=1 -overlay "$work/overlay.json" -run '^TestRecordServiceFiles$' ./internal/service
ls "$out"
