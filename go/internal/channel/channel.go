// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package channel is the release channel of Gasho (4rtofl/Gasho.Epic#261, Gasho.Hub#119): Beta, the releases as they
// come out (the default), or Stable, the set of versions people raised to it in Gasho.Epic's stable.json. The Gasho
// server keeps it, for every device alike, in hub.db's meta (release_channel), and the updates of the Gasho server,
// gasho-daemon and gasho-web follow it (docs/release-channel.md). No version is ever taken down for it: on Stable, a
// version newer than Stable's stays until Stable catches up.
//
// `gasho-hub install` run with GASHO_HUB_CHANNEL (as https://gasho.4rtofl.org/hub/stable/install.sh runs it) leaves
// the channel in a file beside hub.db (PendingFile), which the Gasho server takes in as it starts (TakePending): the
// installer does not open hub.db, which the version it takes over from may have open.
package channel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// Channel is a release channel.
type Channel string

const (
	Beta   Channel = "beta"
	Stable Channel = "stable"
)

// Default is the channel of a Gasho server that was never set to one.
const Default = Beta

// MetaKey is where hub.db's meta keeps it.
const MetaKey = "release_channel"

// Env is what install.sh passes `gasho-hub install` the channel in ("" or unset: the channel is kept as it is).
const Env = "GASHO_HUB_CHANNEL"

// Parse is the channel a word names: false for one that names none.
func Parse(s string) (Channel, bool) {
	switch c := Channel(s); c {
	case Beta, Stable:
		return c, true
	}
	return "", false
}

// Get is the channel hub.db (ctx, the application's) keeps: Default when it keeps none, or one it does not know.
func Get(ctx context.Context) (Channel, error) {
	v, ok, err := store.GetMeta(ctx, MetaKey)
	if err != nil {
		return Default, err
	}
	if c, known := Parse(v); ok && known {
		return c, nil
	}
	return Default, nil
}

// Set keeps the channel in hub.db.
func Set(ctx context.Context, c Channel) error {
	if _, ok := Parse(string(c)); !ok {
		return errors.New("チャネルは beta か stable です。")
	}
	return store.SetMeta(ctx, MetaKey, string(c))
}

// PendingFile is where `gasho-hub install` leaves the channel for the Gasho server of dbFile to take in.
func PendingFile(dbFile string) string {
	return filepath.Join(filepath.Dir(dbFile), "hub-release-channel")
}

// SetPending leaves c for the Gasho server of dbFile to take in as it starts.
func SetPending(dbFile string, c Channel) error {
	if _, ok := Parse(string(c)); !ok {
		return errors.New("GASHO_HUB_CHANNEL は beta か stable です。")
	}
	file := PendingFile(dbFile)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(string(c)+"\n"), 0o644)
}

// TakePending keeps in hub.db (ctx) the channel `gasho-hub install` left for dbFile's Gasho server, if it left one,
// and removes the file; the channel it took, or "" for none. A file that names no channel is removed all the same.
func TakePending(ctx context.Context, dbFile string) (Channel, error) {
	file := PendingFile(dbFile)
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	c, ok := Parse(strings.TrimSpace(string(data)))
	if ok {
		if err := Set(ctx, c); err != nil {
			return "", err
		}
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return c, nil
}
