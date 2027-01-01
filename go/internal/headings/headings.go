// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package headings is 「手で決めた状態」 of the sidebar's worktrees (4rtofl/Gasho.Epic#221): the headings the person
// makes (進行中, レビュー待ち…), in their order, and the heading each worktree was put in, kept in hub.db for every
// browser. It was the plugin Worktree Status (worktree-status 1.0.0), which kept both in its shared values
// (plugin_shared: headings and placed); they are moved here (FromPlugin), with the headings' ids as they were.
//
// A heading is kept in headings (id, title, position); a worktree put in one, in worktree_headings (machine, path,
// heading): an attribute of the worktree, as worktree_names is its name. A worktree put in none, or in a heading
// removed since, has no row: the screen shows it under 「その他」. Nothing is forgotten for being old: a worktree removed
// from its disk keeps its row.
package headings

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/machinepath"
)

// Heading is a heading of 「手で決めた状態」.
type Heading struct {
	// ID is kept when the heading is renamed: the screens keep the order the person dragged the categories into, and
	// the folding, by it.
	ID    string `json:"id"`
	Title string `json:"title"`
}

const (
	// MaxTitle is the most characters of a heading's title (the screen shows a category's title up to this many).
	MaxTitle = 80
	// MaxHeadings is the most headings kept.
	MaxHeadings = 100
	// maxID is the most characters of a heading's id moved from the plugin.
	maxID = 100

	// Plugin is the plugin the headings were moved from, and the keys of its shared values.
	Plugin       = "worktree-status"
	PluginTitles = "headings"
	PluginPlaced = "placed"

	// ownKey (meta) is set once a browser has changed the headings or put a worktree in one here: from then on, what
	// the plugin writes to its shared values is no longer moved here (FromPlugin).
	ownKey = "worktree_headings_own"
)

// Defaults are the headings until someone changes them: the plugin's, with its ids.
var Defaults = []Heading{{ID: "in-progress", Title: "進行中"}, {ID: "in-review", Title: "レビュー待ち"}}

// List is the headings, in their order.
func List(ctx context.Context) ([]Heading, error) {
	rows, err := db.Select[struct {
		ID    string `db:"id"`
		Title string `db:"title"`
	}](ctx, "SELECT id, title FROM headings ORDER BY position, id")
	if err != nil {
		return nil, err
	}
	out := make([]Heading, 0, len(rows))
	for _, r := range rows {
		out = append(out, Heading{r.ID, r.Title})
	}
	return out, nil
}

// Placed is the heading each worktree was put in, by working server, then by the worktree's folder.
func Placed(ctx context.Context) (map[string]map[string]any, error) {
	rows, err := db.Select[struct {
		Machine string `db:"machine"`
		Path    string `db:"path"`
		Heading string `db:"heading"`
	}](ctx, "SELECT machine, path, heading FROM worktree_headings ORDER BY machine, path")
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for _, r := range rows {
		if out[r.Machine] == nil {
			out[r.Machine] = map[string]any{}
		}
		out[r.Machine][r.Path] = r.Heading
	}
	return out, nil
}

// Exists says whether there is a heading with this id.
func Exists(ctx context.Context, id string) (bool, error) {
	n, err := db.SelectOne[int64](ctx, "SELECT count(*) FROM headings WHERE id = ?", id)
	return n > 0, err
}

// Add adds a heading at the end; its id, or "" when there are MaxHeadings already.
func Add(ctx context.Context, title string) (string, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (string, error) {
		list, err := List(ctx)
		if err != nil || len(list) >= MaxHeadings {
			return "", err
		}
		taken := map[string]bool{}
		for _, h := range list {
			taken[h.ID] = true
		}
		id := newID(taken)
		_, err = db.Exec(ctx, "INSERT INTO headings (id, title, position) VALUES (?, ?, (SELECT coalesce(max(position), -1) + 1 FROM headings))", id, title)
		return id, err
	})
}

// newID is an id no heading has, as the plugin made them (h-<time>-<random>).
func newID(taken map[string]bool) string {
	for {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		n := uint64(b[0])<<24 | uint64(b[1])<<16 | uint64(b[2])<<8 | uint64(b[3])
		id := "h-" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + strconv.FormatUint(n%(36*36*36*36), 36)
		if !taken[id] {
			return id
		}
	}
}

