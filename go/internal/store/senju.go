// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package store

import (
	"context"
	"database/sql"

	"go.laravel.com/db"
)

// DefaultSenjuPolicy is what a Senju lets sessions do without asking until it is set: every level is asked for.
const DefaultSenjuPolicy = "ask"

// SenjuDevice is a registered Senju, with its policy (docs/senju.md).
type SenjuDevice struct {
	ID         string
	Name       string
	LastSeenAt *int64
	Policy     string
	// Host is the machine it runs on, as it last told (SetDeviceHost); nil when it told none.
	Host map[string]any
}

type senjuRow struct {
	ID         string         `db:"id"`
	Name       string         `db:"name"`
	LastSeenAt sql.NullInt64  `db:"last_seen_at"`
	Policy     sql.NullString `db:"policy"`
	Host       sql.NullString `db:"host"`
}

// ListSenjus is the Senjus not revoked, oldest first, each with its policy (DefaultSenjuPolicy when none was set).
func ListSenjus(ctx context.Context) ([]SenjuDevice, error) {
	rows, err := db.Select[senjuRow](ctx, `SELECT d.id AS id, d.name AS name, d.last_seen_at AS last_seen_at, p.policy AS policy, h.host AS host
FROM devices d LEFT JOIN senju_policies p ON p.device_id = d.id LEFT JOIN device_hosts h ON h.device_id = d.id
WHERE d.kind = ? AND d.revoked_at IS NULL ORDER BY d.created_at`, string(Senju))
	if err != nil {
		return nil, err
	}
	out := make([]SenjuDevice, len(rows))
	for i, r := range rows {
		out[i] = SenjuDevice{ID: r.ID, Name: r.Name, Policy: DefaultSenjuPolicy}
		if r.LastSeenAt.Valid {
			out[i].LastSeenAt = &r.LastSeenAt.Int64
		}
		if r.Policy.Valid {
			out[i].Policy = r.Policy.String
		}
		if r.Host.Valid {
			out[i].Host, _ = parseJSON(r.Host.String).(map[string]any)
		}
	}
	return out, nil
}

// SetSenjuPolicy keeps a Senju's policy.
func SetSenjuPolicy(ctx context.Context, id, policy string) error {
	_, err := db.Exec(ctx, "INSERT INTO senju_policies (device_id, policy) VALUES (?, ?) ON CONFLICT(device_id) DO UPDATE SET policy = excluded.policy", id, policy)
	return err
}
