// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package hubdb opens hub.db, kept so that the TypeScript gasho-hub still opens it (Gasho.Hub#4, "版の決まり"), as the
// Rust gasho-hub does (src/db.rs):
//
//  1. user_version is kept at 7 or above. Below 2, the TypeScript gasho-hub takes the file for schema 1 and drops the
//     machines, the events and the notifications.
//  2. The rules of the TypeScript gasho-hub go on: a change that only adds raises user_version; one that an older
//     gasho-hub must not open writes the lowest schema that may open the file (min_schema in meta). A gasho-hub refuses
//     a file whose min_schema is above its own schema, rather than spoil it.
//
// The migrations are run here, through Laravel Go's db.Migrator, not by its `migrate` command (which asks for --force
// in production, and is not one of gasho-hub's commands).
package hubdb

import (
	"context"
	"fmt"
	"strconv"

	"go.laravel.com/db"
)

// SchemaVersion is the schema this gasho-hub writes (PRAGMA user_version). The TypeScript gasho-hub's was 7; 8 adds the
// column event of events, and its index; 9, the headings of the worktrees; 10, the On/Off of the Beta features; 11, the
// arrangement of the sidebar's items; 12, the policies of the Senjus (migrations).
const SchemaVersion = 12

// CheckMinSchema refuses a database that only a newer gasho-hub may open, as the TypeScript gasho-hub does, with its
// message.
func CheckMinSchema(ctx context.Context) error {
	tables, err := db.Select[string](ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'meta'")
	if err != nil || len(tables) == 0 {
		return err
	}
	values, err := db.Select[string](ctx, "SELECT value FROM meta WHERE key = 'min_schema'")
	if err != nil {
		return err
	}
	var min int64
	if len(values) > 0 {
		min, _ = strconv.ParseInt(values[0], 10, 64)
	}
	if min > SchemaVersion {
		return fmt.Errorf("このデータベースは、schema %d 以上の新しい Gasho サーバーでしか開けません（この版は schema %d）。Gasho サーバーを新しい版に戻してください。", min, SchemaVersion)
	}
	return nil
}

// UserVersion is the user_version of the database.
func UserVersion(ctx context.Context) (int64, error) {
	return db.SelectOne[int64](ctx, "PRAGMA user_version")
}

// Migrate opens the database of ctx for this gasho-hub: refuses one that is too new, keeps the write-ahead log the
// TypeScript gasho-hub uses, and runs the migrations that have not run. It returns how many ran.
func Migrate(ctx context.Context, migrations []db.Migration) (int, error) {
	if err := CheckMinSchema(ctx); err != nil {
		return 0, err
	}
	if _, err := db.Unprepared(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		return 0, err
	}
	ran, err := db.Migrator{DB: db.From(ctx), Migrations: migrations}.Migrate(ctx)
	if err != nil {
		return ran, err
	}
	version, err := UserVersion(ctx)
	if err != nil {
		return ran, err
	}
	if version < 7 {
		return ran, fmt.Errorf("hub.db の user_version が %d です。7 より小さいと、TypeScript 版の gasho-hub がマシン・イベント・通知を消します。", version)
	}
	return ran, nil
}
