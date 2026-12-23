// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The pty terminals of sessions' folders (4rtofl/Gasho.Epic#84, Gasho.Hub#72): a plugin's web part with the permission
// terminal opens one of a session; gasho-daemon runs the shell of the session's folder (one for each folder) and
// attaches to it; the relay passes keys and sizes to gasho-daemon, and the output to the browser that opened it, and
// to no other. The messages are in docs/terminal.md.
//
// Each open is a terminal of its own, with an id of the relay's: two browsers that open the same folder have two,
// which gasho-daemon attaches to the same shell. Output is not waited for as it is written (flush), and a browser
// that falls behind loses it: once what it has still to write is under terminalLowWater again, gasho-daemon is asked
// to draw the terminal again from its screen (terminal.redraw), and the output up to that is dropped. The screen itself
// may be some MB (1,000 lines of many colors), and has more room than the output after it: dropped for its size, it
// would be asked for again and again, and never reach a slow browser whole (4rtofl/Gasho.Epic#1607).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
)

const (
	// maxTerminalQueued is the terminal output a browser's connection may have still to write, the screens drawn
	// (reset) aside; more is dropped.
	maxTerminalQueued = 1 << 20
	// maxScreenQueued is the terminal output it may have still to write, with a screen drawn; more of the screen is
	// dropped.
	maxScreenQueued = 8 << 20
	// terminalPiece is the data gasho-daemon sends in one terminal.output at most: a screen larger than that comes in
	// pieces of it (less the bytes of a character that did not fit), and a shorter last one.
	terminalPiece = 64 << 10
	// terminalLowWater is what it must be down to before the terminals whose output was dropped are drawn again.
	terminalLowWater = 256 << 10
	// maxTerminalsPerPage is the terminals one page (connection) may have open.
	maxTerminalsPerPage = 8
	// maxTerminalInput is the keys of one terminal.input (a paste), in bytes.
	maxTerminalInput = 64 << 10
	// The size of a terminal.
	minCols, maxCols = 2, 500
	minRows, maxRows = 1, 200

	terminalTooOld  = "この working server の gasho-daemon は古いため、ターミナルを開けません。gasho-daemon を更新してください。"
	terminalGone    = "working server との接続が切れました。"
	terminalRevoked = "working server の登録が外されました。"
)

// terminal is a terminal a browser opened.
type terminal struct {
	id        string
	client    *conn
	requestID string
	machine   string
	sessionID string
	plugin    string
	// opened: gasho-daemon said it is open (terminal.opened), and the browser was told.
	opened bool
	// behind: output was dropped; what comes is dropped until gasho-daemon draws it again (reset). redrawAsked: it
	// was asked to.
	behind      bool
	redrawAsked bool
	// drawing: what comes next is still of the screen that began with the last reset.
	drawing bool
}

// ---- browsers ----

// onTerminalClientMessage is terminal.open, terminal.input, terminal.resize, terminal.close and terminal.end of a
// browser.
func (h *Hub) onTerminalClientMessage(c *conn, t string, msg map[string]any) error {
	if t == "terminal.open" {
		return h.terminalOpen(c, msg)
	}
	id, _ := str(get(msg, "terminal"))
	term := h.terminals[id]
	if term == nil || term.client != c {
		return nil
	}
	daemon := h.daemons[term.machine]
	switch t {
	case "terminal.input":
		data, ok := str(get(msg, "data"))
		if !ok || data == "" || len(data) > maxTerminalInput || !term.opened || daemon == nil {
			return nil
		}
		// Not in the operations log: what is typed (passwords too) is kept nowhere.
		h.send(daemon, map[string]any{"type": "terminal.input", "terminal": id, "data": data})
	case "terminal.resize":
		cols, rows, ok := terminalSize(msg)
		if !ok || !term.opened || daemon == nil {
			return nil
		}
		h.send(daemon, map[string]any{"type": "terminal.resize", "terminal": id, "cols": cols, "rows": rows})
	case "terminal.close", "terminal.end":
		h.terminalAudit(term, "Gasho:"+t)
		h.send(daemon, map[string]any{"type": t, "terminal": id})
		if t == "terminal.close" || !term.opened {
			// Closed: nothing more goes to the browser. Ended: gasho-daemon tells every terminal of the shell
			// (terminal.exit), this one too.
			delete(h.terminals, id)
		}
	}
	return nil
}

// terminalSize is the cols and rows of a terminal.open or terminal.resize, when they are right.
func terminalSize(msg map[string]any) (int64, int64, bool) {
	cols, ok1 := safeInteger(get(msg, "cols"))
	rows, ok2 := safeInteger(get(msg, "rows"))
	if !ok1 || !ok2 || cols < minCols || cols > maxCols || rows < minRows || rows > maxRows {
		return 0, 0, false
	}
	return cols, rows, true
}

