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
			line, tell = w.worked()
		}
		if line != c.line || tell != c.tell {
			t.Errorf("%d: %q %v", i, line, tell)
		}
	}
	if w.info() != nil {
		t.Errorf("info: %v", w.info())
	}
}
