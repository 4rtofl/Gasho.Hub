// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The logs of gasho-daemon, gasho-senju and gasho-hub itself, read on the screens a page at a time (log.get, log.page:
// 4rtofl/Gasho.Epic#2233, docs/logs.md). Whose log it is reads it, and looks for what the query asks for; the relay
// passes the query on and the page back, to the screen that asked alone.
//
// Nothing here is logged, neither what was asked for nor why it was refused: each page would add to what is read.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

const (
	// maxLogLines is the most lines of a page; a limit outside 1 to this is taken as the nearest.
	maxLogLines = 500
	// maxLogSought is the most characters that are looked for, and maxLogCursor how long a cursor is at most (those of
	// gasho-log are far shorter).
	maxLogSought = 200
	maxLogCursor = 200
	// maxLogPage is the most bytes of a page passed on, as JSON: one of 64 KiB of texts is half of it at worst, and one
	// line may be longer.
	maxLogPage = 1 << 20
	// maxLogTexts is the bytes of the texts and the sources of a page, as gasho-log counts them: without what is hidden,
	// and but for one line by itself. maxLogWaiting is how many requests for gasho-hub's own log wait while a page is read.
	maxLogTexts   = 64 << 10
	maxLogWaiting = 8
	// logKept is how long what was unzipped of gasho-hub's own log for a page is kept for the next.
	logKept = time.Minute
)

// Why no lines are sent (LogRefusal).
const (
	logOffline     = "offline"
	logUnsupported = "unsupported"
	logInvalid     = "invalid"
	logOff         = "off"
	logUnreadable  = "unreadable"
	logTimeout     = "timeout"
)

var (
	logLevels   = []string{"error", "warn", "info", "debug"}
	logRefusals = []string{logOffline, logUnsupported, logInvalid, logOff, logUnreadable, logTimeout}
)

const (
	logPageUnread = "届いたログを読めませんでした。"
	// connectedAgain is why what a connection was asked is over as another takes its place.
	connectedAgain = "接続がつなぎ直されました。もう一度試してください。"
)

// logRequest is a screen's log.get waiting for its page.
type logRequest struct {
	seq    uint64
	client *conn
	// requestID is the screen's.
	requestID any
	// peer is the connection it was passed on to; nil for gasho-hub's own log.
	peer *conn
	// limit is the most lines asked for.
	limit int
}

// logQuery is what is asked of a log (LogQuery), checked.
type logQuery struct {
	cursor, level, text string
	since, until        *int64
	limit               int
}

// logPage is a page of a log, or why there is none (LogPage).
type logPage struct {
	lines   []any
	cursor  string
	skipped int64
	// reason and why, for people, when it is refused; then there is nothing else.
	reason, why string
}

func refusedLog(reason, why string) logPage { return logPage{reason: reason, why: why} }

// ownLog is the reading of gasho-hub's own log: one page at a time, outside the event loop. Its fields are the event
// loop's, but for reader while a page is read.
type ownLog struct {
	reading bool
	// waiting are the requests to read a page for, by their id in Hub.logs, in the order they came.
	waiting []ownLogRequest
	// reader has what it unzipped last; nil once it was not used for logKept. reads is how many pages were read.
	reader *hublog.Reader
	dir    string
	reads  uint64
}

type ownLogRequest struct {
	id    string
	query hublog.Query
}

// logQueryOf reads the query of a log.get; what is the name of a part that is none, or "".
func logQueryOf(msg map[string]any) (q logQuery, what string) {
	limit, ok := safeInteger(get(msg, "limit"))
	if !ok {
		return q, "limit"
	}
	q.limit = int(min(max(limit, 1), maxLogLines))
	if v := get(msg, "cursor"); defined(v) {
		if q.cursor, ok = str(v); !ok || q.cursor == "" || len(q.cursor) > maxLogCursor {
			return q, "cursor"
		}
	}
	if v := get(msg, "level"); defined(v) {
		if !oneOf(v, logLevels) {
			return q, "level"
		}
		q.level = strOr(v)
	}
	if v := get(msg, "text"); defined(v) {
		if q.text, ok = str(v); !ok || utf8.RuneCountInString(q.text) > maxLogSought {
			return q, "text"
		}
	}
	for key, to := range map[string]**int64{"since": &q.since, "until": &q.until} {
		if v := get(msg, key); defined(v) {
			at, ok := safeInteger(v)
			if !ok {
				return q, key
			}
			*to = &at
		}
	}
	return q, ""
}

