// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package handover_test

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"

	"github.com/4rtofl/Gasho.Hub/go/internal/handover"
	"github.com/4rtofl/Gasho.Hub/go/internal/headings"
	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
	"github.com/4rtofl/Gasho.Hub/go/internal/sidebaritems"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

func open(t *testing.T) context.Context {
	t.Helper()
	d, err := db.Open(db.Config{URL: "sqlite:" + filepath.Join(t.TempDir(), "hub.db")}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := d.Context(context.Background())
	if _, err := hubdb.Migrate(ctx, migrations.All); err != nil {
		t.Fatal(err)
	}
	return ctx
}

func take(t *testing.T, ctx context.Context, machine string, r handover.Record) {
	t.Helper()
	if err := handover.Take(ctx, machine, r); err != nil {
		t.Fatal(err)
	}
}

// kept is all that a handover may write, for a comparison.
type kept struct {
	Meta     map[string]string
	Headings []headings.Heading
	Placed   map[string]map[string]any
	Names    map[string]any
	Sidebar  sidebaritems.Items
}

func all(t *testing.T, ctx context.Context, machine string) kept {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	k := kept{Meta: map[string]string{}}
	rows, err := db.Select[struct {
		Key   string `db:"key"`
		Value string `db:"value"`
	}](ctx, "SELECT key, value FROM meta")
	must(err)
	for _, r := range rows {
		k.Meta[r.Key] = r.Value
	}
	k.Headings, err = headings.List(ctx)
	must(err)
	k.Placed, err = headings.Placed(ctx)
	must(err)
	k.Names, err = store.WorktreeNames(ctx, machine)
	must(err)
	k.Sidebar, _, err = sidebaritems.Get(ctx)
	must(err)
	return k
}

func record() handover.Record {
	return handover.Record{
		Meta:             map[string]string{"default_agent": "codex", "default_effort": "high"},
		Headings:         []headings.Heading{{ID: "in-progress", Title: "作業中"}, {ID: "h-1", Title: "完了"}},
		WorktreeHeadings: map[string]string{"/w/a": "h-1", "/w/b": "in-progress"},
		WorktreeNames:    map[string]string{"/w/a": "一覧", "/w/b": "直し"},
		SidebarItems:     &sidebaritems.Items{Order: []string{"devices", "home"}, Hidden: []string{}},
	}
}

// 4rtofl/Gasho.Hub#455, 2: what the Gasho server has stays as it is, and only what it does not have is added.
func TestWhatTheGashoServerHasStays(t *testing.T) {
	ctx := open(t)
	if err := store.SetMeta(ctx, "default_agent", "claude"); err != nil {
		t.Fatal(err)
	}
	// Set back to none by the person: that is set too.
	if err := store.SetMeta(ctx, "default_effort", ""); err != nil {
		t.Fatal(err)
	}
	if err := sidebaritems.Set(ctx, sidebaritems.Items{Order: []string{"home"}, Hidden: []string{}}); err != nil {
		t.Fatal(err)
	}
	done, err := headings.Add(ctx, "完了")
	if err != nil {
		t.Fatal(err)
	}
	if err := headings.TakeOver(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.SetWorktreeName(ctx, "m1", "/w/a", "前の名前"); err != nil {
		t.Fatal(err)
	}
	if _, err := headings.Place(ctx, "m1", "/w/b", "in-review"); err != nil {
		t.Fatal(err)
	}
	r := record()
	r.Meta["default_model"] = "opus"
	r.Headings = append(r.Headings, headings.Heading{ID: "h-2", Title: "保留"})
	r.WorktreeHeadings["/w/c"] = "h-2"
	take(t, ctx, "m1", r)

	k := all(t, ctx, "m1")
	if k.Meta["default_agent"] != "claude" || k.Meta["default_effort"] != "" || k.Meta["default_model"] != "opus" {
		t.Fatalf("meta: %v", k.Meta)
	}
	// A heading of the same id or the same title is the Gasho server's; the one it does not have comes last.
	want := []headings.Heading{{ID: "in-progress", Title: "進行中"}, {ID: "in-review", Title: "レビュー待ち"}, {ID: done, Title: "完了"}, {ID: "h-2", Title: "保留"}}
	if !reflect.DeepEqual(k.Headings, want) {
		t.Fatalf("headings: %v", k.Headings)
	}
	if got := k.Placed["m1"]; !reflect.DeepEqual(got, map[string]any{"/w/a": done, "/w/b": "in-review", "/w/c": "h-2"}) {
		t.Fatalf("placed: %v", got)
	}
	if !reflect.DeepEqual(k.Names, map[string]any{"/w/a": "前の名前", "/w/b": "直し"}) {
		t.Fatalf("names: %v", k.Names)
	}
	if !reflect.DeepEqual(k.Sidebar.Order, []string{"home"}) {
		t.Fatalf("sidebar: %v", k.Sidebar)
	}
}

// Headings nobody has touched give way to those handed over, in their order.
func TestUntouchedHeadingsGiveWay(t *testing.T) {
	ctx := open(t)
	take(t, ctx, "m1", record())
	if k := all(t, ctx, "m1"); !reflect.DeepEqual(k.Headings, record().Headings) {
		t.Fatalf("headings: %v", k.Headings)
	}
}

// 4rtofl/Gasho.Hub#455, 3: the same record taken twice doubles nothing, whether the headings gave way or were added to.
func TestTheSameRecordTakenTwiceDoublesNothing(t *testing.T) {
	for name, before := range map[string]func(ctx context.Context) error{
		"as it was first": func(context.Context) error { return nil },
		"with headings of its own": func(ctx context.Context) error {
			if _, err := headings.Add(ctx, "完了"); err != nil {
				return err
			}
			return headings.TakeOver(ctx)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := open(t)
			if err := before(ctx); err != nil {
				t.Fatal(err)
			}
			take(t, ctx, "m1", record())
			first := all(t, ctx, "m1")
			take(t, ctx, "m1", record())
			if again := all(t, ctx, "m1"); !reflect.DeepEqual(again, first) {
				t.Fatalf("%v\nthen\n%v", first, again)
			}
		})
	}
}

// The headings as they are at first change nothing: what the plugin Worktree Status writes is still moved.
func TestARecordOfNothingChangesNothing(t *testing.T) {
	ctx := open(t)
	first := all(t, ctx, "m1")
	take(t, ctx, "m1", handover.Record{Headings: headings.Defaults})
	if again := all(t, ctx, "m1"); !reflect.DeepEqual(again, first) {
		t.Fatalf("%v\nthen\n%v", first, again)
	}
}

// What no screen could have set is left out: a key of hub.db's own above all.
func TestWhatCannotBeSetIsLeftOut(t *testing.T) {
	ctx := open(t)
	first := all(t, ctx, "m1")
	long := strings.Repeat("あ", 200)
	r := handover.Record{
		Meta:             map[string]string{"min_schema": "99", "default_agent": strings.Repeat("x", 1<<20)},
		Headings:         append([]headings.Heading{{ID: "", Title: "id なし"}, {ID: "h-1", Title: " "}, {ID: "h-2", Title: long}, {ID: "h-3", Title: "改\n行"}}, headings.Defaults...),
		WorktreeHeadings: map[string]string{"w/a": "in-review", "/w/b": "nowhere"},
		WorktreeNames:    map[string]string{"w/a": "x", "/w/b": long, "/w/c": ""},
		SidebarItems:     &sidebaritems.Items{Order: []string{""}, Hidden: []string{"home"}},
	}
	take(t, ctx, "m1", r)
	if again := all(t, ctx, "m1"); !reflect.DeepEqual(again, first) {
		t.Fatalf("%v\nthen\n%v", first, again)
	}
}
