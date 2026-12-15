// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package migrations holds the migrations of hub.db (go/internal/migrations), as db.Migrator runs them (in name order,
// each recorded in the migrations table in the same transaction), with the same names, so that the Go gasho-hub and
// this one each take the file the other migrated.
//
// The first is the tables of schema 7 of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57, apps/hub/src/store.ts),
// made only where they are not there yet, so that an existing hub.db is opened as it is (Gasho.Hub#4, plan A).
// user_version is raised to 7 and never lowered: below 2, the TypeScript gasho-hub would drop the machines, the events
// and the notifications.
//
// Those after it only add (Gasho.Hub#4, "版の決まり"): each raises user_version, and an earlier gasho-hub, the
// TypeScript one included, still opens the file.

namespace Gasho.Hub.Migrations;

using Gasho.Hub.Db;
using Gasho.Hub.Headings;
using static Gasho.Hub.Db.db;

public static class migrations
{
    /// <summary>The migrations, as db.Migrator takes them.</summary>
    public static readonly IReadOnlyList<Migration> All =
    [
        new("0001_01_01_000000_gasho_schema_7", schema7),
        new("2026_12_08_000000_events_event", eventsEvent),
        new("2026_12_08_120000_worktree_headings", worktreeHeadings),
        new("2026_12_09_000000_beta_features", betaFeatures),
        new("2026_12_15_000000_sidebar_items", sidebarItems),
        new("2026_12_15_120000_senju_policies", senjuPolicies),
    ];

    const string schema7SQL = """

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

        """;

    /// <summary>Raises user_version to version, never lowering it. PRAGMA user_version is part of the transaction on
    /// SQLite, so it rolls back with the rest of the migration if anything fails.</summary>
    static void raiseUserVersion(DB ctx, long version)
    {
        if (SelectOne<long>(ctx, "PRAGMA user_version") < version)
        {
            Unprepared(ctx, $"PRAGMA user_version = {version}");
        }
    }

    /// <summary>Runs in the transaction that also records it in migrations.</summary>
    static void schema7(DB ctx)
    {
        Unprepared(ctx, schema7SQL);
        raiseUserVersion(ctx, 7);
    }

    /// <summary>Gives events the name of each event as a column, with an index on it and the time, so that the records
    /// of operations (Gasho:...) are read without reading every event. The column is worked out from data rather than
    /// stored, so that the rows an earlier gasho-hub writes (one gone back to after an update) have it too.</summary>
    static void eventsEvent(DB ctx)
    {
        Unprepared(ctx, """

            ALTER TABLE events ADD COLUMN event TEXT GENERATED ALWAYS AS (json_extract(data, '$.event')) VIRTUAL;
            CREATE INDEX events_event ON events(event, at);

            """);
        raiseUserVersion(ctx, 8);
    }

    /// <summary>Adds the headings of 「手で決めた状態」 and the heading each worktree was put in (package headings,
    /// 4rtofl/Gasho.Epic#221), and moves there what the plugin Worktree Status kept in its shared values (plugin_shared),
    /// with the headings' ids: its defaults (進行中, レビュー待ち) when it kept none.</summary>
    static void worktreeHeadings(DB ctx)
    {
        Unprepared(ctx, """

            CREATE TABLE headings (id TEXT PRIMARY KEY, title TEXT NOT NULL, position INTEGER NOT NULL);
            CREATE TABLE worktree_headings (machine TEXT NOT NULL, path TEXT NOT NULL, heading TEXT NOT NULL, PRIMARY KEY (machine, path));
            CREATE INDEX worktree_headings_heading ON worktree_headings(heading);

            """);
        headings.FromPlugin(ctx);
        raiseUserVersion(ctx, 9);
    }

    /// <summary>Adds the On/Off the person chose for each Beta feature (package beta, 4rtofl/Gasho.Epic#262): one row by
    /// feature's id, choice 1 (On) or 0 (Off); a feature with no row follows its default. Rows of ids the list does not
    /// have are never removed: another version of the Gasho server may have them.</summary>
    static void betaFeatures(DB ctx)
    {
        Unprepared(ctx, "CREATE TABLE beta_features (id TEXT PRIMARY KEY, choice INTEGER NOT NULL);");
        raiseUserVersion(ctx, 10);
    }

    /// <summary>Adds the arrangement of the sidebar's items (package sidebaritems, 4rtofl/Gasho.Epic#768): one row by id
    /// of each list (order, hidden), with its position in the list. With no row, the screens show their default order.
    /// </summary>
    static void sidebarItems(DB ctx)
    {
        Unprepared(ctx, "CREATE TABLE sidebar_items (list TEXT NOT NULL, position INTEGER NOT NULL, id TEXT NOT NULL, PRIMARY KEY (list, id));");
        raiseUserVersion(ctx, 11);
    }

    /// <summary>Adds what each Senju lets sessions do without asking (the Beta feature senju, docs/senju.md): one row by
    /// device, policy off, ask, view or operate. A Senju with no row is "ask". The same migration as the Go gasho-hub's,
    /// so that either opens what the other migrated; this gasho-hub does not take Senjus yet (4rtofl/Gasho.Epic#788).
    /// </summary>
    static void senjuPolicies(DB ctx)
    {
        Unprepared(ctx, "CREATE TABLE senju_policies (device_id TEXT PRIMARY KEY, policy TEXT NOT NULL);");
        raiseUserVersion(ctx, 12);
    }
}