// message is the query as it is passed on: with the parts that are known alone, as a message with another is dropped.
func (q logQuery) message(id string) map[string]any {
	m := map[string]any{"type": "log.get", "requestId": id, "limit": q.limit}
	for key, v := range map[string]string{"cursor": q.cursor, "level": q.level, "text": q.text} {
		if v != "" {
			m[key] = v
		}
	}
	if q.since != nil {
		m["since"] = *q.since
	}
	if q.until != nil {
		m["until"] = *q.until
	}
	return m
}

// own is the query for gasho-hub's own log; false when its cursor is none.
func (q logQuery) own() (hublog.Query, bool) {
	own := hublog.Query{Limit: q.limit, Contains: q.text, Shown: hublog.Redact, TextBytes: maxLogTexts}
	if q.cursor != "" {
		c, err := hublog.ParseCursor(q.cursor)
		if err != nil {
			return own, false
		}
		own.Before = &c
	}
	if q.level != "" {
		// It is one of logLevels.
		_ = own.MinLevel.UnmarshalText([]byte(q.level))
	}
	if q.since != nil {
		own.Since = time.UnixMilli(*q.since)
	}
	if q.until != nil {
		own.Until = time.UnixMilli(*q.until)
	}
	return own, true
}

// logGet is a screen's log.get: passed on to whose log it is, read here, or refused.
func (h *Hub) logGet(c *conn, rid any, msg map[string]any) {
	refuse := func(reason, why string) { h.sendLogPage(c, rid, refusedLog(reason, why)) }
	q, what := logQueryOf(msg)
	if what != "" {
		refuse(logInvalid, "ログの頼みの "+what+" が正しくありません。")
		return
	}
	var peer *conn
	switch strOr(get(msg, "target")) {
	case "daemon":
		machine := strOr(get(msg, "machine"))
		m := h.machines[machine]
		peer = h.daemons[machine]
		switch {
		case m == nil:
			refuse(logInvalid, "working server が見つかりません。")
			return
		case peer == nil:
			refuse(logOffline, "この working server はオフラインです。")
			return
		case !isTrue(get(m, "canReadLogs")):
			refuse(logUnsupported, "この working server の gasho-daemon は古いため、ログを読めません。gasho-daemon を更新してください。")
			return
		}
	case "senju":
		s := h.senjus[strOr(get(msg, "device"))]
		switch {
		case s == nil:
			refuse(logInvalid, "この Senju は登録されていません。")
			return
		case s.conn == nil || !s.told:
			refuse(logOffline, senjuNotConnected)
			return
		case !s.canReadLogs:
			refuse(logUnsupported, "この Senju の gasho-senju は古いため、ログを読めません。gasho-senju を更新してください。")
			return
		}
		peer = s.conn
	case "hub":
		own, ok := q.own()
		if !ok {
			refuse(logInvalid, "ログの頼みの cursor が正しくありません。")
			return
		}
		h.ownLogGet(c, rid, own)
		return
	default:
		refuse(logInvalid, "ログを読む相手の指定が正しくありません。")
		return
	}
	h.send(peer, q.message(h.logRequested(&logRequest{client: c, requestID: rid, peer: peer, limit: q.limit})))
}

// logRequested keeps a request until it is answered, or for logWait: its id, which is told to nobody but the one
// it is passed on to.
func (h *Hub) logRequested(r *logRequest) string {
	id := newID()
	r.seq = h.nextSeq()
	h.logs[id] = r
	h.after(h.logWait, func() { h.logTimeUp(id) })
	return id
}

