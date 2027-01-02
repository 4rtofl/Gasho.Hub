// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"strings"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// CopyDB copies the database of ctx (an application's) into the file to with SQLite's VACUUM INTO: a consistent copy
// while the Gasho server keeps the database open (db::copy_to of the Rust gasho-hub). An update keeps it as
// hub.db.before-<version>, and checks a new version on another.
func CopyDB(ctx context.Context, to string) error {
	if err := sys.OwnFiles(to); err != nil {
		return err
	}
	_, err := db.Exec(ctx, vacuumInto(to))
	return err
}

func vacuumInto(to string) string {
	return "VACUUM INTO '" + strings.ReplaceAll(to, "'", "''") + "'"
}

// ReadOnly opens the database dbFile read only (mode=ro), only to copy it (CopyFrom), never migrated: `gasho-hub
// install` and `service use` copy the database of the Gasho server running now, which keeps it and may be writing it
// (configure_read_only of the Rust gasho-hub). Read only, it writes nothing into hub.db or its -wal and checkpoints
// nothing; as any reader of a WAL database, it marks in -shm what it reads, and makes an empty -wal and a -shm when
// they are not there. modernc's SQLite reads mode=ro only in a "file:" URI, which Laravel Go's driver would put under
// the base path (and it sets journal_mode(wal), a write), so it is opened through database/sql with modernc's driver,
// which Laravel Go's sqlite package registers as "sqlite".
func ReadOnly(dbFile string) (*sql.DB, error) {
	file, err := filepath.Abs(dbFile)
	if err != nil {
		return nil, err
	}
	// On Windows, C:\… is file:///C:/….
	path := filepath.ToSlash(file)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	name := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}).String()
	return sql.Open("sqlite", name)
}

// CopyFrom copies the database opened by ReadOnly into the file to with VACUUM INTO, which a read-only connection
// may run.
func CopyFrom(ctx context.Context, from *sql.DB, to string) error {
	if err := sys.OwnFiles(to); err != nil {
		return err
	}
	_, err := from.ExecContext(ctx, vacuumInto(to))
	return err
}
