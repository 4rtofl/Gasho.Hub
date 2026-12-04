// Package store is what gasho-hub remembers across restarts, in hub.db: the reads and writes of store.ts of the
// TypeScript gasho-hub (4rtofl/Gasho 3cbef57) and src/store.rs of the Rust one, with the same rows, so that either
// reads what the other wrote. The schema itself is the migrations'. Each function works on the database of ctx (the
// application's, through Laravel Go's db package).
//
// Only what the relay and registering devices need so far (Gasho.Hub#13, to measure it): devices, pairing codes,
// machines, events, and the notifications a snapshot shows.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strconv"

	"github.com/google/uuid"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
)

// Kind is a device's kind.
type Kind string

const (
	Browser Kind = "browser"
	Machine Kind = "machine"
)

// ParseKind reads a kind; false for any other.
func ParseKind(s string) (Kind, bool) {
	switch Kind(s) {
	case Browser, Machine:
		return Kind(s), true
	}
	return "", false
}

// Device is a registered browser or working server.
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

// CreatePairingCode issues a pairing code.
func CreatePairingCode(ctx context.Context, createdBy string, now int64) (PairingCode, error) {
	code := auth.NewPairingCode()
	expires := now + auth.PairingCodeTTL.Milliseconds()
	_, err := db.Exec(ctx, "INSERT INTO pairing_codes (code_hash, created_at, expires_at, created_by) VALUES (?, ?, ?, ?)",
		auth.HashSecret(code), now, expires, createdBy)
	return PairingCode{code, expires}, err
}

// ConsumePairingCode marks the code used: true only for the first use of a code not expired.
func ConsumePairingCode(ctx context.Context, input string, now int64) (bool, error) {
	res, err := db.Exec(ctx, "UPDATE pairing_codes SET used_at = ? WHERE code_hash = ? AND used_at IS NULL AND expires_at > ?",
		now, auth.HashSecret(auth.NormalizeCode(input)), now)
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

// MachineState is a working server as the relay knows it and browsers see it (MachineState of the protocol).
type MachineState struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Connected     bool            `json:"connected"`
	LastSeen      int64           `json:"lastSeen"`
	DaemonVersion *string         `json:"daemonVersion,omitempty"`
	Sessions      json.RawMessage `json:"sessions"`
	WorktreeNames json.RawMessage `json:"worktreeNames,omitempty"`
}

// SaveMachine keeps a working server as last seen (its sessions as JSON).
func SaveMachine(ctx context.Context, m *MachineState) error {
	sessions := m.Sessions
	if len(sessions) == 0 {
		sessions = json.RawMessage("[]")
	}
	_, err := db.Exec(ctx, `INSERT INTO machines (id, last_seen, daemon_version, sessions) VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET last_seen = excluded.last_seen,
		  daemon_version = excluded.daemon_version, sessions = excluded.sessions`,
		m.ID, m.LastSeen, m.DaemonVersion, string(sessions))
	return err
}

// LoadMachines is the registered working servers as last seen, all disconnected, by name.
func LoadMachines(ctx context.Context) ([]*MachineState, error) {
	rows, err := db.Select[struct {
		ID            string         `db:"id"`
		Name          string         `db:"name"`
		LastSeen      sql.NullInt64  `db:"last_seen"`
		DaemonVersion sql.NullString `db:"daemon_version"`
		Sessions      sql.NullString `db:"sessions"`
	}](ctx, `SELECT d.id, d.name, m.last_seen, m.daemon_version, m.sessions
		FROM devices d LEFT JOIN machines m ON m.id = d.id
		WHERE d.kind = 'machine' AND d.revoked_at IS NULL ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	var out []*MachineState
	for _, r := range rows {
		m := &MachineState{ID: r.ID, Name: r.Name, LastSeen: r.LastSeen.Int64, Sessions: json.RawMessage("[]")}
		if r.DaemonVersion.Valid {
			v := r.DaemonVersion.String
			m.DaemonVersion = &v
		}
		if r.Sessions.Valid {
			m.Sessions = parseJSON(r.Sessions.String)
		}
		if m.WorktreeNames, err = worktreeNames(ctx, r.ID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// worktreeNames is the names given to a working server's worktrees, by folder; nil when none is named.
func worktreeNames(ctx context.Context, machine string) (json.RawMessage, error) {
	rows, err := db.Select[struct {
		Path string `db:"path"`
		Name string `db:"name"`
	}](ctx, "SELECT path, name FROM worktree_names WHERE machine = ? ORDER BY path", machine)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		names[r.Path] = r.Name
	}
	return json.Marshal(names)
}

// AddEvent keeps a hook event; at is its time, a number as JavaScript keeps it.
func AddEvent(ctx context.Context, at float64, data []byte) error {
	var bound any = at
	// A whole number as an integer, else as a float.
	if at == math.Trunc(at) && math.Abs(at) < 9e15 {
		bound = int64(at)
	}
	_, err := db.Exec(ctx, "INSERT INTO events (at, data) VALUES (?, ?)", bound, string(data))
	return err
}

// RecentEvents is the latest events, oldest first.
func RecentEvents(ctx context.Context, limit int) ([]json.RawMessage, error) {
	rows, err := db.Select[string](ctx, "SELECT data FROM events ORDER BY at DESC, id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, len(rows))
	for i, r := range rows {
		out[len(rows)-1-i] = parseJSON(r)
	}
	return out, nil
}

// RecentNotifications is the latest notifications, newest first, each with whether it was read.
func RecentNotifications(ctx context.Context, limit int) ([]json.RawMessage, error) {
	rows, err := db.Select[struct {
		Data string `db:"data"`
		Read int64  `db:"read"`
	}](ctx, "SELECT data, read FROM notifications ORDER BY at DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, 0, len(rows))
	for _, r := range rows {
		var n map[string]json.RawMessage
		if err := json.Unmarshal([]byte(r.Data), &n); err != nil || n == nil {
			out = append(out, parseJSON(r.Data))
			continue
		}
		n["read"] = json.RawMessage(strconv.FormatBool(r.Read == 1))
		b, _ := json.Marshal(n)
		out = append(out, b)
	}
	return out, nil
}

// parseJSON is the text as JSON, or null when it is not.
func parseJSON(text string) json.RawMessage {
	if !json.Valid([]byte(text)) {
		return json.RawMessage("null")
	}
	return json.RawMessage(text)
}
