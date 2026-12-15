// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"errors"
	"testing"
)

// Failing writes are logged at once, then a line a minute at most; their working again is logged only after a line
// said they failed. Browsers are told as the failures begin, with each line, and as they end.
func TestFailingWritesAreLoggedOnceAMinuteAtMost(t *testing.T) {
	full := errors.New("database or disk is full")
	var w dbWrites
	for i, c := range []struct {
		at   int64 // 0: a write that worked
		line string
		tell bool
	}{
		{1_000, "hub.db: cannot write events: database or disk is full", true},
		{2_000, "", false},
		{61_000, "hub.db: cannot write events: database or disk is full (2 writes failed since the last line)", true},
		{0, "hub.db: writes work again", true},
		// Again within the minute: not logged, and so neither is its end.
		{62_000, "", true},
		{0, "", true},
		{0, "", false},
	} {
		var line string
		var tell bool
		if c.at != 0 {
			line, tell = w.failed(c.at, "events", full)
		} else {
			line, tell = w.worked("events")
		}
		if line != c.line || tell != c.tell {
			t.Errorf("%d: %q %v", i, line, tell)
		}
	}
	if w.info() != nil {
		t.Errorf("info: %v", w.info())
	}
}

// A write that works ends only the failures of its own table: on a full disk an UPDATE in place can work while an
// INSERT fails, and the failures shown are not to come and go with it. They end, and browsers are told so, once each
// table that failed is written again; since is when the writes still failing began.
func TestAWriteThatWorksEndsOnlyTheFailuresOfItsTable(t *testing.T) {
	full := errors.New("database or disk is full")
	var w dbWrites
	if line, tell := w.failed(1_000, "events", full); line == "" || !tell {
		t.Fatalf("events: %q %v", line, tell)
	}
	// Another table that works, and one that begins to fail.
	if line, tell := w.worked("devices"); line != "" || tell {
		t.Fatalf("devices: %q %v", line, tell)
	}
	if line, tell := w.failed(2_000, "notifications", errors.New("disk I/O error")); line != "" || !tell {
		t.Fatalf("notifications: %q %v", line, tell)
	}
	if got := w.info(); got["since"] != int64(1_000) || got["at"] != int64(2_000) || got["error"] != "disk I/O error" {
		t.Fatalf("info: %v", got)
	}
	// The events are written again: the notifications still fail, since they began.
	if line, tell := w.worked("events"); line != "" || tell {
		t.Fatalf("events again: %q %v", line, tell)
	}
	if got := w.info(); got["since"] != int64(2_000) || got["at"] != int64(2_000) {
		t.Fatalf("info: %v", got)
	}
	if line, tell := w.failed(3_000, "notifications", full); line != "" || tell {
		t.Fatalf("notifications again: %q %v", line, tell)
	}
	if got := w.info(); got["since"] != int64(2_000) || got["at"] != int64(3_000) || got["error"] != "database or disk is full" {
		t.Fatalf("info: %v", got)
	}
	if line, tell := w.worked("notifications"); line != "hub.db: writes work again (2 more failed before)" || !tell {
		t.Fatalf("all again: %q %v", line, tell)
	}
	if w.info() != nil {
		t.Fatalf("info: %v", w.info())
	}
}
