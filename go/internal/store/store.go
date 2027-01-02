// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package store is what gasho-hub remembers across restarts, in hub.db: the reads and writes of store.ts of the
// TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57) and src/store.rs of the Rust one, with the same rows, so that
// either reads what the other wrote. The schema itself is the migrations'. Each function works on the database of ctx
// (the application's, through Laravel Go's db package).
//
// Devices, pairing codes and meta are here; what the relay keeps (machines, events, notifications, token days,
// worktree names) is in relay.go. Web Push subscriptions and plugins are not here yet.
package store

import (
	"context"
	"database/sql"

	"github.com/google/uuid"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
)

// Kind is a device's kind.
type Kind string

const (
	Browser Kind = "browser"
	Machine Kind = "machine"
	// Senju is gasho-senju, which shows a machine's screens to sessions (the Beta feature senju, docs/senju.md).
	Senju Kind = "senju"
)

// ParseKind reads a kind; false for any other.
func ParseKind(s string) (Kind, bool) {
	switch Kind(s) {
	case Browser, Machine, Senju:
		return Kind(s), true
	}
	return "", false
}

// Device is a registered browser, working server or Senju.
type Device struct {
	ID         string
	Kind       Kind
	Name       string
	CreatedAt  int64
	LastSeenAt *int64
	RevokedAt  *int64
}

type deviceRow struct {
	ID         string        `db:"id"`
	Kind       string        `db:"kind"`
	Name       string        `db:"name"`
	TokenHash  string        `db:"token_hash"`
	CreatedAt  int64         `db:"created_at"`
	LastSeenAt sql.NullInt64 `db:"last_seen_at"`
	RevokedAt  sql.NullInt64 `db:"revoked_at"`
}

func (r deviceRow) device() Device {
	d := Device{ID: r.ID, Kind: Kind(r.Kind), Name: r.Name, CreatedAt: r.CreatedAt}
	// A kind no gasho-hub writes is read as a browser's, which no daemon can then use.
	if _, ok := ParseKind(r.Kind); !ok {
		d.Kind = Browser
	}
	if r.LastSeenAt.Valid {
		d.LastSeenAt = &r.LastSeenAt.Int64
	}
	if r.RevokedAt.Valid {
		d.RevokedAt = &r.RevokedAt.Int64
	}
	return d
}

// CreateDevice registers a device; the token is given once and only its hash is kept.
func CreateDevice(ctx context.Context, kind Kind, name string, now int64) (Device, string, error) {
	id := uuid.NewString()
	token := auth.NewToken()
	_, err := db.Exec(ctx, "INSERT INTO devices (id, kind, name, token_hash, created_at) VALUES (?, ?, ?, ?, ?)",
		id, string(kind), name, auth.HashSecret(token), now)
	return Device{ID: id, Kind: kind, Name: name, CreatedAt: now}, token, err
}

