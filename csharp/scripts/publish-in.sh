#!/bin/sh
# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Publishes the C# gasho-hub inside a container (the csharp (probe) job of ci.yml, and perf.yml): of the repository,
# mounted read-only at /src, csharp/ and global.json are copied without what dotnet built on the runner (bin/, obj/, so
# that no link of it is taken again), with what the build reads of go/ (the version, go/internal/version, and the list
# of Beta features, go/internal/beta/features.json: GashoHub.csproj), and published with the SDK of global.json
# (installed when the container has no SDK of .NET 11) into <out>. Usage:
#
#   sh /src/csharp/scripts/publish-in.sh <out> <dotnet publish arguments>
set -eu

out=$1
shift
work=$(mktemp -d)
mkdir -p "$work/go/internal/beta"
cp -R /src/csharp /src/global.json "$work/"
cp -R /src/go/internal/version "$work/go/internal/"
cp /src/go/internal/beta/features.json "$work/go/internal/beta/"
find "$work/csharp" -type d \( -name bin -o -name obj \) -prune -exec rm -rf {} +

# A container may have a dotnet with no SDK (the prereqs images of dotnet-buildtools).
dotnet=dotnet
if ! dotnet --list-sdks 2>/dev/null | grep -q '^11\.0\.'; then
  curl -sSfL https://dot.net/v1/dotnet-install.sh -o "$work/dotnet-install.sh"
  bash "$work/dotnet-install.sh" --jsonfile "$work/global.json" --install-dir "$work/dotnet" >/dev/null
  dotnet=$work/dotnet/dotnet
fi
cd "$work"
"$dotnet" publish csharp/src/GashoHub -c Release -o "$out" "$@"
ls -l "$out"
