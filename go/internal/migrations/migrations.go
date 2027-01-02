// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package migrations holds the migrations of hub.db, as Laravel Go's Migrator runs them (in name order, each recorded
// in the migrations table in the same transaction).
//
// The first is the tables of schema 7 of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57, apps/hub/src/store.ts),
// made only where they are not there yet, so that an existing hub.db is opened as it is (Gasho.Hub#4, plan A).
// user_version is raised to 7 and never lowered: below 2, the TypeScript gasho-hub would drop the machines, the events
// and the notifications. It is the same migration, with the same name, as the Rust gasho-hub's
// (database/migrations/0001_01_01_000000_gasho_schema_7.rs).
//
// Those after it only add (Gasho.Hub#4, "版の決まり"): each raises user_version, and an earlier gasho-hub, the
// TypeScript one included, still opens the file.
package migrations

import (
	"context"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/headings"
)

// All lists the migrations, as Laravel Go's Migrations option and db.Migrator take them.
var All = []db.Migration{
	{Name: "0001_01_01_000000_gasho_schema_7", Run: schema7},
	{Name: "2026_12_08_000000_events_event", Run: eventsEvent},
	{Name: "2026_12_08_120000_worktree_headings", Run: worktreeHeadings},
	{Name: "2026_12_09_000000_beta_features", Run: betaFeatures},
	{Name: "2026_12_15_000000_sidebar_items", Run: sidebarItems},
	{Name: "2026_12_15_120000_senju_policies", Run: senjuPolicies},
	{Name: "2026_12_22_000000_pairing_codes_kind", Run: pairingCodesKind},
	{Name: "2027_01_02_000000_device_hosts", Run: deviceHosts},
}

const schema7SQL = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS devices (
  id TEXT PRIMARY KEY, kind TEXT NOT NULL, name TEXT NOT NULL, token_hash TEXT NOT NULL,
  created_at INTEGER NOT NULL, last_seen_at INTEGER, revoked_at INTEGER);
CREATE TABLE IF NOT EXISTS pairing_codes (
  code_hash TEXT PRIMARY KEY, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL, used_at INTEGER, created_by TEXT);
