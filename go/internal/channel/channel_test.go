// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package channel_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/channel"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

func open(t *testing.T) (context.Context, string) {
	t.Helper()
	dbFile := filepath.Join(t.TempDir(), "data", "hub.db")
	a, err := app.New(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	return a.Context(context.Background()), dbFile
}

func TestBetaUntilSetAndKeptInMeta(t *testing.T) {
	ctx, _ := open(t)
	if c, err := channel.Get(ctx); c != channel.Beta || err != nil {
		t.Fatalf("default: %q %v", c, err)
	}
	if err := channel.Set(ctx, channel.Stable); err != nil {
		t.Fatal(err)
	}
	if c, _ := channel.Get(ctx); c != channel.Stable {
		t.Fatalf("set: %q", c)
	}
	if v, _, _ := store.GetMeta(ctx, "release_channel"); v != "stable" {
		t.Fatalf("meta: %q", v)
	}
	if err := channel.Set(ctx, "nightly"); err == nil {
		t.Fatal("nightly")
	}
	// A value it does not know (written by a later version, say): the default.
	if err := store.SetMeta(ctx, channel.MetaKey, "nightly"); err != nil {
		t.Fatal(err)
	}
	if c, _ := channel.Get(ctx); c != channel.Beta {
		t.Fatalf("unknown: %q", c)
	}
}

func TestTheChannelLeftByTheInstallerIsTakenInOnce(t *testing.T) {
	ctx, dbFile := open(t)
	if c, err := channel.TakePending(ctx, dbFile); c != "" || err != nil {
		t.Fatalf("none: %q %v", c, err)
	}
	if err := channel.SetPending(dbFile, channel.Stable); err != nil {
		t.Fatal(err)
	}
	if channel.PendingFile(dbFile) != filepath.Join(filepath.Dir(dbFile), "hub-release-channel") {
		t.Fatal(channel.PendingFile(dbFile))
	}
	if c, err := channel.TakePending(ctx, dbFile); c != channel.Stable || err != nil {
		t.Fatalf("taken: %q %v", c, err)
	}
	if c, _ := channel.Get(ctx); c != channel.Stable {
		t.Fatalf("kept: %q", c)
	}
	if _, err := os.Stat(channel.PendingFile(dbFile)); !os.IsNotExist(err) {
		t.Fatalf("file left: %v", err)
	}
	// Set from the screen afterwards: not taken back by a file that is gone.
	if err := channel.Set(ctx, channel.Beta); err != nil {
		t.Fatal(err)
	}
	if c, _ := channel.TakePending(ctx, dbFile); c != "" {
		t.Fatalf("again: %q", c)
	}
	// A file naming no channel is removed, and changes nothing.
	if err := os.WriteFile(channel.PendingFile(dbFile), []byte("nightly\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, err := channel.TakePending(ctx, dbFile); c != "" || err != nil {
		t.Fatalf("bad: %q %v", c, err)
	}
	if c, _ := channel.Get(ctx); c != channel.Beta {
		t.Fatalf("bad changed it: %q", c)
	}
	if _, err := os.Stat(channel.PendingFile(dbFile)); !os.IsNotExist(err) {
		t.Fatalf("bad file left: %v", err)
	}
	if err := channel.SetPending(dbFile, "nightly"); err == nil {
		t.Fatal("SetPending nightly")
	}
}
