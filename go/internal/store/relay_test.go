// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"

	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
)

// The records of operations are read through the index events_event, not by reading every event (hook events are most
// of them): a query that names the event otherwise, json_extract(data, ...) as before, would not use it.
func TestTheRecordsOfOperationsAreReadThroughTheirIndex(t *testing.T) {
	d, err := db.Open(db.Config{URL: "sqlite:" + filepath.Join(t.TempDir(), "hub.db")}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := d.Context(context.Background())
	if _, err := hubdb.Migrate(ctx, migrations.All); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{
		operationsSince:  "USING INDEX events_event (event>? AND event<?)",
		latestOperations: "USING INDEX events_event (event>? AND event<?)",
		// In the order of the index: no sorting.
		sentSince: "USING INDEX events_event (event=? AND at>?)",
	} {
		steps, err := db.Select[struct {
			ID      int64  `db:"id"`
			Parent  int64  `db:"parent"`
			NotUsed int64  `db:"notused"`
			Detail  string `db:"detail"`
		}](ctx, "EXPLAIN QUERY PLAN "+q, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for _, s := range steps {
			plan = append(plan, s.Detail)
		}
		if got := strings.Join(plan, "; "); !strings.Contains(got, want) || q == sentSince && strings.Contains(got, "TEMP B-TREE") {
			t.Errorf("%s: %v", q, plan)
		}
	}
}