CREATE TABLE IF NOT EXISTS machines (id TEXT PRIMARY KEY, last_seen INTEGER NOT NULL, daemon_version TEXT, sessions TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS events (id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, data TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_at ON events(at);
CREATE TABLE IF NOT EXISTS notifications (id TEXT PRIMARY KEY, at INTEGER NOT NULL, read INTEGER NOT NULL DEFAULT 0, data TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS notifications_at ON notifications(at);
CREATE TABLE IF NOT EXISTS plugins (id TEXT PRIMARY KEY, enabled INTEGER NOT NULL, machines TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS plugin_settings (plugin TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (plugin, key));
CREATE TABLE IF NOT EXISTS plugin_shared (plugin TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (plugin, key));
CREATE TABLE IF NOT EXISTS push_subscriptions (
  endpoint TEXT PRIMARY KEY, device_id TEXT NOT NULL, p256dh TEXT NOT NULL, auth TEXT NOT NULL, kinds TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS push_subscriptions_device ON push_subscriptions(device_id);
CREATE TABLE IF NOT EXISTS token_days (machine TEXT NOT NULL, day TEXT NOT NULL, tokens INTEGER NOT NULL, PRIMARY KEY (machine, day));
CREATE TABLE IF NOT EXISTS worktree_names (machine TEXT NOT NULL, path TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (machine, path));
`

// schema7 runs in the transaction that also records it in migrations (Laravel Go's db/migrate.go), so its ctx reaches
// that transaction through db.Unprepared and db.SelectOne. PRAGMA user_version is part of the transaction on SQLite,
// so it rolls back with the rest if anything fails.
func schema7(ctx context.Context) error {
	if _, err := db.Unprepared(ctx, schema7SQL); err != nil {
		return err
	}
	version, err := db.SelectOne[int64](ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if version < 7 {
		_, err = db.Unprepared(ctx, "PRAGMA user_version = 7")
	}
	return err
}

// eventsEvent gives events the name of each event as a column, with an index on it and the time, so that the records
// of operations (Gasho:...) are read without reading every event. The column is worked out from data rather than
// stored, so that the rows an earlier gasho-hub writes (one gone back to after an update) have it too.
func eventsEvent(ctx context.Context) error {
	if _, err := db.Unprepared(ctx, `
ALTER TABLE events ADD COLUMN event TEXT GENERATED ALWAYS AS (json_extract(data, '$.event')) VIRTUAL;
CREATE INDEX events_event ON events(event, at);
`); err != nil {
		return err
	}
	version, err := db.SelectOne[int64](ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if version < 8 {
		_, err = db.Unprepared(ctx, "PRAGMA user_version = 8")
	}
	return err
}

// worktreeHeadings adds the headings of 「手で決めた状態」 and the heading each worktree was put in (package headings,
// 4rtofl/Gasho.Epic#221), and moves there what the plugin Worktree Status kept in its shared values (plugin_shared), with
// the headings' ids: its defaults (進行中, レビュー待ち) when it kept none. While no browser has changed them here,
// what the plugin writes later is moved again (package relay), so that a screen that still runs it loses nothing.
func worktreeHeadings(ctx context.Context) error {
	if _, err := db.Unprepared(ctx, `
CREATE TABLE headings (id TEXT PRIMARY KEY, title TEXT NOT NULL, position INTEGER NOT NULL);
CREATE TABLE worktree_headings (machine TEXT NOT NULL, path TEXT NOT NULL, heading TEXT NOT NULL, PRIMARY KEY (machine, path));
CREATE INDEX worktree_headings_heading ON worktree_headings(heading);
`); err != nil {
		return err
	}
	if err := headings.FromPlugin(ctx); err != nil {
		return err
	}
	version, err := db.SelectOne[int64](ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if version < 9 {
		_, err = db.Unprepared(ctx, "PRAGMA user_version = 9")
	}
	return err
}

// betaFeatures adds the On/Off the person chose for each Beta feature (package beta, 4rtofl/Gasho.Epic#262): one row by
// feature's id, choice 1 (On) or 0 (Off); a feature with no row follows its default. Rows of ids the list does not
// have are never removed: another version of the Gasho server may have them. The Gasho server no longer reads or
// writes the table (4rtofl/Gasho.Hub#333, docs/compatibility.md); it stays, as a migration is not undone.
func betaFeatures(ctx context.Context) error {
	if _, err := db.Unprepared(ctx, "CREATE TABLE beta_features (id TEXT PRIMARY KEY, choice INTEGER NOT NULL);"); err != nil {
		return err
	}
	version, err := db.SelectOne[int64](ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if version < 10 {
		_, err = db.Unprepared(ctx, "PRAGMA user_version = 10")
	}
	return err
}

// sidebarItems adds the arrangement of the sidebar's items (package sidebaritems, 4rtofl/Gasho.Epic#768): one row by
// id of each list (order, hidden), with its position in the list. With no row, the screens show their default order.
func sidebarItems(ctx context.Context) error {
	if _, err := db.Unprepared(ctx, "CREATE TABLE sidebar_items (list TEXT NOT NULL, position INTEGER NOT NULL, id TEXT NOT NULL, PRIMARY KEY (list, id));"); err != nil {
		return err
	}
	version, err := db.SelectOne[int64](ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if version < 11 {
		_, err = db.Unprepared(ctx, "PRAGMA user_version = 11")
	}
	return err
}

// senjuPolicies adds what each Senju lets sessions do without asking (the Beta feature senju, docs/senju.md): one row by
// device, policy off, ask, view or operate. A Senju with no row is "ask". Its row goes when its device is revoked.
func senjuPolicies(ctx context.Context) error {
	if _, err := db.Unprepared(ctx, "CREATE TABLE senju_policies (device_id TEXT PRIMARY KEY, policy TEXT NOT NULL);"); err != nil {
		return err
	}
	version, err := db.SelectOne[int64](ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if version < 12 {
		_, err = db.Unprepared(ctx, "PRAGMA user_version = 12")
	}
	return err
}

// pairingCodesKind adds the kind of device a pairing code registers (4rtofl/Gasho.Hub#353): browser, machine or senju.
// A code with none registers any: those issued before, those an earlier gasho-hub issues, and those asked for with no
// kind (docs/compatibility.md).
func pairingCodesKind(ctx context.Context) error {
	if _, err := db.Unprepared(ctx, "ALTER TABLE pairing_codes ADD COLUMN kind TEXT;"); err != nil {
		return err
	}
	version, err := db.SelectOne[int64](ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if version < 13 {
		_, err = db.Unprepared(ctx, "PRAGMA user_version = 13")
	}
	return err
}

// deviceHosts adds the machine each working server and each Senju runs on, as it last told (MachineHost as JSON;
// 4rtofl/Gasho.Hub#470): one row by device. A device with no row told none. Its row goes when it is revoked.
func deviceHosts(ctx context.Context) error {
	if _, err := db.Unprepared(ctx, "CREATE TABLE device_hosts (device_id TEXT PRIMARY KEY, host TEXT NOT NULL);"); err != nil {
		return err
	}
	version, err := db.SelectOne[int64](ctx, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if version < 14 {
		_, err = db.Unprepared(ctx, "PRAGMA user_version = 14")
	}
	return err
}
