package relay

import (
	"errors"
	"fmt"
	"time"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// writeLogEvery is how often failing writes to hub.db are logged at most, after the first.
const writeLogEvery = time.Minute

// dbWrites is how the writes the relay goes on without have gone: what it keeps of what passes through it (working
// servers as last seen, when a device was last seen, events, notifications and what was read of them, token days). Lost,
// they are not missed until the Gasho server restarts, so the relay sends and relays all the same; browsers are told
// that writes fail (ServerInfo.dbWriteFailed) until one works again.
type dbWrites struct {
	// since is when the writes began to fail (0 while they work); at and err are the last failure's.
	since, at int64
	err       string
	// unlogged is the failures since the last line of the log, loggedAt when that line was written, and logged
	// whether one was written since the writes last worked: only then is their working again logged.
	unlogged int
	loggedAt int64
	logged   bool
}

// failed takes a write of what (its table) that failed at t: the line to log ("" for none), and whether browsers are to
// be told (as the failures begin, and with each line of the log).
func (w *dbWrites) failed(t int64, what string, err error) (string, bool) {
	began := w.since == 0
	if began {
		w.since = t
	}
	w.at = t
	// The database's own error, without the statement (on lines of its own) that QueryError adds: what says enough.
	var q *db.QueryError
	if errors.As(err, &q) {
		err = q.Err
	}
	w.err = jsSlice(err.Error(), 300)
	w.unlogged++
	if w.loggedAt != 0 && t-w.loggedAt < writeLogEvery.Milliseconds() {
		return "", began
	}
	line := fmt.Sprintf("hub.db: cannot write %s: %s", what, w.err)
	if w.unlogged > 1 {
		line += fmt.Sprintf(" (%d writes failed since the last line)", w.unlogged)
	}
	w.unlogged, w.loggedAt, w.logged = 0, t, true
	return line, true
}

// worked takes a write that worked: the line to log, and whether browsers are to be told (the failures are over).
func (w *dbWrites) worked() (string, bool) {
	if w.since == 0 {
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

// info is ServerInfo.dbWriteFailed: nil while writes work.
func (w *dbWrites) info() map[string]any {
	if w.since == 0 {
		return nil
	}
	return map[string]any{"since": w.since, "at": w.at, "error": w.err}
}

// kept takes how a write the relay goes on without went (what: its table).
func (h *Hub) kept(what string, err error) {
	var line string
	var tell bool
	if err != nil {
		line, tell = h.writes.failed(now(), what, err)
	} else {
		line, tell = h.writes.worked()
	}
	if line != "" {
		hublog.Log(line)
	}
	if tell {
		if err := h.broadcastServer(); err != nil {
			hublog.Logf("relay error %v", err)
		}
	}
}
