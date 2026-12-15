// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package sidebaritems_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"

	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
	"github.com/4rtofl/Gasho.Hub/go/internal/sidebaritems"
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

func get(t *testing.T, ctx context.Context) (sidebaritems.Items, bool) {
	t.Helper()
	items, ok, err := sidebaritems.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return items, ok
}

// Nothing is kept until the arrangement is set; it is kept in its order, each list apart, and both lists empty go back
// to nothing kept (4rtofl/Gasho.Hub#198).
func TestTheArrangementIsKeptInItsOrder(t *testing.T) {
	ctx := open(t)
	if items, ok := get(t, ctx); ok {
		t.Fatalf("at first: %+v", items)
	}
	want := sidebaritems.Items{Order: []string{"plugins", "home", "plugin:p:x"}, Hidden: []string{"plugin:p:x", "plugin:a:b"}}
	if err := sidebaritems.Set(ctx, want); err != nil {
		t.Fatal(err)
	}
	if items, ok := get(t, ctx); !ok || !reflect.DeepEqual(items, want) {
		t.Fatalf("set: %+v", items)
	}
	hiddenOnly := sidebaritems.Items{Order: []string{}, Hidden: []string{"plugin:a:b"}}
	if err := sidebaritems.Set(ctx, hiddenOnly); err != nil {
		t.Fatal(err)
	}
	if items, ok := get(t, ctx); !ok || !reflect.DeepEqual(items, hiddenOnly) {
		t.Fatalf("hidden only: %+v", items)
	}
	if err := sidebaritems.Set(ctx, sidebaritems.Items{}); err != nil {
		t.Fatal(err)
	}
	if items, ok := get(t, ctx); ok {
		t.Fatalf("back to the default: %+v", items)
	}
}
