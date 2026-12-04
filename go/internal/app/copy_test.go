package app

import (
	"context"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
)

func TestTheDatabaseIsCopiedWhileTheGashoServerKeepsItOpen(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "hub.db")
	a, err := New(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx := a.Context(context.Background())
	if _, err := db.Exec(ctx, "INSERT INTO meta (key, value) VALUES ('k', 'v')"); err != nil {
		t.Fatal(err)
	}
	// Kept open, as the running Gasho server keeps it.
	defer a.Close()
	ro, err := NewCopier(file)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	rctx := ro.Context(context.Background())
	to := filepath.Join(dir, "it's a copy.db")
	if err := CopyDB(rctx, to); err != nil {
		t.Fatal(err)
	}
	c, err := New(to)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	v, err := db.SelectOne[string](c.Context(context.Background()), "SELECT value FROM meta WHERE key = 'k'")
	if err != nil || v != "v" {
		t.Errorf("%q %v", v, err)
	}
}
