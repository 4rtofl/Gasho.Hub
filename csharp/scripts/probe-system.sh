#!/bin/sh
# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# What a NativeAOT build of the C# gasho-hub needs of the system (4rtofl/Gasho.Hub#205): the libraries it is linked
# with, the glibc symbol versions it asks for, the libraries it opens as it runs (.NET's cryptography opens OpenSSL on
# Linux; not in ldd), and which distributions it starts on (`gasho-hub version`, in docker). Each distribution in
# $DISTROS. Written to the job's summary on GitHub Actions too. Usage:
#
#   sh csharp/scripts/probe-system.sh <name> <binary>
set -u

name=$1
bin=$2
summary=${GITHUB_STEP_SUMMARY:-/dev/null}
if [ ! -x "$bin" ]; then
  echo "$name: no binary at $bin"
  printf '### %s\n\nno binary (the build failed)\n\n' "$name" >>"$summary"
  exit 1
fi
dir=$(cd "$(dirname "$bin")" && pwd)
base=$(basename "$bin")

kind=$(file -b "$bin" 2>/dev/null || echo "(file is not installed)")
linked=$(ldd "$bin" 2>&1 | awk '{print $1}' | tr '\n' ' ')
glibc=$(objdump -T "$bin" 2>/dev/null | grep -oE 'GLIBC_[0-9.]+' | sort -uV | tail -n 1)
opened=$(strings "$bin" | grep -oE '^lib(ssl|crypto|z|icuuc|stdc\+\+)\.so[.0-9]*$' | sort -u | tr '\n' ' ')
echo "$name: $kind"
echo "linked with: $linked"
echo "newest glibc symbol version: ${glibc:-none}"
echo "opened as it runs: ${opened:-none}"

runs=""
for image in ${DISTROS:-ubuntu:24.04}; do
  docker pull -q "$image" >/dev/null 2>&1 || true
  if out=$(docker run --rm -v "$dir:/b:ro" "$image" "/b/$base" version 2>&1); then
    echo "$image: runs ($out)"
    runs="$runs $image: runs<br>"
  else
    why=$(printf '%s' "$out" | tail -n 1 | cut -c1-160)
    echo "$image: does not run ($why)"
    runs="$runs $image: does not run ($why)<br>"
  fi
done

{
  printf '### %s\n\n' "$name"
  printf -- '- %s\n' "$kind"
  printf -- '- linked with: %s\n' "$linked"
  printf -- '- newest glibc symbol version: %s\n' "${glibc:-none}"
  printf -- '- opened as it runs: %s\n' "${opened:-none}"
  printf -- '- distributions:<br>%s\n\n' "$runs"
} >>"$summary"
