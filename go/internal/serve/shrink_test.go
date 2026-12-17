// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// 4rtofl/Gasho.Epic#932: when VACUUM fails (on a full disk, it has no room for its copy), the start goes on, and the
// log says why; hub.db is as it was, and the next start tries again. VACUUM fails here as it may not run inside a
// transaction.
func TestAShrinkThatFailsIsSaidAndTheStartGoesOn(t *testing.T) {
	a, err := app.New(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	ctx := a.Context(context.Background())
	// 20 MB of events, forgotten.
	if _, err := db.Exec(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 2500)
		INSERT INTO events (at, data) SELECT 0, json_object('pad', hex(randomblob(4000))) FROM n`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM events"); err != nil {
		t.Fatal(err)
	}
	free := func() int64 {
		t.Helper()
		n, err := db.SelectOne[int64](ctx, "PRAGMA freelist_count")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := free()

	var log bytes.Buffer
	restore := hublog.WriteTo(&log)
	defer restore()
	if err := db.Transaction(ctx, func(ctx context.Context) error {
		shrink(ctx)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "[gasho-hub] hub.db: cannot give back its free pages: ") || !strings.Contains(log.String(), "VACUUM") {
		t.Errorf("the log said: %q", log.String())
	}
	if after := free(); after != before {
		t.Errorf("free pages: %d, then %d", before, after)
	}

	// The next start gives them back.
	log.Reset()
	shrink(ctx)
	if !strings.Contains(log.String(), "[gasho-hub] hub.db: gave back ") || strings.Contains(log.String(), "cannot") {
		t.Errorf("the log said: %q", log.String())
	}
	if after := free(); after*10 > before {
		t.Errorf("free pages: %d, then %d", before, after)
	}
}
