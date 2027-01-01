// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package handover takes what the person set on a gasho-daemon while the app was connected to it directly, without a
// Gasho server, as that gasho-daemon is registered with this one (4rtofl/Gasho.Epic#2164, docs/direct-handover.md): the
// headings of the worktrees, where the worktrees were put, their names, and the settings of hub.db's meta.
//
// What this Gasho server has stays as it is: only what it does not have is added. All of a record is taken or nothing
// of it is, and the same record taken again changes nothing, for its gasho-daemon hands it over until it is told that
// it was taken.
package handover

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/headings"
	"github.com/4rtofl/Gasho.Hub/go/internal/machinepath"
	"github.com/4rtofl/Gasho.Hub/go/internal/sidebaritems"
)

const (
	maxID   = 100
	maxName = 60
	maxPath = 1024
	// maxValue is the most bytes of a setting, and maxOrchestration of the orchestration's, which is all its models and
	// roles.
	maxValue         = 1000
	maxOrchestration = 1 << 20
	orchestration    = "orchestration_settings"
)

// keys are the settings taken, by their keys in meta. The relay, which reads them, passes by a value it does not take.
var keys = []string{
	"default_agent", "default_effort", "default_model",
	"default_model_codex", "default_effort_codex",
	"default_model_antigravity", "default_effort_antigravity",
	"default_model_qwen", "default_effort_qwen",
	"home_notification_kinds", orchestration,
}

// Record is what a gasho-daemon hands over (HandoverRequest of the protocol).
type Record struct {
	// Meta is the settings, under the keys and in the form of meta.
	Meta map[string]string `json:"meta"`
	// Headings is the headings in their order, those of the start (headings.Defaults) too.
	Headings []headings.Heading `json:"headings"`
	// WorktreeHeadings is the id of the heading each worktree was put in, and WorktreeNames the names, by the worktree's
	// folder.
	WorktreeHeadings map[string]string `json:"worktreeHeadings"`
	WorktreeNames    map[string]string `json:"worktreeNames"`
	// SidebarItems is the arrangement of the sidebar; nil when nobody changed it.
	SidebarItems *sidebaritems.Items `json:"sidebarItems"`
}

// Take takes the record of the working server machine, or, when it fails, nothing of it. What no screen could have set
// is left out.
func Take(ctx context.Context, machine string, r Record) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		for _, key := range keys {
			most := maxValue
			if key == orchestration {
				most = maxOrchestration
			}
			if v := r.Meta[key]; v != "" && len(v) <= most {
				if _, err := db.Exec(ctx, "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING", key, v); err != nil {
					return err
				}
			}
		}
		if err := takeSidebar(ctx, r.SidebarItems); err != nil {
			return err
		}
		for _, path := range slices.Sorted(maps.Keys(r.WorktreeNames)) {
			if name := r.WorktreeNames[path]; isPath(path) && isLine(name, maxName) {
				if _, err := db.Exec(ctx, "INSERT INTO worktree_names (machine, path, name) VALUES (?, ?, ?) ON CONFLICT(machine, path) DO NOTHING", machine, path, name); err != nil {
					return err
				}
			}
		}
		return takeHeadings(ctx, machine, r)
	})
}

func takeSidebar(ctx context.Context, items *sidebaritems.Items) error {
	if items == nil || !areIDs(items.Order, "") || !areIDs(items.Hidden, sidebaritems.HiddenPrefix) {
		return nil
	}
	if _, changed, err := sidebaritems.Get(ctx); err != nil || changed {
		return err
	}
	return sidebaritems.Set(ctx, *items)
}

// areIDs says whether these can be ids of the sidebar's items, each there once.
func areIDs(ids []string, prefix string) bool {
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] || length(id) > sidebaritems.MaxID || !strings.HasPrefix(id, prefix) {
			return false
		}
		seen[id] = true
	}
	return len(ids) <= sidebaritems.MaxItems
}

// takeHeadings takes the headings and the worktrees put in them. Headings nobody has touched here give way to the
// record's, in its order. Else those here stay: one of the record with the id or the title of one here is that one, and
// any other is added at the end.
func takeHeadings(ctx context.Context, machine string, r Record) error {
	here, err := headings.List(ctx)
	if err != nil {
		return err
	}
	given := readable(r.Headings)
	untouched, err := untouched(ctx, here)
	if err != nil {
		return err
	}
	changed := false
	if untouched && !slices.Equal(given, here) {
		if _, err := db.Exec(ctx, "DELETE FROM headings"); err != nil {
			return err
		}
		here, changed = nil, true
	}
	// ids is the heading here of each of the record's.
	ids := map[string]string{}
	for _, g := range given {
		i := slices.IndexFunc(here, func(h headings.Heading) bool { return h.ID == g.ID })
		if i < 0 && !untouched {
			i = slices.IndexFunc(here, func(h headings.Heading) bool { return h.Title == g.Title })
		}
		if i >= 0 {
			ids[g.ID] = here[i].ID
			continue
		}
		if len(here) >= headings.MaxHeadings {
			continue
		}
		if _, err := db.Exec(ctx, "INSERT INTO headings (id, title, position) VALUES (?, ?, (SELECT coalesce(max(position), -1) + 1 FROM headings))", g.ID, g.Title); err != nil {
			return err
		}
		here, changed = append(here, g), true
		ids[g.ID] = g.ID
	}
	for _, path := range slices.Sorted(maps.Keys(r.WorktreeHeadings)) {
		id, ok := ids[r.WorktreeHeadings[path]]
		if !ok || !isPath(path) {
			continue
		}
		res, err := db.Exec(ctx, "INSERT INTO worktree_headings (machine, path, heading) VALUES (?, ?, ?) ON CONFLICT(machine, path) DO NOTHING", machine, path, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		changed = changed || n > 0
	}
	if !changed {
		return nil
	}
	// Made by the person, as with a browser: what the plugin Worktree Status writes is no longer moved here.
	return headings.TakeOver(ctx)
}

// untouched says whether the headings here are as they were at first, with no worktree in any.
func untouched(ctx context.Context, here []headings.Heading) (bool, error) {
	own, err := headings.Own(ctx)
	if err != nil || own || !slices.Equal(here, headings.Defaults) {
		return false, err
	}
	n, err := db.SelectOne[int64](ctx, "SELECT count(*) FROM worktree_headings")
	return n == 0, err
}

// readable is the headings that can be one here, each id once.
func readable(list []headings.Heading) []headings.Heading {
	var out []headings.Heading
	seen := map[string]bool{}
	for _, h := range list {
		if isLine(h.ID, maxID) && isLine(h.Title, headings.MaxTitle) && !seen[h.ID] && len(out) < headings.MaxHeadings {
			seen[h.ID] = true
			out = append(out, h)
		}
	}
	return out
}

// length is a string's length as JavaScript counts it (UTF-16 units).
func length(s string) int { return len(utf16.Encode([]rune(s))) }

// isLine is a text of one line, not blank, of at most max characters.
func isLine(s string, max int) bool {
	return strings.TrimSpace(s) != "" && length(s) <= max && !strings.ContainsFunc(s, unicode.IsControl)
}

func isPath(s string) bool { return machinepath.IsAbs(s) && isLine(s, maxPath) }
