// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package store

// What the relay keeps: working servers as last seen, events (hook events, but those of tools, and the records of
// operations), notifications, the tokens of each day, and the names given to worktrees. JSON values are as JavaScript
// has them (decoded into any: map[string]any, []any, float64, string, bool, nil), and are kept as JSON.stringify writes
// them.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"time"

	"go.laravel.com/db"
)

const (
	eventTTLMs        = 7 * 24 * 3_600_000
	notificationTTLMs = 30 * 24 * 3_600_000
)

// Prune forgets old events and notifications, and codes expired a day ago.
func Prune(ctx context.Context, now int64) error {
	for _, q := range []struct {
		sql    string
		before int64
	}{
		{"DELETE FROM events WHERE at < ?", now - eventTTLMs},
		{"DELETE FROM notifications WHERE at < ?", now - notificationTTLMs},
		{"DELETE FROM pairing_codes WHERE expires_at < ?", now - 24*3_600_000},
	} {
		if _, err := db.Exec(ctx, q.sql, q.before); err != nil {
			return err
		}
	}
	return nil
}

// toJSON is JSON.stringify(v): no escaping of <, > and &.
func toJSON(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return "null"
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

// parseJSON is the text as JSON, or null when it is not.
func parseJSON(text string) any {
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return nil
	}
	return v
}

// bindNumber is a number as JavaScript keeps it in SQLite: a whole number as an integer, else as a float; 0 for what
// is not a number.
func bindNumber(v any) any {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return int64(0)
	}
	if f == math.Trunc(f) && math.Abs(f) < 9e15 {
		return int64(f)
	}
	return f
}

// integer is a whole number of a JSON value (0 for none).
func integer(v any) int64 {
	switch n := v.(type) {
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 9.3e18 {
			return int64(n)
		}
	case int64:
		return n
	case int:
		return int64(n)
	}
	return 0
}

// SaveMachine keeps a working server as last seen (its sessions as JSON).
func SaveMachine(ctx context.Context, m map[string]any) error {
	id, _ := m["id"].(string)
	var version any
	if v, ok := m["daemonVersion"].(string); ok {
		version = v
	}
	sessions, ok := m["sessions"]
	if !ok {
		sessions = []any{}
	}
	_, err := db.Exec(ctx, `INSERT INTO machines (id, last_seen, daemon_version, sessions) VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET last_seen = excluded.last_seen,
		  daemon_version = excluded.daemon_version, sessions = excluded.sessions`,
		id, integer(m["lastSeen"]), version, toJSON(sessions))
	return err
}

