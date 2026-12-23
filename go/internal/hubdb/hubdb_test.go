// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Gasho.Hub#4, "hub.db の版を守るテスト（CI）", for the Laravel Go gasho-hub (Gasho.Hub#13). The migrations of this
// gasho-hub must keep the two rules of "版の決まり" (hubdb.go), so that an earlier gasho-hub still opens hub.db after
// it.
//
//  1. An empty database gets the tables of schema 7, and user_version SchemaVersion (7 or above).
//  2. A hub.db as the TypeScript gasho-hub left it (the tables of tests/schema/0.28.1.json, with a row in each) keeps
//     its rows, and its user_version does not go down.
//  3. Migrating again changes nothing.
//  4. Run one at a time, no migration leaves user_version below 7 or lowers it.
//  5. Against the schema of each earlier release (tests/schema/<version>.json), a table or column that is gone or
//     changed needs min_schema raised above that release's schema.
//  6. A database whose min_schema is above SchemaVersion is refused, and left as it was.
package hubdb_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
)

type column struct {
	Name    string
	Type    string
	NotNull bool
	PK      int64
}

type schema map[string][]column

// root is the repository's folder (go test runs in the package's folder, go/internal/hubdb).
func root(t *testing.T) string {
	dir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// on runs work on the database file, inside an application on it.
func on[T any](t *testing.T, file string, work func(ctx context.Context) (T, error)) T {
	t.Helper()
	a, err := app.New(file)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	defer a.Close()
	v, err := work(a.Context(context.Background()))
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return v
}

// old is a hub.db as the TypeScript gasho-hub left it: the tables of its 0.28.1 (tests/schema/0.28.1.json), with a
// row in each, user_version 7, and no migrations table.
func old(t *testing.T, dir string) string {
	t.Helper()
	file := filepath.Join(dir, "old.db")
	_, ts := releaseSchema(t, filepath.Join(root(t), "tests/schema/0.28.1.json"))
	on(t, file, func(ctx context.Context) (any, error) {
		for _, table := range slices.Sorted(maps.Keys(ts)) {
			var defs, values []string
			pk := map[int64]string{}
			for _, c := range ts[table] {
				def := fmt.Sprintf(`"%s" %s`, c.Name, c.Type)
				if c.NotNull {
					def += " NOT NULL"
				}
				defs = append(defs, def)
				if c.PK > 0 {
					pk[c.PK] = fmt.Sprintf(`"%s"`, c.Name)
				}
				if c.Type == "INTEGER" {
					values = append(values, "1")
				} else {
					values = append(values, "'1'")
				}
			}
			var keys []string
			for _, k := range slices.Sorted(maps.Keys(pk)) {
				keys = append(keys, pk[k])
			}
			if len(keys) > 0 {
				defs = append(defs, "PRIMARY KEY ("+strings.Join(keys, ", ")+")")
			}
			if _, err := db.Unprepared(ctx, fmt.Sprintf(`CREATE TABLE "%s" (%s)`, table, strings.Join(defs, ", "))); err != nil {
				return nil, err
			}
			if _, err := db.Unprepared(ctx, fmt.Sprintf(`INSERT INTO "%s" VALUES (%s)`, table, strings.Join(values, ", "))); err != nil {
				return nil, err
			}
		}
		_, err := db.Unprepared(ctx, "PRAGMA user_version = 7")
		return nil, err
	})
	return file
}

func tables(ctx context.Context) ([]string, error) {
	return db.Select[string](ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'migrations' ORDER BY name")
}

func schemaOf(ctx context.Context) (schema, error) {
	names, err := tables(ctx)
	if err != nil {
		return nil, err
	}
	out := schema{}
	for _, table := range names {
		rows, err := db.Select[struct {
			Name    string
			Type    string
			NotNull int64 `db:"notnull"`
			PK      int64 `db:"pk"`
		}](ctx, `SELECT name, type, "notnull", pk FROM pragma_table_info(?) ORDER BY cid`, table)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[table] = append(out[table], column{r.Name, r.Type, r.NotNull == 1, r.PK})
		}
	}
	return out, nil
}

func counts(ctx context.Context) (map[string]int64, error) {
	names, err := tables(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, table := range names {
		n, err := db.SelectOne[int64](ctx, fmt.Sprintf(`SELECT count(*) FROM "%s"`, table))
		if err != nil {
			return nil, err
		}
		out[table] = n
	}
	return out, nil
}

func minSchema(ctx context.Context) (int64, error) {
	values, err := db.Select[string](ctx, "SELECT value FROM meta WHERE key = 'min_schema'")
	if err != nil || len(values) == 0 {
		return 0, err
	}
	n, _ := strconv.ParseInt(values[0], 10, 64)
	return n, nil
}

// releaseSchema is the schema of an earlier release, from tests/schema/<version>.json.
func releaseSchema(t *testing.T, file string) (int64, schema) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Schema int64 `json:"schema"`
		Tables map[string][]struct {
			Name    string `json:"name"`
			Type    string `json:"type"`
			NotNull bool   `json:"notnull"`
			PK      int64  `json:"pk"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	out := schema{}
	for table, columns := range v.Tables {
		for _, c := range columns {
			out[table] = append(out[table], column(c))
		}
	}
	return v.Schema, out
}

func migrate(ctx context.Context) (int, error) { return hubdb.Migrate(ctx, migrations.All) }

func TestAnEmptyDatabaseGetsTheTablesOfSchema7(t *testing.T) {
	file := filepath.Join(t.TempDir(), "empty.db")
	type got struct {
		version int64
		schema  schema
	}
	g := on(t, file, func(ctx context.Context) (got, error) {
		if _, err := migrate(ctx); err != nil {
			return got{}, err
		}
		version, err := hubdb.UserVersion(ctx)
		if err != nil {
			return got{}, err
		}
		s, err := schemaOf(ctx)
		return got{version, s}, err
	})
	if hubdb.SchemaVersion < 7 {
		t.Fatalf("SchemaVersion %d is below 7", hubdb.SchemaVersion)
	}
	if g.version != hubdb.SchemaVersion {
		t.Fatalf("user_version %d, want %d", g.version, hubdb.SchemaVersion)
	}
	_, ts := releaseSchema(t, filepath.Join(root(t), "tests/schema/0.28.1.json"))
	for table, columns := range ts {
		got := g.schema[table]
		if len(got) < len(columns) || !reflect.DeepEqual(got[:len(columns)], columns) {
			t.Errorf("table %s as the TypeScript gasho-hub 0.28.1 makes it: got %v, want %v", table, got, columns)
			continue
		}
		// A column added after them may be empty: the rows an earlier gasho-hub writes do not have it.
		for _, c := range got[len(columns):] {
			if c.NotNull || c.PK > 0 {
				t.Errorf("column %s.%s, added to a table of the TypeScript gasho-hub, may not be empty", table, c.Name)
			}
		}
	}
}

func TestAHubDBOfTheTypeScriptGashoHubKeepsItsRowsAndItsVersion(t *testing.T) {
	file := old(t, t.TempDir())
	// A record of an operation, whose event the column event of events (schema 8) reads for its index.
	on(t, file, func(ctx context.Context) (any, error) {
		_, err := db.Exec(ctx, `INSERT INTO events (at, data) VALUES (2, '{"event":"Gasho:session.input","at":2}')`)
		return nil, err
	})
	type state struct {
		version int64
		counts  map[string]int64
	}
	read := func(ctx context.Context) (state, error) {
		version, err := hubdb.UserVersion(ctx)
		if err != nil {
			return state{}, err
		}
		c, err := counts(ctx)
		return state{version, c}, err
	}
	before := on(t, file, read)
	var ran int
	after := on(t, file, func(ctx context.Context) (state, error) {
		var err error
		if ran, err = migrate(ctx); err != nil {
			return state{}, err
		}
		return read(ctx)
	})
	if ran == 0 {
		t.Error("the migrations did not run on it")
	}
	if after.version < before.version {
		t.Errorf("user_version went down from %d to %d", before.version, after.version)
	}
	for table, n := range before.counts {
		if after.counts[table] != n {
			t.Errorf("rows of %s: %d, then %d", table, n, after.counts[table])
		}
	}
	event := on(t, file, func(ctx context.Context) (string, error) {
		return db.SelectOne[string](ctx, "SELECT event FROM events WHERE at = 2")
	})
	if event != "Gasho:session.input" {
		t.Errorf("event of the operation kept before: %q", event)
	}
}

func TestMigratingAgainChangesNothing(t *testing.T) {
	file := old(t, t.TempDir())
	type ranRow struct {
		Migration string
		Batch     int64
	}
	type state struct {
		Version int64
		Schema  schema
		Counts  map[string]int64
		Ran     []ranRow
	}
	read := func(ctx context.Context) (state, error) {
		var s state
		var err error
		if s.Version, err = hubdb.UserVersion(ctx); err != nil {
			return s, err
		}
		if s.Schema, err = schemaOf(ctx); err != nil {
			return s, err
		}
		if s.Counts, err = counts(ctx); err != nil {
			return s, err
		}
		s.Ran, err = db.Select[ranRow](ctx, "SELECT migration, batch FROM migrations ORDER BY id")
		return s, err
	}
	first := on(t, file, func(ctx context.Context) (state, error) {
		if _, err := migrate(ctx); err != nil {
			return state{}, err
		}
		return read(ctx)
	})
	var ran int
	second := on(t, file, func(ctx context.Context) (state, error) {
		var err error
		if ran, err = migrate(ctx); err != nil {
			return state{}, err
		}
		return read(ctx)
	})
	if ran != 0 {
		t.Errorf("%d migrations ran again", ran)
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("migrating again changed the database:\n%+v\n%+v", first, second)
	}
}

func TestNoMigrationLeavesUserVersionBelow7OrLowersIt(t *testing.T) {
	steps := slices.SortedFunc(slices.Values(migrations.All), func(a, b db.Migration) int { return cmp.Compare(a.Name, b.Name) })
	if len(steps) == 0 {
		t.Fatal("no migrations")
	}
	oldFile := old(t, t.TempDir())
	for _, file := range []string{filepath.Join(t.TempDir(), "empty.db"), oldFile} {
		last := on(t, file, hubdb.UserVersion)
		for k := 1; k <= len(steps); k++ {
			version := on(t, file, func(ctx context.Context) (int64, error) {
				if _, err := (db.Migrator{DB: db.From(ctx), Migrations: steps[:k]}).Migrate(ctx); err != nil {
					return 0, err
				}
				return hubdb.UserVersion(ctx)
			})
			if version < 7 {
				t.Errorf("%s: user_version %d after %d migrations", file, version, k)
			}
			if version < last {
				t.Errorf("%s: user_version went down from %d to %d", file, last, version)
			}
			last = version
		}
	}
}

func TestATableOrColumnGoneOrChangedNeedsMinSchemaRaised(t *testing.T) {
	file := filepath.Join(t.TempDir(), "schema.db")
	type got struct {
		schema schema
		min    int64
	}
	g := on(t, file, func(ctx context.Context) (got, error) {
		if _, err := migrate(ctx); err != nil {
			return got{}, err
		}
		s, err := schemaOf(ctx)
		if err != nil {
			return got{}, err
		}
		m, err := minSchema(ctx)
		return got{s, m}, err
	})
	releases, err := filepath.Glob(filepath.Join(root(t), "tests/schema/*.json"))
	if err != nil || len(releases) == 0 {
		t.Fatalf("tests/schema has no release (%v)", err)
	}
	slices.Sort(releases)
	for _, release := range releases {
		releaseVersion, then := releaseSchema(t, release)
		var changes []string
		for table, columns := range then {
			current, ok := g.schema[table]
			if !ok {
				changes = append(changes, "table "+table+" is gone")
				continue
			}
			for _, c := range columns {
				i := slices.IndexFunc(current, func(n column) bool { return n.Name == c.Name })
				switch {
				case i < 0:
					changes = append(changes, fmt.Sprintf("column %s.%s is gone", table, c.Name))
				case current[i] != c:
					changes = append(changes, fmt.Sprintf("column %s.%s changed: %v → %v", table, c.Name, c, current[i]))
				}
			}
		}
		if len(changes) > 0 && g.min <= releaseVersion {
			t.Errorf("%s: the release with schema %d would open this hub.db and not know what changed (%s); write min_schema above %d in meta, or keep what it reads",
				release, releaseVersion, strings.Join(changes, "; "), releaseVersion)
		}
	}
}

func TestADatabaseOnlyANewerGashoHubMayOpenIsRefusedAndLeftAsItWas(t *testing.T) {
	file := old(t, t.TempDir())
	newer := hubdb.SchemaVersion + 1
	type state struct {
		Schema schema
		Counts map[string]int64
	}
	read := func(ctx context.Context) (state, error) {
		s, err := schemaOf(ctx)
		if err != nil {
			return state{}, err
		}
		c, err := counts(ctx)
		return state{s, c}, err
	}
	before := on(t, file, func(ctx context.Context) (state, error) {
		if _, err := db.Exec(ctx, "INSERT OR REPLACE INTO meta (key, value) VALUES ('min_schema', ?)", strconv.Itoa(newer)); err != nil {
			return state{}, err
		}
		if _, err := db.Unprepared(ctx, fmt.Sprintf("PRAGMA user_version = %d", newer)); err != nil {
			return state{}, err
		}
		return read(ctx)
	})
	refused := on(t, file, func(ctx context.Context) (error, error) {
		_, err := migrate(ctx)
		return err, nil
	})
	if refused == nil {
		t.Fatal("a database with min_schema above this gasho-hub's schema was opened")
	}
	if want := fmt.Sprintf("schema %d 以上の新しい Gasho サーバーでしか開けません", newer); !strings.Contains(refused.Error(), want) {
		t.Fatalf("%v", refused)
	}
	if after := on(t, file, read); !reflect.DeepEqual(before, after) {
		t.Fatalf("refusing it changed the database:\n%+v\n%+v", before, after)
	}
}
