package app

import (
	"context"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/db"
)

// CopyDB copies the database of ctx (an application's) into the file to with SQLite's VACUUM INTO: a consistent copy
// while the Gasho server keeps the database open (db::copy_to of the Rust gasho-hub). An update keeps it as
// hub.db.before-<version>, and checks a new version on another.
func CopyDB(ctx context.Context, to string) error {
	_, err := db.Exec(ctx, "VACUUM INTO '"+strings.ReplaceAll(to, "'", "''")+"'")
	return err
}

// NewCopier makes an application on the database dbFile only to copy it (CopyDB), never migrated: `gasho-hub install`
// and `service use` copy the database of the Gasho server running now, which keeps it. The Rust gasho-hub opens it
// read only (mode=ro); modernc's SQLite reads mode=ro only in a "file:" name, which Laravel Go's driver would put under
// the base path, and query_only refuses VACUUM INTO too, so it is opened as the Gasho server opens it, and nothing but
// VACUUM INTO runs on it (hub.db is in WAL mode already: opening it changes nothing).
func NewCopier(dbFile string) (*laravel.App, error) {
	options, err := Options(dbFile)
	if err != nil {
		return nil, err
	}
	options.Migrations = nil
	return laravel.New(options)
}
