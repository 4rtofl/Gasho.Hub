// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package headings_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"

	"github.com/4rtofl/Gasho.Hub/go/internal/headings"
	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
)

// open is a hub.db with the migrations before the headings run.
func open(t *testing.T) context.Context {
	t.Helper()
	d, err := db.Open(db.Config{URL: "sqlite:" + filepath.Join(t.TempDir(), "hub.db")}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := d.Context(context.Background())
	if _, err := hubdb.Migrate(ctx, migrations.All[:2]); err != nil {
		t.Fatal(err)
	}
	return ctx
}

func migrate(t *testing.T, ctx context.Context) ([]headings.Heading, map[string]map[string]any) {
	t.Helper()
	if _, err := hubdb.Migrate(ctx, migrations.All); err != nil {
		t.Fatal(err)
	}
	list, err := headings.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	placed, err := headings.Placed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return list, placed
}

// The headings and the worktrees put in them that the plugin Worktree Status kept are moved with the update, with the
// headings' ids; what cannot be read is left out, and the plugin's values are left as they are (4rtofl/Gasho.Hub#99).
func TestTheUpdateMovesWhatThePluginKept(t *testing.T) {
	ctx := open(t)
	for key, value := range map[string]string{
		"headings": `[{"id":"in-progress","title":"進行中"},{"id":"h-mf1x-ab12","title":" 完了 "},{"id":"in-progress","title":"二度目"},{"id":"","title":"id なし"},{"id":"h-2","title":""}]`,
		"placed":   `{"m1\u001f/w/a":"h-mf1x-ab12","m1\u001f/w/b":"in-progress","m2\u001f/w/a":"in-progress","m1\u001f/w/c":"in-review","no-folder":"in-progress","m1\u001fw/d":"in-progress"}`,
	} {
		if _, err := db.Exec(ctx, "INSERT INTO plugin_shared (plugin, key, value) VALUES ('worktree-status', ?, ?)", key, value); err != nil {
			t.Fatal(err)
		}
	}
	list, placed := migrate(t, ctx)
	if want := []headings.Heading{{ID: "in-progress", Title: "進行中"}, {ID: "h-mf1x-ab12", Title: "完了"}}; !reflect.DeepEqual(list, want) {
		t.Errorf("headings: %v", list)
	}
	want := map[string]map[string]any{"m1": {"/w/a": "h-mf1x-ab12", "/w/b": "in-progress"}, "m2": {"/w/a": "in-progress"}}
	if !reflect.DeepEqual(placed, want) {
		t.Errorf("placed: %v", placed)
	}
	if n, err := db.SelectOne[int64](ctx, "SELECT count(*) FROM plugin_shared WHERE plugin = 'worktree-status'"); err != nil || n != 2 {
		t.Errorf("the plugin's values: %d %v", n, err)
	}
}

// Without the plugin's values, the headings are 進行中 and レビュー待ち, with the plugin's ids, and no worktree is put in
// any.
func TestWithoutThePluginTheHeadingsAreTheDefaults(t *testing.T) {
	ctx := open(t)
	list, placed := migrate(t, ctx)
	if want := []headings.Heading{{ID: "in-progress", Title: "進行中"}, {ID: "in-review", Title: "レビュー待ち"}}; !reflect.DeepEqual(list, want) {
		t.Errorf("headings: %v", list)
	}
	if len(placed) != 0 {
		t.Errorf("placed: %v", placed)
	}
}
