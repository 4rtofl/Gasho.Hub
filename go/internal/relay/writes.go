// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// writeLogEvery is how often failing writes to hub.db are logged at most, after the first.
const writeLogEvery = time.Minute

// dbWrites is how the writes the relay goes on without have gone: what it keeps of what passes through it (working
// servers as last seen, when a device was last seen, events, notifications and what was read of them, token days). Lost,
// they are not missed until the Gasho server restarts, so the relay sends and relays all the same; browsers are told
// that writes fail (ServerInfo.dbWriteFailed) until each kind of write that failed works again.
//
// Each kind (its table) is followed on its own: on a full disk a small UPDATE in place can work while an INSERT, which
// takes new pages, fails, and one working says nothing of the other (4rtofl/Gasho.Epic#40).
type dbWrites struct {
	// failing is, by table, the writes that fail: until a write of the same table works again.
	failing map[string]*failure
	// unlogged is the failures since the last line of the log, loggedAt when that line was written, and logged
	// whether one was written since all writes last worked: only then is their working again logged.
	unlogged int
	loggedAt int64
	logged   bool
}

// failure is how the writes of a table fail: since when, and the last failure's time and error.
type failure struct {
	since, at int64
	err       string
}

// failed takes a write of what (its table) that failed at t: the line to log ("" for none), and whether browsers are to
// be told (as the writes of a table begin to fail, and with each line of the log).
func (w *dbWrites) failed(t int64, what string, err error) (string, bool) {
	if w.failing == nil {
		w.failing = map[string]*failure{}
	}
	f := w.failing[what]
	began := f == nil
	if began {
		f = &failure{since: t}
		w.failing[what] = f
	}
	f.at = t
	f.err = dbError(err)
	w.unlogged++
	if w.loggedAt != 0 && t-w.loggedAt < writeLogEvery.Milliseconds() {
		return "", began
	}
	line := fmt.Sprintf("hub.db: cannot write %s: %s", what, f.err)
	if w.unlogged > 1 {
		line += fmt.Sprintf(" (%d writes failed since the last line)", w.unlogged)
	}
	w.unlogged, w.loggedAt, w.logged = 0, t, true
	return line, true
}

// worked takes a write of what (its table) that worked: the line to log, and whether browsers are to be told (the
// failures are over). The writes of other tables that fail still fail.
func (w *dbWrites) worked(what string) (string, bool) {
	if w.failing[what] == nil {
		return "", false
	}
	delete(w.failing, what)
	if len(w.failing) > 0 {
		return "", false
	}
	line := ""
	if w.logged {
		line = "hub.db: writes work again"
		if w.unlogged > 0 {
			line += fmt.Sprintf(" (%d more failed before)", w.unlogged)
		}
	}
	*w = dbWrites{loggedAt: w.loggedAt}
	return line, true
}

// info is ServerInfo.dbWriteFailed: nil while writes work; else since when writes fail (those failing the longest), and
// the last failure's time and error.
func (w *dbWrites) info() map[string]any {
	if len(w.failing) == 0 {
		return nil
	}
	var since int64
	var last *failure
	for _, what := range slices.Sorted(maps.Keys(w.failing)) {
		f := w.failing[what]
		if since == 0 || f.since < since {
			since = f.since
		}
		if last == nil || f.at > last.at {
			last = f
		}
	}
	return map[string]any{"since": since, "at": last.at, "error": last.err}
}

// dbError is the database's own error, without the statement (on lines of its own) that QueryError adds: what says
// enough.
func dbError(err error) string {
	var q *db.QueryError
	if errors.As(err, &q) {
		err = q.Err
	}
	return jsSlice(err.Error(), 300)
}

// notSaved answers a browser's request whose choice hub.db could not keep: what was not kept, and the database's own
// error (4rtofl/Gasho.Epic#450). Until then the request went unanswered, and the screen told of a time-out.
func notSaved(what string, err error) map[string]any { return failed(whyNotSaved(what, err)) }

// whyNotSaved is what notSaved says, for the answers that are not a server.result.
func whyNotSaved(what string, err error) string {
	return fmt.Sprintf("%sを保存できませんでした（hub.db に書き込めません：%s）。", what, dbError(err))
}

// kept takes how a write the relay goes on without went (what: its table).
func (h *Hub) kept(what string, err error) {
	var line string
	var tell bool
	if err != nil {
		line, tell = h.writes.failed(now(), what, err)
	} else {
		line, tell = h.writes.worked(what)
	}
	if line != "" && err != nil {
		hublog.Warn(line)
	} else if line != "" {
		hublog.Log(line)
	}
	if tell {
		if err := h.broadcastServer(); err != nil {
			hublog.Errorf("relay error %v", err)
		}
	}
}