// logTimeUp is the time of a request up, if it is not answered.
func (h *Hub) logTimeUp(id string) {
	r := h.logs[id]
	if r == nil {
		return
	}
	why := "ログを 15 秒のあいだに読めませんでした。"
	if r.peer != nil {
		why = "ログを頼みましたが、15 秒のあいだ答えがありませんでした。"
	}
	h.logAnswer(id, refusedLog(logTimeout, why))
}

// logAnswer answers a request, if it waits, and forgets it.
func (h *Hub) logAnswer(id string, page logPage) {
	if r := h.logs[id]; r != nil {
		delete(h.logs, id)
		h.sendLogPage(r.client, r.requestID, page)
	}
}

func (h *Hub) sendLogPage(c *conn, rid any, page logPage) {
	if page.lines == nil {
		page.lines = []any{}
	}
	m := map[string]any{"type": "log.page", "requestId": rid, "lines": page.lines}
	if page.cursor != "" {
		m["cursor"] = page.cursor
	}
	if page.skipped > 0 {
		m["skipped"] = page.skipped
	}
	if page.reason != "" {
		m["reason"], m["error"] = page.reason, page.why
	}
	h.send(c, m)
}

// logPageSaid is a log.page of a gasho-daemon or a gasho-senju: taken of the connection that was asked alone.
func (h *Hub) logPageSaid(from *conn, msg map[string]any) {
	id, _ := str(get(msg, "requestId"))
	r := h.logs[id]
	if r == nil || r.peer != from {
		return
	}
	page, ok := msg["page"].(logPage)
	if !ok || len(page.lines) > r.limit {
		page = refusedLog(logUnreadable, logPageUnread)
	}
	h.logAnswer(id, page)
}

// failLogs answers what a connection that is over was asked: there will be no page.
func (h *Hub) failLogs(peer *conn, why string) {
	if peer == nil {
		return
	}
	for _, id := range h.logsOf(func(r *logRequest) bool { return r.peer == peer }) {
		h.logAnswer(id, refusedLog(logOffline, why))
	}
}

// forgetLogs forgets what a screen that is gone asked for.
func (h *Hub) forgetLogs(c *conn) {
	for _, id := range h.logsOf(func(r *logRequest) bool { return r.client == c }) {
		delete(h.logs, id)
	}
}

// logsOf is the ids of the requests that match, in the order they were made.
func (h *Hub) logsOf(match func(*logRequest) bool) []string {
	var ids []string
	for id, r := range h.logs {
		if match(r) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int { return compareSeq(h.logs[a].seq, h.logs[b].seq) })
	return ids
}

// readLogPage is the message of a log.page for the event loop, its page read where its connection is: one that is no
// page, or too large, has none.
func readLogPage(size int, raw map[string]json.RawMessage) map[string]any {
	msg := map[string]any{"type": "log.page"}
	if id, ok := raw["requestId"]; ok {
		msg["requestId"] = decode(id)
	}
	if size <= maxLogPage {
		if page, ok := logPageOf(raw); ok {
			msg["page"] = page
		}
	}
	return msg
}

// logPageOf is a page kept to the fields that are known; false when it is none.
func logPageOf(raw map[string]json.RawMessage) (page logPage, ok bool) {
	field := func(key string) any {
		if v, has := raw[key]; has {
			return decode(v)
		}
		return undefined
	}
	why, reason := field("error"), field("reason")
	if defined(why) || defined(reason) {
		page = refusedLog(logUnreadable, jsSlice(strOr(why), maxReason))
		if oneOf(reason, logRefusals) {
			page.reason = strOr(reason)
		}
		if page.why == "" {
			page.why = "ログを読めませんでした。"
		}
		return page, true
	}
	lines, ok := array(field("lines"))
	if !ok || len(lines) > maxLogLines {
		return page, false
	}
	page.lines = make([]any, len(lines))
	size := 0
	for i, l := range lines {
		at, okAt := safeInteger(get(l, "at"))
		text, okText := str(get(l, "text"))
		level, source := get(l, "level"), get(l, "source")
		if _, isString := str(source); !okAt || !okText || !oneOf(level, logLevels) || defined(source) && !isString {
			return page, false
		}
		size += len(text) + len(strOr(source))
		if len(lines) > 1 && size > maxLogTexts {
			return page, false
		}
		page.lines[i] = obj("at", at, "level", level, "source", source, "text", text)
	}
	if cursor := field("cursor"); defined(cursor) {
		if page.cursor, ok = str(cursor); !ok || page.cursor == "" || len(page.cursor) > maxLogCursor {
			return page, false
		}
	}
	if skipped := field("skipped"); defined(skipped) {
		if page.skipped, ok = safeInteger(skipped); !ok || page.skipped < 0 {
			return page, false
		}
	}
	return page, true
}

