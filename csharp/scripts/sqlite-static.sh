#!/bin/sh
# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# Builds libe_sqlite3.a, SQLite linked into the NativeAOT binary, for a machine whose SQLitePCLRaw.lib.e_sqlite3 has
# no static library (macOS): SQLite 3.53.3, the version of SQLitePCLRaw.lib.e_sqlite3 3.53.3, with the options its
# e_sqlite3 is built with, and its sqlite3_key family (which say SQLITE_ERROR: no encryption). Usage:
#
#   sh csharp/scripts/sqlite-static.sh <folder>    # writes <folder>/libe_sqlite3.a
#
# Then: dotnet publish csharp/src/GashoHub -r osx-arm64 -p:SqliteStaticLibrary=<folder>/libe_sqlite3.a
set -eu

out=$1
version=3530300
sha256=646421e12aac110282ef8cc68f1a62d4bb15fc7b8f09da0b53e29ee690500431
mkdir -p "$out"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

curl -sSfL --retry 3 -o "$work/sqlite.zip" "https://www.sqlite.org/2026/sqlite-amalgamation-$version.zip"
if command -v sha256sum >/dev/null; then
  got=$(sha256sum "$work/sqlite.zip" | cut -d' ' -f1)
else
  got=$(shasum -a 256 "$work/sqlite.zip" | cut -d' ' -f1)
fi
if [ "$got" != "$sha256" ]; then
  echo "sqlite-amalgamation-$version.zip: sha256 $got, want $sha256" >&2
  exit 1
fi
unzip -q "$work/sqlite.zip" -d "$work"

cat >"$work/key.c" <<'C'
/* e_sqlite3's: no encryption. */
int sqlite3_key(void *db, const void *key, int n) { return 1; }
int sqlite3_key_v2(void *db, const char *name, const void *key, int n) { return 1; }
int sqlite3_rekey(void *db, const void *key, int n) { return 1; }
int sqlite3_rekey_v2(void *db, const char *name, const void *key, int n) { return 1; }
C

# For the oldest macOS .NET's NativeAOT links for (14.0), not the runner's own: the linker warns of objects built for a
# newer one.
if [ "$(uname -s)" = Darwin ]; then
  export MACOSX_DEPLOYMENT_TARGET=${MACOSX_DEPLOYMENT_TARGET:-14.0}
fi

# The options of e_sqlite3 (strings of SQLitePCLRaw.lib.e_sqlite3's libe_sqlite3.a for linux-x64).
${CC:-clang} -O2 -fPIC -c "$work/sqlite-amalgamation-$version/sqlite3.c" -o "$work/sqlite3.o" \
  -DSQLITE_THREADSAFE=1 -DSQLITE_DQS=0 -DSQLITE_DEFAULT_FOREIGN_KEYS=1 -DSQLITE_TEMP_STORE=1 \
  -DSQLITE_ENABLE_COLUMN_METADATA -DSQLITE_ENABLE_FTS3 -DSQLITE_ENABLE_FTS3_PARENTHESIS -DSQLITE_ENABLE_FTS4 \
  -DSQLITE_ENABLE_FTS5 -DSQLITE_ENABLE_GEOPOLY -DSQLITE_ENABLE_MATH_FUNCTIONS -DSQLITE_ENABLE_PREUPDATE_HOOK \
  -DSQLITE_ENABLE_RTREE -DSQLITE_ENABLE_SESSION -DSQLITE_ENABLE_SNAPSHOT
${CC:-clang} -O2 -fPIC -c "$work/key.c" -o "$work/key.o"
rm -f "$out/libe_sqlite3.a"
ar rcs "$out/libe_sqlite3.a" "$work/sqlite3.o" "$work/key.o"
echo "$out/libe_sqlite3.a"