func (h *Hub) terminalOpen(c *conn, msg map[string]any) error {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return nil
	}
	machine, _ := str(get(msg, "machine"))
	reply := func(e string) error {
		h.send(c, map[string]any{"type": "terminal.opened", "requestId": rid, "machine": machine, "error": e})
		return nil
	}
	if wrong, err := h.terminalRefused(get(msg, "plugin")); err != nil || wrong != "" {
		if err != nil {
			return err
		}
		return reply(wrong)
	}
	sessionID, ok := str(get(msg, "sessionId"))
	if !ok || sessionID == "" || jsLen(sessionID) > 100 {
		return reply("セッションの指定が正しくありません。")
	}
	cols, rows, ok := terminalSize(msg)
	if !ok {
		return reply(fmt.Sprintf("端末の大きさは、幅 %d〜%d、高さ %d〜%d にしてください。", minCols, maxCols, minRows, maxRows))
	}
	daemon := h.daemons[machine]
	if daemon == nil {
		return reply("この working server はオフラインです。")
	}
	if !isTrue(get(h.machines[machine], "canTerminal")) {
		return reply(terminalTooOld)
	}
	open := 0
	for _, term := range h.terminals {
		if term.client == c {
			open++
		}
	}
	if open >= maxTerminalsPerPage {
		return reply(fmt.Sprintf("1 つの画面で開けるターミナルは %d までです。", maxTerminalsPerPage))
	}
	plugin, _ := str(get(msg, "plugin"))
	term := &terminal{id: newID(), client: c, requestID: rid, machine: machine, sessionID: sessionID, plugin: plugin}
	h.terminals[term.id] = term
	h.terminalAudit(term, "Gasho:terminal.open")
	h.after(requestTimeout, func() {
		if h.terminals[term.id] == term && !term.opened {
			delete(h.terminals, term.id)
			h.send(term.client, map[string]any{"type": "terminal.opened", "requestId": rid, "machine": machine, "error": noAnswer})
			if d := h.daemons[machine]; d != nil {
				h.send(d, map[string]any{"type": "terminal.close", "terminal": term.id})
			}
		}
	})
	h.send(daemon, map[string]any{"type": "terminal.open", "terminal": term.id, "sessionId": sessionID, "cols": cols, "rows": rows})
	return nil
}

// terminalRefused is why a plugin cannot open a terminal ("" when it can): it must be there, enabled, and have the
// permission terminal.
func (h *Hub) terminalRefused(id any) (string, error) {
	entry, ok := h.pluginEntry(id)
	if !ok || entry.Revision == nil {
		return noPlugin, nil
	}
	name := manifestString(entry.Revision.Manifest, "name")
	enabled, err := plugins.Enabled(h.ctx, entry.ID)
	if err != nil {
		return "", err
	}
	if !enabled {
		return name + " は無効になっています。", nil
	}
	if !plugins.HasPermission(entry.Revision.Manifest, "terminal") {
		return name + " には、ターミナルを開く権限（terminal）がありません。", nil
	}
	return "", nil
}

// terminalAudit records an open, close or end of a terminal in the operations log: never what is typed.
func (h *Hub) terminalAudit(term *terminal, event string) {
	name := term.plugin
	if e, ok := h.pluginEntry(term.plugin); ok {
		name = e.Name()
	}
	session := h.session(term.machine, term.sessionID)
	where := term.sessionID
	if cwd, ok := str(get(session, "cwd")); ok && cwd != "" {
		where = jsSlice(cwd, 300)
	}
	h.audit(map[string]any{
		"machine": term.machine, "sessionId": term.sessionID, "event": event, "at": now(),
		"summary": fmt.Sprintf("%s：%s (by %s via %s)", name, where, term.client.device, term.plugin),
	})
}

// onTerminalClientClose: a browser's page is gone; its terminals are closed (not in the operations log: it closed
// nothing itself). When it connects again, it opens them again, from gasho-daemon's screen.
func (h *Hub) onTerminalClientClose(c *conn) {
	for id, term := range h.terminals {
		if term.client != c {
			continue
		}
		delete(h.terminals, id)
		if d := h.daemons[term.machine]; d != nil {
			h.send(d, map[string]any{"type": "terminal.close", "terminal": id})
		}
	}
}

// ---- gasho-daemons ----

// onTerminalDaemonMessage is terminal.opened, terminal.output and terminal.exit of a gasho-daemon.
func (h *Hub) onTerminalDaemonMessage(machine, t string, msg map[string]any, raw map[string]json.RawMessage) {
	if t == "terminal.output" {
		h.terminalOutput(machine, raw)
		return
	}
	id, _ := str(get(msg, "terminal"))
	term := h.terminals[id]
	if term == nil || term.machine != machine {
		return
	}
	e := undefined
	if s, ok := str(get(msg, "error")); ok {
		e = jsSlice(s, 2000)
	}
	switch t {
	case "terminal.opened":
		if term.opened {
			return
		}
		if defined(e) {
			delete(h.terminals, id)
			h.send(term.client, map[string]any{"type": "terminal.opened", "requestId": term.requestID, "machine": machine, "error": e})
			return
		}
		term.opened = true
		h.send(term.client, map[string]any{"type": "terminal.opened", "requestId": term.requestID, "machine": machine, "terminal": id})
	case "terminal.exit":
		delete(h.terminals, id)
		if !term.opened {
			if !defined(e) {
				e = "ターミナルを開けませんでした。"
			}
			h.send(term.client, map[string]any{"type": "terminal.opened", "requestId": term.requestID, "machine": machine, "error": e})
			return
		}
		code := undefined
		if n, ok := safeInteger(get(msg, "code")); ok {
			code = n
		}
		h.send(term.client, obj("type", "terminal.exit", "terminal", id, "code", code, "error", e))
	}
}