// ---- gasho-hub's own log ----

// ownLogGet has a page of gasho-hub's own log read for a screen.
func (h *Hub) ownLogGet(c *conn, rid any, query hublog.Query) {
	own := &h.ownLog
	// Those whose time was up, or whose screen is gone, wait for nothing.
	own.waiting = slices.DeleteFunc(own.waiting, func(w ownLogRequest) bool { return h.logs[w.id] == nil })
	if len(own.waiting) >= maxLogWaiting {
		h.sendLogPage(c, rid, refusedLog(logTimeout, "ログの頼みが重なっています。少し待って、もう一度試してください。"))
		return
	}
	id := h.logRequested(&logRequest{client: c, requestID: rid, limit: query.Limit})
	own.waiting = append(own.waiting, ownLogRequest{id, query})
	h.readOwnLog()
}

// readOwnLog reads the page that waits first, unless one is read.
func (h *Hub) readOwnLog() {
	own := &h.ownLog
	if own.reading {
		return
	}
	for len(own.waiting) > 0 {
		next := own.waiting[0]
		own.waiting = own.waiting[1:]
		if h.logs[next.id] == nil {
			continue
		}
		dir := hublog.Dir()
		if dir == "" {
			h.logAnswer(next.id, refusedLog(logOff, "gasho-hub は、ログをファイルに残さない設定（GASHO_HUB_RUNLOG=off）で動いています。"))
			continue
		}
		if own.reader == nil || own.dir != dir {
			own.reader, own.dir = hublog.NewReader(dir), dir
		}
		own.reading = true
		own.reads++
		reader, reads := own.reader, own.reads
		hublog.Go(func() {
			page := readOwnPage(reader, next.query)
			h.enqueue(func() error {
				own.reading = false
				if page.reason != "" {
					// It may have been left in the middle of something.
					own.reader = nil
				}
				h.logAnswer(next.id, page)
				h.readOwnLog()
				return nil
			})
			h.after(logKept, func() {
				if own.reads == reads && !own.reading {
					own.reader = nil
				}
			})
		})
		return
	}
}

// readOwnPage reads a page. A panic is that page not read, and not the end of gasho-hub (hublog.Go).
func readOwnPage(r *hublog.Reader, q hublog.Query) (page logPage) {
	defer func() {
		if recover() != nil {
			page = refusedLog(logUnreadable, "ログを読んでいるときに問題が起きました。")
		}
	}()
	found, err := r.Page(q)
	if err != nil {
		// Not with the path that the error has.
		why := "ログのファイルを読めませんでした。"
		if errors.Is(err, fs.ErrPermission) {
			why = "ログのファイルを読む権限がありません。"
		}
		return refusedLog(logUnreadable, why)
	}
	page = logPage{lines: make([]any, 0, len(found.Lines)), skipped: int64(found.Skipped)}
	for _, l := range found.Lines {
		at, err := time.Parse(time.RFC3339, l.At)
		if err != nil {
			page.skipped++
			continue
		}
		line := map[string]any{"at": at.UnixMilli(), "level": l.Level.String(), "text": l.Text}
		if l.From != "" {
			line["source"] = l.From
		}
		page.lines = append(page.lines, line)
	}
	if found.Next != nil {
		page.cursor = found.Next.String()
	}
	return page
}
