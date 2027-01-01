// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"testing"
	"time"

	"go.laravel.com/db"
)

// seen is the files of dir with their contents and times of change.
func seen(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		at := info.ModTime().Format(time.RFC3339Nano)
		if runtime.GOOS == "windows" {
			// Of a file that is open, Windows says the time of its last write later.
			at = ""
		}
		got[e.Name()] = at + " " + string(data)
	}
	return got
}

func names(m map[string]string) []string {
	var n []string
	for k := range m {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

func copied(t *testing.T, file, to string) {
	t.Helper()
	ro, err := ReadOnly(file)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if err := CopyFrom(context.Background(), ro, to); err != nil {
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

// same says whether the files keep their contents and times of change.
func same(t *testing.T, before, after map[string]string, files ...string) {
	t.Helper()
	for _, f := range files {
		if b, ok := before[f]; !ok || after[f] != b {
			t.Errorf("%s changed", f)
		}
	}
}

func TestTheDatabaseIsCopiedReadOnlyAndLeftAsItWas(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hub")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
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
	out := t.TempDir()

	// Kept open, as the running Gasho server keeps it: hub.db and its -wal stay as they are, nothing is checkpointed.
	// (-shm is shared memory: any reader of a WAL database, read only or not, marks there what it reads.)
	before := seen(t, dir)
	if n := names(before); !reflect.DeepEqual(n, []string{"hub.db", "hub.db-shm", "hub.db-wal"}) {
		t.Fatalf("%q", n)
	}
	time.Sleep(20 * time.Millisecond)
	copied(t, file, filepath.Join(out, "it's a copy.db"))
	after := seen(t, dir)
	same(t, before, after, "hub.db", "hub.db-wal")
	if n := names(after); !reflect.DeepEqual(n, names(before)) {
		t.Errorf("%q", n)
	}

	// Closed (checkpointed, no -wal or -shm): hub.db stays as it is. A read-only connection to a WAL database makes
	// an empty -wal and a -shm to read through, and may not take them away: the next one to open it uses them.
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	before = seen(t, dir)
	if n := names(before); !reflect.DeepEqual(n, []string{"hub.db"}) {
		t.Fatalf("%q", n)
	}
	time.Sleep(20 * time.Millisecond)
	copied(t, file, filepath.Join(out, "closed.db"))
	after = seen(t, dir)
	same(t, before, after, "hub.db")
	if wal, err := os.Stat(file + "-wal"); err == nil && wal.Size() != 0 {
		t.Errorf("-wal of %d bytes", wal.Size())
	}

	// It writes nothing: neither into the database, nor a database that is not there.
	ro, err := ReadOnly(file)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if _, err := ro.Exec("INSERT INTO meta (key, value) VALUES ('x', 'y')"); err == nil {
		t.Error("wrote into the database it copies")
	}
	none, err := ReadOnly(filepath.Join(dir, "none.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer none.Close()
	if err := CopyFrom(context.Background(), none, filepath.Join(out, "none-copy.db")); err == nil {
		t.Error("copied a database that is not there")
	}
	if _, err := os.Stat(filepath.Join(dir, "none.db")); !os.IsNotExist(err) {
		t.Error("made the database it copies", err)
	}
}
