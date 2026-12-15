// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package store is what gasho-hub remembers across restarts, in hub.db, as go/internal/store: the same rows and the same
// queries, so that the Go, the Rust and the TypeScript gasho-hub read what this one wrote. The schema itself is the
// migrations'. Each function works on the database ctx (hub.db, or the transaction it runs in).
//
// Devices, pairing codes and meta are here; what the relay keeps (machines, events, notifications, token days,
// worktree names) is in Relay.cs. Web Push subscriptions and plugins are not here yet.

namespace Gasho.Hub.Store;

using Gasho.Hub.Auth;
using Gasho.Hub.Db;
using static Gasho.Hub.Db.db;

public static partial class store
{
    /// <summary>A device's kind: Go's typed string store.Kind.</summary>
    public readonly record struct Kind(string Value)
    {
        public override string ToString() => Value;
    }

    // Go's store.Browser, store.Machine.
    public static readonly Kind Browser = new("browser");
    public static readonly Kind Machine = new("machine");

    /// <summary>gasho-senju, which shows a machine's screens to sessions (the Beta feature senju, docs/senju.md).
    /// </summary>
    public static readonly Kind Senju = new("senju");

    /// <summary>Reads a kind; null for any other.</summary>
    public static Kind? ParseKind(string s) => s switch
    {
        "browser" => Browser,
        "machine" => Machine,
        "senju" => Senju,
        _ => null,
    };

    /// <summary>A registered browser, working server or Senju.</summary>
    public record struct Device
    {
        public string ID { get; set; }

        public Kind Kind { get; set; }

        public string Name { get; set; }

        public long CreatedAt { get; set; }

        public long? LastSeenAt { get; set; }

        public long? RevokedAt { get; set; }
    }

    const string deviceColumns = "SELECT id, kind, name, token_hash, created_at, last_seen_at, revoked_at FROM devices";

    readonly record struct deviceRow(string ID, string Kind, string Name, string TokenHash, long CreatedAt, long? LastSeenAt, long? RevokedAt)
    {
        public static deviceRow Read(Row r) => new(r.Str("id"), r.Str("kind"), r.Str("name"), r.Str("token_hash"), r.Long("created_at"), r.LongOrNull("last_seen_at"), r.LongOrNull("revoked_at"));

        public Device device() => new()
        {
            ID = ID,
            // A kind no gasho-hub writes is read as a browser's, which no daemon can then use.
            Kind = ParseKind(Kind) ?? Browser,
            Name = Name,
            CreatedAt = CreatedAt,
            LastSeenAt = LastSeenAt,
            RevokedAt = RevokedAt,
        };
    }

    /// <summary>Registers a device; the token is given once and only its hash is kept.</summary>
    public static (Device Device, string Token) CreateDevice(DB ctx, Kind kind, string name, long now)
    {
        string id = Guid.NewGuid().ToString();
        string token = auth.NewToken();
        Exec(ctx, "INSERT INTO devices (id, kind, name, token_hash, created_at) VALUES (?, ?, ?, ?, ?)",
            id, kind.Value, name, auth.HashSecret(token), now);
        return (new Device { ID = id, Kind = kind, Name = name, CreatedAt = now }, token);
    }

    /// <summary>The device, if the token is its own, it was not revoked, and it is of the kind.</summary>
    public static Device? VerifyDevice(DB ctx, string id, string token, Kind kind)
    {
        var rows = Select(ctx, deviceColumns + " WHERE id = ?", deviceRow.Read, id);
        if (rows.Count == 0)
        {
            return null;
        }
        var r = rows[0];
        if (r.RevokedAt is not null || r.Kind != kind.Value || !auth.SameHash(r.TokenHash, auth.HashSecret(token)))
        {
            return null;
        }
        return r.device();
    }

    /// <summary>Keeps when a device was last seen.</summary>
    public static void TouchDevice(DB ctx, string id, long now) =>
        Exec(ctx, "UPDATE devices SET last_seen_at = ? WHERE id = ?", now, id);

    /// <summary>A pairing code just issued, and until when it may be used.</summary>
    public record struct PairingCode(string Code, long ExpiresAt);

    /// <summary>Issues a pairing code.</summary>
    public static PairingCode CreatePairingCode(DB ctx, string createdBy, long now)
    {
        string code = auth.NewPairingCode();
        long expires = now + (long)auth.PairingCodeTTL.TotalMilliseconds;
        Exec(ctx, "INSERT INTO pairing_codes (code_hash, created_at, expires_at, created_by) VALUES (?, ?, ?, ?)",
            auth.HashSecret(code), now, expires, createdBy);
        return new PairingCode(code, expires);
    }

    /// <summary>Marks the code used: true only for the first use of a code not expired.</summary>
    public static bool ConsumePairingCode(DB ctx, string input, long now) =>
        Exec(ctx, "UPDATE pairing_codes SET used_at = ? WHERE code_hash = ? AND used_at IS NULL AND expires_at > ?",
            now, auth.HashSecret(auth.NormalizeCode(input)), now) == 1;

    /// <summary>A value of meta; null when it is not there.</summary>
    public static string? GetMeta(DB ctx, string key)
    {
        var values = Select<string>(ctx, "SELECT value FROM meta WHERE key = ?", key);
        return values.Count == 0 ? null : values[0];
    }

    /// <summary>Keeps a value of meta.</summary>
    public static void SetMeta(DB ctx, string key, string value) =>
        Exec(ctx, "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value);

    /// <summary>A device, revoked or not; null when there is none.</summary>
    public static Device? GetDevice(DB ctx, string id)
    {
        var rows = Select(ctx, deviceColumns + " WHERE id = ?", deviceRow.Read, id);
        return rows.Count == 0 ? null : rows[0].device();
    }

    /// <summary>Of ids, those revoked (or gone) since; null for none, as Go's nil slice.</summary>
    public static List<string>? RevokedSince(DB ctx, IEnumerable<string> ids)
    {
        List<string>? output = null;
        foreach (var id in ids)
        {
            var rows = Select<long?>(ctx, "SELECT revoked_at FROM devices WHERE id = ?", id);
            if (rows.Count == 0 || rows[0] is not null)
            {
                (output ??= []).Add(id);
            }
        }
        return output;
    }

    /// <summary>Revokes a device and forgets what was kept for it; false when there is no such device not revoked yet.
    /// </summary>
    public static bool RevokeDevice(DB ctx, string id, long now)
    {
        if (Exec(ctx, "UPDATE devices SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL", now, id) == 0)
        {
            return false;
        }
        foreach (var q in (string[])[
            "DELETE FROM machines WHERE id = ?",
            "DELETE FROM token_days WHERE machine = ?",
            "DELETE FROM worktree_names WHERE machine = ?",
            "DELETE FROM worktree_headings WHERE machine = ?",
            "DELETE FROM push_subscriptions WHERE device_id = ?",
            "DELETE FROM senju_policies WHERE device_id = ?",
        ])
        {
            Exec(ctx, q, id);
        }
        return true;
    }

    /// <summary>Renames a device not revoked; false when there is none.</summary>
    public static bool RenameDevice(DB ctx, string id, string name) =>
        Exec(ctx, "UPDATE devices SET name = ? WHERE id = ? AND revoked_at IS NULL", name, id) > 0;

    /// <summary>The devices not revoked, oldest first.</summary>
    public static List<Device> ListDevices(DB ctx) =>
        [.. Select(ctx, deviceColumns + " WHERE revoked_at IS NULL ORDER BY created_at", deviceRow.Read).Select(r => r.device())];
}