// terminalOutput passes output on to the browser that opened the terminal, as it came, unless that browser has too
// much still to write: then it is dropped, and the terminal drawn again once it has written it.
func (h *Hub) terminalOutput(machine string, raw map[string]json.RawMessage) {
	var id string
	if json.Unmarshal(raw["terminal"], &id) != nil {
		return
	}
	term := h.terminals[id]
	data := raw["data"]
	if term == nil || term.machine != machine || !term.opened || len(data) < 2 || data[0] != '"' {
		return
	}
	reset := bytes.Equal(raw["reset"], []byte("true"))
	if term.behind && !reset {
		return
	}
	pairs := []any{"type", "terminal.output", "terminal", id, "data", data}
	if reset {
		pairs = append(pairs, "reset", true)
	}
	text := object(pairs...)
	c := term.client
	size := int64(len(text))
	screen := reset || term.drawing
	// Its data is not decoded, and as JSON is never shorter than it is: a last piece may be taken for a whole one, and
	// the output after it for the screen's until a shorter one comes, but never a whole one for the last.
	term.drawing = screen && len(data)-len(`""`) > terminalPiece-utf8.UTFMax
	full := c.outputQueued.Load()+size > maxTerminalQueued
	if screen {
		full = c.terminalQueued.Load()+size > maxScreenQueued
	}
	if full {
		term.behind = true
		term.redrawAsked = false
		h.wantDrain(c)
		return
	}
	term.behind = false
	term.redrawAsked = false
	c.terminalQueued.Add(size)
	if !screen {
		c.outputQueued.Add(size)
	}
	h.outbox = append(h.outbox, outgoing{c, out{text: text, terminal: true, screen: screen}})
}

// wantDrain asks to hear when the browser's connection has written its terminal output down to terminalLowWater.
func (h *Hub) wantDrain(c *conn) {
	c.drainWanted.Store(true)
	// Written meanwhile: its writer did not see the wish.
	if c.terminalQueued.Load() <= terminalLowWater && c.drainWanted.CompareAndSwap(true, false) {
		h.enqueue(func() error { return h.onTerminalDrained(c) })
	}
}

// onTerminalDrained: the browser has written its terminal output; its terminals that lost some are drawn again.
func (h *Hub) onTerminalDrained(c *conn) error {
	for id, term := range h.terminals {
		if term.client != c || !term.behind || term.redrawAsked {
			continue
		}
		if d := h.daemons[term.machine]; d != nil {
			term.redrawAsked = true
			h.send(d, map[string]any{"type": "terminal.redraw", "terminal": id})
		}
	}
	return nil
}

// onTerminalDaemonClose: a working server is gone (why); its terminals end, and those not open yet fail.
func (h *Hub) onTerminalDaemonClose(machine, why string) {
	for _, term := range h.terminalsSorted(func(t *terminal) bool { return t.machine == machine }) {
		delete(h.terminals, term.id)
		if term.opened {
			h.send(term.client, map[string]any{"type": "terminal.exit", "terminal": term.id, "error": why})
		} else {
			h.send(term.client, map[string]any{"type": "terminal.opened", "requestId": term.requestID, "machine": machine, "error": why})
		}
	}
}

// closeTerminalsNotAllowed closes the terminals of plugins that can no longer open them (removed, disabled, or of a
// version without the permission terminal).
func (h *Hub) closeTerminalsNotAllowed() error {
	refused := map[string]string{}
	for _, term := range h.terminalsSorted(func(*terminal) bool { return true }) {
		wrong, seen := refused[term.plugin]
		if !seen {
			var err error
			if wrong, err = h.terminalRefused(term.plugin); err != nil {
				return err
			}
			refused[term.plugin] = wrong
		}
		if wrong == "" {
			continue
		}
		delete(h.terminals, term.id)
		if d := h.daemons[term.machine]; d != nil {
			h.send(d, map[string]any{"type": "terminal.close", "terminal": term.id})
		}
		if term.opened {
			h.send(term.client, map[string]any{"type": "terminal.exit", "terminal": term.id, "error": wrong})
		} else {
			h.send(term.client, map[string]any{"type": "terminal.opened", "requestId": term.requestID, "machine": term.machine, "error": wrong})
		}
	}
	return nil
}

// terminalsSorted is the terminals that match, in a fixed order (by id), for what is sent about them to be.
func (h *Hub) terminalsSorted(match func(*terminal) bool) []*terminal {
	var out []*terminal
	for _, t := range h.terminals {
		if match(t) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b *terminal) int { return strings.Compare(a.id, b.id) })
	return out
}
