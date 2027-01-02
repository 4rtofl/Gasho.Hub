// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
)

// Gasho.Hub#469 2: the database in a user's folder with a space, Japanese and signs in its name is opened, and copied as
// an update copies it, from the running gasho-hub and read only.
func TestADatabaseInAFolderOfAnyNameIsOpenedAndCopied(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "利用者 の 100%+a'b")
	file := filepath.Join(dir, "hub.db")
	a, err := New(file)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx := a.Context(context.Background())
	if _, err := db.Exec(ctx, "INSERT INTO meta (key, value) VALUES ('k', 'v')"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the database is not at %s: %v", file, err)
	}
	ro, err := ReadOnly(file)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	for name, copy := range map[string]func(string) error{
		"running":   func(to string) error { return CopyDB(ctx, to) },
		"read only": func(to string) error { return CopyFrom(context.Background(), ro, to) },
	} {
		to := filepath.Join(dir, name+".db")
		if err := copy(to); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		c, err := ReadOnly(to)
		if err != nil {
			t.Fatal(err)
		}
		var v string
		if err := c.QueryRow("SELECT value FROM meta WHERE key = 'k'").Scan(&v); err != nil || v != "v" {
			t.Errorf("the copy (%s) has %q, %v", name, v, err)
		}
		c.Close()
	}
}
