// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// 4rtofl/Gasho.Epic#932: the free pages that deleted rows left in hub.db are given back to the disk as gasho-hub
// starts, when they are many, and the rows stay as they were.
package hubdb_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
)

// opened is an application on the database file, migrated, as gasho-hub starts with it.
func opened(t *testing.T, file string) (*laravel.App, context.Context) {
	t.Helper()
	a, err := app.New(file)
	if err != nil {
		t.Fatal(err)
	}
	ran, err := app.Migrate(context.Background(), a)
	if err != nil {
		a.Close()
		t.Fatalf("%s: %d migrations ran, %v", file, ran, err)
	}
	return a, a.Context(context.Background())
}

// events writes events of about bytes bytes in all (rows of 8,000 characters, each on overflow pages), at the time at.
func events(t *testing.T, ctx context.Context, at int64, bytes int) {
	t.Helper()
	if _, err := db.Exec(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO events (at, data) SELECT ?, json_object('event', 'Stop', 'pad', hex(randomblob(4000))) FROM n`,
		bytes/8000, at); err != nil {
		t.Fatal(err)
	}
}

// fill puts in the hub.db of ctx a row to keep in machines, notifications and meta, kept bytes of events kept, and
// dropped bytes of events written and then deleted (as Prune forgets them).
func fill(t *testing.T, ctx context.Context, kept, dropped int) {
	t.Helper()
	for _, q := range []string{
		`INSERT INTO machines (id, last_seen, daemon_version, sessions) VALUES ('m1', 1765843200000, '1.92.0', '[{"id":"s1"}]')`,
		`INSERT INTO notifications (id, at, read, data) VALUES ('n1', 1765843200000, 1, '{"title":"done"}')`,
		`INSERT INTO meta (key, value) VALUES ('shrink-test', 'kept')`,
	} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	events(t, ctx, 0, dropped)
	events(t, ctx, 1, kept)
	if _, err := db.Exec(ctx, "DELETE FROM events WHERE at = 0"); err != nil {
		t.Fatal(err)
	}
}

// rows is what hub.db holds that shrinking must not change: the rows of machines, events, notifications and meta, the
// numbers the events go on from, and user_version.
func rows(t *testing.T, ctx context.Context) map[string]string {
	t.Helper()
	got := map[string]string{}
	for table, columns := range map[string]string{
		"machines":        "id, last_seen, daemon_version, sessions",
		"events":          "id, at, data, event",
		"notifications":   "id, at, read, data",
		"meta":            "key, value",
		"sqlite_sequence": "name, seq",
	} {
		v, err := db.SelectOne[string](ctx, "SELECT json_group_array(json_array("+columns+")) FROM (SELECT * FROM "+table+" ORDER BY 1)")
		if err != nil {
			t.Fatal(err)
		}
		got[table] = v
	}
	version, err := hubdb.UserVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got["user_version"] = strconv.FormatInt(version, 10)
	return got
}

type pages struct{ count, free, size int64 }

func pagesOf(t *testing.T, ctx context.Context) pages {
	t.Helper()
	var p pages
	for q, v := range map[string]*int64{"PRAGMA page_count": &p.count, "PRAGMA freelist_count": &p.free, "PRAGMA page_size": &p.size} {
		n, err := db.SelectOne[int64](ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		*v = n
	}
	return p
}

func sizeOf(t *testing.T, file string) int64 {
	t.Helper()
	info, err := os.Stat(file)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// A hub.db whose free pages are more than half of it and more than 16 MB is shrunk: its free pages go down to 10% or
// less, its write-ahead log is emptied, its rows stay, and it opens again as before.
func TestManyFreePagesAreGivenBackAndTheRowsStay(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hub.db")
	a, ctx := opened(t, file)
	fill(t, ctx, 200_000, 20_000_000)
	before := pagesOf(t, ctx)
	if before.free*2 <= before.count || before.free*before.size <= 16<<20 {
		t.Fatalf("the hub.db of the test has too few free pages: %+v", before)
	}
	want := rows(t, ctx)

	freed, err := hubdb.Shrink(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if wal := sizeOf(t, file+"-wal"); wal != 0 {
		t.Errorf("the write-ahead log kept %d bytes after VACUUM", wal)
	}
	after := pagesOf(t, ctx)
	if after.free*10 > after.count {
		t.Errorf("free pages after: %d of %d, more than 10%%", after.free, after.count)
	}
	if freed != (before.count-after.count)*before.size || freed <= 16<<20 {
		t.Errorf("said %d bytes given back; pages %d -> %d of %d bytes", freed, before.count, after.count, before.size)
	}
	if size := sizeOf(t, file); size != after.count*after.size {
		t.Errorf("hub.db is %d bytes, want %d (%d pages)", size, after.count*after.size, after.count)
	}
	if got := rows(t, ctx); !reflect.DeepEqual(got, want) {
		t.Errorf("the rows changed:\n got %.300v\nwant %.300v", got, want)
	}

	// Opened again, as the next start (or the version before, gone back to) opens it.
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	again, againCtx := opened(t, file)
	defer again.Close()
	if got := rows(t, againCtx); !reflect.DeepEqual(got, want) {
		t.Errorf("the rows changed, opened again:\n got %.300v\nwant %.300v", got, want)
	}
	// The next start leaves it.
	if freed, err := hubdb.Shrink(againCtx); freed != 0 || err != nil {
		t.Errorf("shrunk again: %d bytes, %v", freed, err)
	}
}

// A hub.db with few free pages (half of it or less, or 16 MB or less) is left as it is: VACUUM writes the whole
// database again, which is not worth it for them.
func TestFewFreePagesAreLeft(t *testing.T) {
	for _, c := range []struct {
		name          string
		kept, dropped int
		is            func(p pages) bool // what the free pages of the hub.db of the test are
	}{
		{"half or less", 24_000_000, 19_000_000, func(p pages) bool { return p.free*2 <= p.count && p.free*p.size > 16<<20 }},
		{"16 MB or less", 0, 4_000_000, func(p pages) bool { return p.free*2 > p.count && p.free*p.size <= 16<<20 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, ctx := opened(t, filepath.Join(t.TempDir(), "hub.db"))
			defer a.Close()
			fill(t, ctx, c.kept, c.dropped)
			before := pagesOf(t, ctx)
			if before.free == 0 || !c.is(before) {
				t.Fatalf("the hub.db of the test is not one with free pages %s: %+v", c.name, before)
			}
			freed, err := hubdb.Shrink(ctx)
			if freed != 0 || err != nil {
				t.Fatalf("shrunk: %d bytes, %v", freed, err)
			}
			if after := pagesOf(t, ctx); after != before {
				t.Errorf("pages %+v, then %+v: VACUUM ran", before, after)
			}
		})
	}
}
