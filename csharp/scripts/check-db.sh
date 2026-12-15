#!/bin/sh
# SPDX-FileCopyrightText: 2026 4rtofl
#
# SPDX-License-Identifier: MPL-2.0

# hub.db goes back and forth between the Go gasho-hub and the C# one (4rtofl/Gasho.Hub#205): one the Go one made is
# opened by the C# one, then by the Go one again; one the C# one made is opened by the Go one. Each says ok, and the
# tables, the migrations and user_version stay the Go one's. Usage:
#
#   sh csharp/scripts/check-db.sh <Go gasho-hub> <C# gasho-hub>
set -eu

go=$1
cs=$2
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export GASHO_HUB_ENV=off

shape() {
  python3 -I - "$1" <<'PY'
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
print("user_version", c.execute("pragma user_version").fetchone()[0])
print("journal_mode", c.execute("pragma journal_mode").fetchone()[0])
for row in c.execute("select migration, batch from migrations order by id"):
    print("migration", *row)
for row in sorted(c.execute("select type, name, sql from sqlite_master where name not like 'sqlite_%'")):
    print(*row)
PY
}

"$go" check-db "$work/go.db"
shape "$work/go.db" >"$work/go.txt"
"$cs" check-db "$work/go.db"
"$go" check-db "$work/go.db"
shape "$work/go.db" >"$work/go-after.txt"
diff -u "$work/go.txt" "$work/go-after.txt"

"$cs" check-db "$work/cs.db"
shape "$work/cs.db" >"$work/cs.txt"
diff -u "$work/go.txt" "$work/cs.txt"
"$go" check-db "$work/cs.db"
echo "hub.db goes back and forth: $(grep -c '^migration' "$work/go.txt") migrations, $(grep '^user_version' "$work/go.txt")"
