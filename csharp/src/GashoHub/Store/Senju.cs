// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The Senjus and their policies (the Beta feature senju, docs/senju.md), as go/internal/store/senju.go.

namespace Gasho.Hub.Store;

using Gasho.Hub.Db;
using static Gasho.Hub.Db.db;

public static partial class store
{
    /// <summary>What a Senju lets sessions do without asking until it is set: every level is asked for.</summary>
    public const string DefaultSenjuPolicy = "ask";

    /// <summary>A registered Senju, with its policy (docs/senju.md).</summary>
    public record struct SenjuDevice
    {
        public string ID { get; set; }

        public string Name { get; set; }

        public long? LastSeenAt { get; set; }

        public string Policy { get; set; }
    }

    /// <summary>The Senjus not revoked, oldest first, each with its policy (DefaultSenjuPolicy when none was set).
    /// </summary>
    public static List<SenjuDevice> ListSenjus(DB ctx) =>
        Select(ctx, """
            SELECT d.id AS id, d.name AS name, d.last_seen_at AS last_seen_at, p.policy AS policy
            FROM devices d LEFT JOIN senju_policies p ON p.device_id = d.id
            WHERE d.kind = ? AND d.revoked_at IS NULL ORDER BY d.created_at
            """, static r => new SenjuDevice
        {
            ID = r.Str("id"),
            Name = r.Str("name"),
            LastSeenAt = r.LongOrNull("last_seen_at"),
            Policy = r.StrOrNull("policy") ?? DefaultSenjuPolicy,
        }, Senju.Value);

    /// <summary>Keeps a Senju's policy.</summary>
    public static void SetSenjuPolicy(DB ctx, string id, string policy) =>
        Exec(ctx, "INSERT INTO senju_policies (device_id, policy) VALUES (?, ?) ON CONFLICT(device_id) DO UPDATE SET policy = excluded.policy", id, policy);
}