// VerifyDevice is the device, if the token is its own, it was not revoked, and it is of the kind.
func VerifyDevice(ctx context.Context, id, token string, kind Kind) (*Device, error) {
	rows, err := db.Select[deviceRow](ctx, "SELECT id, kind, name, token_hash, created_at, last_seen_at, revoked_at FROM devices WHERE id = ?", id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	r := rows[0]
	if r.RevokedAt.Valid || r.Kind != string(kind) || !auth.SameHash(r.TokenHash, auth.HashSecret(token)) {
		return nil, nil
	}
	d := r.device()
	return &d, nil
}

// TouchDevice keeps when a device was last seen.
func TouchDevice(ctx context.Context, id string, now int64) error {
	_, err := db.Exec(ctx, "UPDATE devices SET last_seen_at = ? WHERE id = ?", now, id)
	return err
}

// PairingCode is a pairing code just issued, and until when it may be used.
type PairingCode struct {
	Code      string
	ExpiresAt int64
}

// ByDevice is who issued a pairing code (createdBy), for a device.
func ByDevice(id string) string { return "device:" + id }

// CreatePairingCode issues a pairing code that registers a device of the kind, or of any when kind is "".
func CreatePairingCode(ctx context.Context, kind Kind, createdBy string, now int64) (PairingCode, error) {
	code := auth.NewPairingCode()
	expires := now + auth.PairingCodeTTL.Milliseconds()
	_, err := db.Exec(ctx, "INSERT INTO pairing_codes (code_hash, created_at, expires_at, created_by, kind) VALUES (?, ?, ?, ?, ?)",
		auth.HashSecret(code), now, expires, createdBy, sql.NullString{String: string(kind), Valid: kind != ""})
	return PairingCode{code, expires}, err
}

// ConsumePairingCode marks the code used to register a device of the kind: true only for the first use of a code not
// expired, and issued for that kind or for any. A code of another kind is left as it was.
func ConsumePairingCode(ctx context.Context, input string, kind Kind, now int64) (bool, error) {
	res, err := db.Exec(ctx, "UPDATE pairing_codes SET used_at = ? WHERE code_hash = ? AND used_at IS NULL AND expires_at > ? AND (kind IS NULL OR kind = ?)",
		now, auth.HashSecret(auth.NormalizeCode(input)), now, string(kind))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// GetMeta is a value of meta, if it is there.
func GetMeta(ctx context.Context, key string) (string, bool, error) {
	values, err := db.Select[string](ctx, "SELECT value FROM meta WHERE key = ?", key)
	if err != nil || len(values) == 0 {
		return "", false, err
	}
	return values[0], true, nil
}

// SetMeta keeps a value of meta.
func SetMeta(ctx context.Context, key, value string) error {
	_, err := db.Exec(ctx, "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

// GetDevice is a device, revoked or not; nil when there is none.
func GetDevice(ctx context.Context, id string) (*Device, error) {
	rows, err := db.Select[deviceRow](ctx, "SELECT id, kind, name, token_hash, created_at, last_seen_at, revoked_at FROM devices WHERE id = ?", id)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	d := rows[0].device()
	return &d, nil
}

// RevokedSince is, of ids, those revoked (or gone) since.
func RevokedSince(ctx context.Context, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		rows, err := db.Select[sql.NullInt64](ctx, "SELECT revoked_at FROM devices WHERE id = ?", id)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 || rows[0].Valid {
			out = append(out, id)
		}
	}
	return out, nil
}

// RevokeDevice revokes a device and forgets what was kept for it, the pairing codes it issued that are not used yet
// included, all of it or nothing; false when there is no such device not revoked yet.
func RevokeDevice(ctx context.Context, id string, now int64) (bool, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (bool, error) {
		res, err := db.Exec(ctx, "UPDATE devices SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL", now, id)
		if err != nil {
			return false, err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return false, err
		}
		if _, err := db.Exec(ctx, "DELETE FROM pairing_codes WHERE created_by = ? AND used_at IS NULL", ByDevice(id)); err != nil {
			return false, err
		}
		for _, q := range []string{
			"DELETE FROM machines WHERE id = ?",
			"DELETE FROM token_days WHERE machine = ?",
			"DELETE FROM worktree_names WHERE machine = ?",
			"DELETE FROM worktree_headings WHERE machine = ?",
			"DELETE FROM push_subscriptions WHERE device_id = ?",
			"DELETE FROM senju_policies WHERE device_id = ?",
			"DELETE FROM device_hosts WHERE device_id = ?",
		} {
			if _, err := db.Exec(ctx, q, id); err != nil {
				return false, err
			}
		}
		return true, nil
	})
}

// RenameDevice renames a device not revoked; false when there is none.
func RenameDevice(ctx context.Context, id, name string) (bool, error) {
	res, err := db.Exec(ctx, "UPDATE devices SET name = ? WHERE id = ? AND revoked_at IS NULL", name, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ListDevices is the devices not revoked, oldest first.
func ListDevices(ctx context.Context) ([]Device, error) {
	rows, err := db.Select[deviceRow](ctx, "SELECT id, kind, name, token_hash, created_at, last_seen_at, revoked_at FROM devices WHERE revoked_at IS NULL ORDER BY created_at")
	if err != nil {
		return nil, err
	}
	out := make([]Device, len(rows))
	for i, r := range rows {
		out[i] = r.device()
	}
	return out, nil
}