// Rename renames a heading; false when there is none with this id.
func Rename(ctx context.Context, id, title string) (bool, error) {
	res, err := db.Exec(ctx, "UPDATE headings SET title = ? WHERE id = ?", title, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Move moves a heading up (-1) or down (1) by one; unchanged at the end it is moved past. False when there is none
// with this id.
func Move(ctx context.Context, id string, delta int) (bool, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (bool, error) {
		list, err := List(ctx)
		if err != nil {
			return false, err
		}
		i := -1
		for k, h := range list {
			if h.ID == id {
				i = k
			}
		}
		if i < 0 {
			return false, nil
		}
		j := i + delta
		if j < 0 || j >= len(list) {
			return true, nil
		}
		list[i], list[j] = list[j], list[i]
		return true, setOrder(ctx, list)
	})
}

// setOrder numbers the headings' positions in the order of list.
func setOrder(ctx context.Context, list []Heading) error {
	for k, h := range list {
		if _, err := db.Exec(ctx, "UPDATE headings SET position = ? WHERE id = ?", k, h.ID); err != nil {
			return err
		}
	}
	return nil
}

// Remove removes a heading, and takes the worktrees put in it out (they go back to 「その他」): the working servers of
// those worktrees. False when there is no heading with this id.
func Remove(ctx context.Context, id string) (bool, []string, error) {
	var machines []string
	found, err := db.TransactionValue(ctx, func(ctx context.Context) (bool, error) {
		res, err := db.Exec(ctx, "DELETE FROM headings WHERE id = ?", id)
		if err != nil {
			return false, err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return false, err
		}
		if machines, err = db.Select[string](ctx, "SELECT DISTINCT machine FROM worktree_headings WHERE heading = ? ORDER BY machine", id); err != nil {
			return false, err
		}
		_, err = db.Exec(ctx, "DELETE FROM worktree_headings WHERE heading = ?", id)
		return true, err
	})
	return found, machines, err
}

// Place puts a worktree in a heading, or takes it out ("": back to 「その他」); false when there is no heading with this
// id.
func Place(ctx context.Context, machine, path, heading string) (bool, error) {
	if heading == "" {
		_, err := db.Exec(ctx, "DELETE FROM worktree_headings WHERE machine = ? AND path = ?", machine, path)
		return true, err
	}
	return db.TransactionValue(ctx, func(ctx context.Context) (bool, error) {
		if ok, err := Exists(ctx, heading); err != nil || !ok {
			return false, err
		}
		_, err := db.Exec(ctx, "INSERT INTO worktree_headings (machine, path, heading) VALUES (?, ?, ?) "+
			"ON CONFLICT(machine, path) DO UPDATE SET heading = excluded.heading", machine, path, heading)
		return true, err
	})
}

// ForgetMachine forgets where the worktrees of a working server whose registration was revoked were put.
func ForgetMachine(ctx context.Context, machine string) error {
	_, err := db.Exec(ctx, "DELETE FROM worktree_headings WHERE machine = ?", machine)
	return err
}

// Own says whether a browser has changed the headings, or put a worktree in one, here.
func Own(ctx context.Context) (bool, error) {
	n, err := db.SelectOne[int64](ctx, "SELECT count(*) FROM meta WHERE key = ?", ownKey)
	return n > 0, err
}

// TakeOver records that a browser changed the headings or put a worktree in one here: what the plugin writes is no
// longer moved here.
func TakeOver(ctx context.Context) error {
	_, err := db.Exec(ctx, "INSERT INTO meta (key, value) VALUES (?, '1') ON CONFLICT(key) DO NOTHING", ownKey)
	return err
}

// FromPlugin makes the headings and the worktrees put in them those of the plugin Worktree Status (its shared values
// headings and placed, as its 1.0.0 wrote them), with their ids: its defaults when it has no headings, and none put in
// any when it has no placed. What cannot be read is left out: a heading without an id or a title, an id already
// taken, a worktree whose key is not a working server and an absolute folder, or one put in a heading that is not
// there. The plugin's values are left as they are, for an older screen that still runs it.
func FromPlugin(ctx context.Context) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		rows, err := db.Select[struct {
			Key   string `db:"key"`
			Value string `db:"value"`
		}](ctx, "SELECT key, value FROM plugin_shared WHERE plugin = ? AND key IN (?, ?)", Plugin, PluginTitles, PluginPlaced)
		if err != nil {
			return err
		}
		list := Defaults
		var placed map[string]any
		for _, r := range rows {
			switch r.Key {
			case PluginTitles:
				var v []any
				if json.Unmarshal([]byte(r.Value), &v) == nil {
					list = pluginHeadings(v)
				}
			case PluginPlaced:
				_ = json.Unmarshal([]byte(r.Value), &placed)
			}
		}
		for _, q := range []string{"DELETE FROM worktree_headings", "DELETE FROM headings"} {
			if _, err := db.Exec(ctx, q); err != nil {
				return err
			}
		}
		known := map[string]bool{}
		for k, h := range list {
			if _, err := db.Exec(ctx, "INSERT INTO headings (id, title, position) VALUES (?, ?, ?)", h.ID, h.Title, k); err != nil {
				return err
			}
			known[h.ID] = true
		}
		for key, v := range placed {
			heading, ok := v.(string)
			machine, path, found := strings.Cut(key, "\u001f")
			if !ok || !known[heading] || !found || machine == "" || !machinepath.IsAbs(path) {
				continue
			}
			if _, err := db.Exec(ctx, "INSERT INTO worktree_headings (machine, path, heading) VALUES (?, ?, ?) "+
				"ON CONFLICT(machine, path) DO UPDATE SET heading = excluded.heading", machine, path, heading); err != nil {
				return err
			}
		}
		return nil
	})
}

// pluginHeadings is the headings of the plugin's value headings ({ id, title }[]) that can be read, in its order.
func pluginHeadings(v []any) []Heading {
	out := []Heading{}
	taken := map[string]bool{}
	for _, x := range v {
		o, _ := x.(map[string]any)
		id, _ := o["id"].(string)
		title, _ := o["title"].(string)
		title = strings.TrimSpace(title)
		if id == "" || utf8.RuneCountInString(id) > maxID || taken[id] || title == "" || len(out) >= MaxHeadings {
			continue
		}
		if utf8.RuneCountInString(title) > MaxTitle {
			title = string([]rune(title)[:MaxTitle])
		}
		taken[id] = true
		out = append(out, Heading{id, title})
	}
	return out
}