// LoadMachines is the registered working servers as last seen, all disconnected, by name.
func LoadMachines(ctx context.Context) ([]map[string]any, error) {
	rows, err := db.Select[struct {
		ID            string         `db:"id"`
		Name          string         `db:"name"`
		LastSeen      sql.NullInt64  `db:"last_seen"`
		DaemonVersion sql.NullString `db:"daemon_version"`
		Sessions      sql.NullString `db:"sessions"`
		Host          sql.NullString `db:"host"`
	}](ctx, `SELECT d.id, d.name, m.last_seen, m.daemon_version, m.sessions, h.host
		FROM devices d LEFT JOIN machines m ON m.id = d.id LEFT JOIN device_hosts h ON h.device_id = d.id
		WHERE d.kind = 'machine' AND d.revoked_at IS NULL ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		m := map[string]any{"id": r.ID, "name": r.Name, "connected": false, "lastSeen": r.LastSeen.Int64, "sessions": []any{}}
		if r.DaemonVersion.Valid {
			m["daemonVersion"] = r.DaemonVersion.String
		}
		if r.Sessions.Valid {
			m["sessions"] = parseJSON(r.Sessions.String)
		}
		if r.Host.Valid {
			if host, ok := parseJSON(r.Host.String).(map[string]any); ok {
				m["host"] = host
			}
		}
		names, err := WorktreeNames(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		if names != nil {
			m["worktreeNames"] = names
		}
		out = append(out, m)
	}
	return out, nil
}

// SetDeviceHost keeps the machine a working server or a Senju runs on (MachineHost); nil: it told none.
func SetDeviceHost(ctx context.Context, id string, host map[string]any) error {
	if host == nil {
		_, err := db.Exec(ctx, "DELETE FROM device_hosts WHERE device_id = ?", id)
		return err
	}
	_, err := db.Exec(ctx, "INSERT INTO device_hosts (device_id, host) VALUES (?, ?) ON CONFLICT(device_id) DO UPDATE SET host = excluded.host", id, toJSON(host))
	return err
}

// WorktreeNames is the names given to a working server's worktrees, by folder; nil when none is named.
func WorktreeNames(ctx context.Context, machine string) (map[string]any, error) {
	rows, err := db.Select[struct {
		Path string `db:"path"`
		Name string `db:"name"`
	}](ctx, "SELECT path, name FROM worktree_names WHERE machine = ? ORDER BY path", machine)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	names := make(map[string]any, len(rows))
	for _, r := range rows {
		names[r.Path] = r.Name
	}
	return names, nil
}

// SetWorktreeName names a worktree, or takes its name away ("").
func SetWorktreeName(ctx context.Context, machine, path, name string) error {
	if name == "" {
		_, err := db.Exec(ctx, "DELETE FROM worktree_names WHERE machine = ? AND path = ?", machine, path)
		return err
	}
	_, err := db.Exec(ctx, "INSERT INTO worktree_names (machine, path, name) VALUES (?, ?, ?) ON CONFLICT(machine, path) DO UPDATE SET name = excluded.name",
		machine, path, name)
	return err
}

// dayOf is the UTC day of a time, "YYYY-MM-DD".
func dayOf(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02") }

// firstTokenDay is the first of the 53 weeks the heatmap can show, as a day in Japan Standard Time.
func firstTokenDay(now int64) string { return dayOf(now + 9*3_600_000 - 370*24*3_600_000) }

// TokenDay is the tokens a working server used in a day.
type TokenDay struct {
	Day    string
	Tokens int64
}

// SaveTokenDays replaces the totals of these days of a working server, and forgets the days too old to be shown.
func SaveTokenDays(ctx context.Context, machine string, days []TokenDay, now int64) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		for _, d := range days {
			if _, err := db.Exec(ctx, "INSERT INTO token_days (machine, day, tokens) VALUES (?, ?, ?) ON CONFLICT(machine, day) DO UPDATE SET tokens = excluded.tokens",
				machine, d.Day, d.Tokens); err != nil {
				return err
			}
		}
		_, err := db.Exec(ctx, "DELETE FROM token_days WHERE day < ?", firstTokenDay(now))
		return err
	})
}

// TokenDays is the last year's tokens per day, by machine, oldest first: [day, tokens] pairs.
func TokenDays(ctx context.Context, now int64) (map[string]any, error) {
	rows, err := db.Select[struct {
		Machine string `db:"machine"`
		Day     string `db:"day"`
		Tokens  int64  `db:"tokens"`
	}](ctx, "SELECT machine, day, tokens FROM token_days WHERE day >= ? ORDER BY day", firstTokenDay(now))
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, r := range rows {
		list, _ := out[r.Machine].([]any)
		out[r.Machine] = append(list, []any{r.Day, r.Tokens})
	}
	return out, nil
}

// AddEvent keeps a hook event (or an operation's record), as JSON; its at is its time.
func AddEvent(ctx context.Context, e map[string]any) error {
	_, err := db.Exec(ctx, "INSERT INTO events (at, data) VALUES (?, ?)", bindNumber(e["at"]), toJSON(e))
	return err
}

// RecentEvents is the latest events, oldest first.
func RecentEvents(ctx context.Context, limit int) ([]any, error) {
	rows, err := db.Select[string](ctx, "SELECT data FROM events ORDER BY at DESC, id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	return reversed(rows), nil
}

func reversed(rows []string) []any {
	out := make([]any, len(rows))
	for i, r := range rows {
		out[len(rows)-1-i] = parseJSON(r)
	}
	return out
}

// The records of what the Gasho server was asked to do (relayed commands name their events Gasho:...), read through
// the index events_event: those since a time, and the latest.
const (
	operationsSince  = "SELECT data FROM events WHERE event GLOB 'Gasho:*' AND at >= ? ORDER BY at DESC, id DESC LIMIT ?"
	latestOperations = "SELECT data FROM events WHERE event GLOB 'Gasho:*' ORDER BY at DESC, id DESC LIMIT ?"
)

const (
	operationsMs  = 48 * 3_600_000
	minOperations = 20
	maxOperations = 2000
)

// RecentOperations is the records of operations of the last 48 hours, or the latest 20 when fewer, oldest first.
func RecentOperations(ctx context.Context, now int64) ([]any, error) {
	rows, err := db.Select[string](ctx, operationsSince, now-operationsMs, maxOperations)
	if err != nil {
		return nil, err
	}
	if len(rows) < minOperations {
		if rows, err = db.Select[string](ctx, latestOperations, minOperations); err != nil {
			return nil, err
		}
	}
	return reversed(rows), nil
}

// LatestOperations is the latest 20 records of operations, oldest first: what a screen that counts the instructions
// from SentTimes is sent instead of RecentOperations.
func LatestOperations(ctx context.Context) ([]any, error) {
	rows, err := db.Select[string](ctx, latestOperations, minOperations)
	if err != nil {
		return nil, err
	}
	return reversed(rows), nil
}

// sentSince is the times of the instructions sent from Gasho since a time, the latest first, read from the index
// events_event alone.
const sentSince = "SELECT at FROM events WHERE event = 'Gasho:session.input' AND at >= ? ORDER BY at DESC, id DESC LIMIT ?"

// SentTimes is the times of the instructions sent from Gasho (Gasho:session.input) of the last 48 hours, the latest
// 2000 at most, oldest first: the instructions a screen counted among the records of RecentOperations, without the
// records. Empty, not nil, when there are none.
func SentTimes(ctx context.Context, now int64) ([]int64, error) {
	rows, err := db.Select[int64](ctx, sentSince, now-operationsMs, maxOperations)
	if err != nil {
		return nil, err
	}
	slices.Reverse(rows)
	if rows == nil {
		rows = []int64{}
	}
	return rows, nil
}

// AddNotification keeps a notification (one with the same id is replaced).
func AddNotification(ctx context.Context, n map[string]any) error {
	id, _ := n["id"].(string)
	read := 0
	if r, _ := n["read"].(bool); r {
		read = 1
	}
	_, err := db.Exec(ctx, "INSERT OR REPLACE INTO notifications (id, at, read, data) VALUES (?, ?, ?, ?)",
		id, bindNumber(n["at"]), read, toJSON(n))
	return err
}

// RecentNotifications is the latest notifications, newest first, each with whether it was read.
func RecentNotifications(ctx context.Context, limit int) ([]any, error) {
	rows, err := db.Select[struct {
		Data string `db:"data"`
		Read int64  `db:"read"`
	}](ctx, "SELECT data, read FROM notifications ORDER BY at DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	out := make([]any, 0, len(rows))
	for _, r := range rows {
		n := parseJSON(r.Data)
		if m, ok := n.(map[string]any); ok {
			m["read"] = r.Read == 1
		}
		out = append(out, n)
	}
	return out, nil
}

// NotificationUnread is whether a notification is kept and not read yet.
func NotificationUnread(ctx context.Context, id string) (bool, error) {
	rows, err := db.Select[int64](ctx, "SELECT read FROM notifications WHERE id = ?", id)
	return err == nil && len(rows) > 0 && rows[0] == 0, err
}

// MarkRead marks notifications read.
func MarkRead(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if _, err := db.Exec(ctx, "UPDATE notifications SET read = 1 WHERE id = ?", id); err != nil {
			return err
		}
	}
	return nil
}
