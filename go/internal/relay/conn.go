// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// conn is one connection: a working server's gasho-daemon, a browser or a gasho-senju. Its machine is the event loop's;
// its queue is shared with its writer.
type conn struct {
	ws     *websocket.Conn
	daemon bool
	// senju is a gasho-senju's connection; senjuDevice its device once it said hello. senjuTold: a gasho-daemon was told
	// the Senjus, as it said it handles them (senju.go).
	senju       bool
	senjuDevice string
	senjuTold   bool
	// remote is where it came from, and who what the log calls it, once it is known who it is. turnedAway: it was
	// closed for its hello (turnAway).
	remote     string
	who        string
	turnedAway bool
	// machine is the working server's id once it said hello; device is the browser's, deviceName its name.
	machine    string
	device     string
	deviceName string
	// latestOperations is a browser that asked for the latest operations only (/ws/client?operations=latest): it counts
	// the instructions from the times of them it is sent (sentAt). A screen that does not ask counts them among the
	// operations, and is sent those of 48 hours (4rtofl/Gasho.Epic#45).
	latestOperations bool
	// sessionDiffs: the browser said it takes machine.sessions (sessions.go).
	sessionDiffs bool
	// sessionsTold: the gasho-daemon told its whole list of sessions (sessions) on this connection, which what it tells
	// changed (sessions.changed) is applied to. sessionsAsked: it was asked for the whole list again (sessions.get) and
	// has not told it yet. sessionIDs are every session's id in the list as it told it, and leftOutIDs those of the
	// sessions left out of it (sessionsOf), which stay left out of what changed (sessions.go).
	sessionsTold  bool
	sessionsAsked bool
	sessionIDs    []string
	leftOutIDs    map[string]bool
	// asks are the questions of the gasho-daemon's sessions told to the browsers on this connection, by their id
	// (rememberAsks).
	asks map[string]shownAsk
	// accountUsage: the browser asked for the usage of an account (usage.get with agent or account), so it reads
	// machine.usage's agent and account: it is told the usage of every account (usage.go).
	accountUsage bool
	// betaFeatures are the ids of the Beta features a gasho-daemon of before said it knows (capabilities); nil until it
	// says them, as a newer one never does. betaSent is the beta it was sent last (compat.go).
	betaFeatures []string
	betaSent     []byte
	// refused are the parts of plugins that did not run as the browser asked for what they show (views.go).
	refused map[viewPart]*refusedPart
	// monitorMachine is the working server whose load the browser watches (monitor.watch), or "". canMonitor: the
	// gasho-daemon said on this connection that it can read its load; monitorOn: it was asked to (monitor.go).
	monitorMachine string
	canMonitor     bool
	monitorOn      bool

	mu      sync.Mutex
	queue   []out
	stopped bool
	wake    chan struct{}

	// queued is the bytes handed to the writer and not written yet, terminal output with the rest: a browser's
	// connection over maxClientQueued is cut (flush). behind is set by the event loop as a message to the connection
	// was not written within writeWait, and cleared by the writer once queued is down to none: what goes to a
	// connection behind is not waited for. cut is set once it is cut.
	queued atomic.Int64
	behind atomic.Bool
	cut    atomic.Bool

	// terminalQueued is the bytes of terminal output handed to the writer and not written yet (terminal.go), and
	// outputQueued those of them that are not of a screen drawn: over maxScreenQueued and maxTerminalQueued, more is
	// dropped. drainWanted asks the writer to call drained once terminalQueued is down to terminalLowWater, for the
	// terminals whose output was dropped to be drawn again.
	terminalQueued atomic.Int64
	outputQueued   atomic.Int64
	drainWanted    atomic.Bool
	drained        func()

	// frames are the frames of browsers waiting to be written, the last one of each view only (browser.go), under mu:
	// the writer takes them, one at a time, once nothing is queued. Their bytes are not in queued. views is how many
	// views the connection has open, the event loop's: while it has one, what is sent to it is not waited for (flush),
	// as it may wait behind a frame.
	frames []frame
	views  int
}

// frame is a frame of a browser's view, waiting to be written.
type frame struct {
	view string
	text []byte
}

// out is a message to send, or the close to send (code set); written is closed once it is written (or dropped).
// terminal is set for terminal output (terminal.go): its bytes are counted in terminalQueued until written (and in
// outputQueued, unless screen is set: it is of a screen drawn), and the event loop does not wait for it. frame is the
// view a frame of a browser is of: it goes to pushFrame, not to the queue.
type out struct {
	text     []byte
	code     websocket.StatusCode
	reason   string
	terminal bool
	screen   bool
	frame    string
	written  chan struct{}
}

func (o out) done() {
	if o.written != nil {
		close(o.written)
	}
}

// push hands o to the writer; false when the connection takes nothing more (it ended, or a close was sent).
func (c *conn) push(o out) bool {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return false
	}
	c.queue = append(c.queue, o)
	c.queued.Add(int64(len(o.text)))
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return true
}

// pushFrame hands the writer a frame of a view, in place of the one of that view still waiting.
func (c *conn) pushFrame(view string, text []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped {
		return
	}
	if i := slices.IndexFunc(c.frames, func(f frame) bool { return f.view == view }); i >= 0 {
		c.frames[i].text = text
		return
	}
	c.frames = append(c.frames, frame{view, text})
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// dropFrame takes back the frame of a view still waiting.
func (c *conn) dropFrame(view string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frames = slices.DeleteFunc(c.frames, func(f frame) bool { return f.view == view })
}

// unwritten counts n bytes written (or dropped); with none left, the connection has caught up.
func (c *conn) unwritten(n int64) {
	if c.queued.Add(-n) == 0 {
		c.behind.Store(false)
	}
}

// fellBehind marks the connection behind, as a message to it took longer than writeWait; unless it caught up
// meanwhile, the writer clears it as it does.
func (c *conn) fellBehind() {
	c.behind.Store(true)
	if c.queued.Load() == 0 {
		c.behind.Store(false)
	}
}

// stop ends the writer: what is still queued is dropped.
func (c *conn) stop() {
	c.mu.Lock()
	c.stopped = true
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// write sends what is queued, in order, until stop or a close; a frame of a browser only once nothing is queued.
func (c *conn) write(ctx context.Context) {
	defer func() {
		c.mu.Lock()
		c.stopped = true
		rest := c.queue
		c.queue, c.frames = nil, nil
		c.mu.Unlock()
		for _, o := range rest {
			c.unwritten(int64(len(o.text)))
			o.done()
		}
	}()
	for {
		c.mu.Lock()
		batch, stopped := c.queue, c.stopped
		c.queue = nil
		var next []byte
		if len(batch) == 0 && !stopped && len(c.frames) > 0 {
			next = c.frames[0].text
			c.frames = slices.Delete(c.frames, 0, 1)
		}
		c.mu.Unlock()
		if next != nil {
			_ = c.ws.Write(ctx, websocket.MessageText, next)
			continue
		}
		for i, o := range batch {
			if stopped {
				c.unwritten(int64(len(o.text)))
				o.done()
				continue
			}
			if o.code != 0 {
				c.mu.Lock()
				c.stopped = true
				c.mu.Unlock()
				o.done()
				for _, rest := range batch[i+1:] {
					c.unwritten(int64(len(rest.text)))
					rest.done()
				}
				_ = c.ws.Close(o.code, o.reason)
				return
			}
			// A failed write is not retried: the connection is ending, and its reader says so.
			_ = c.ws.Write(ctx, websocket.MessageText, o.text)
			c.unwritten(int64(len(o.text)))
			o.done()
			if o.terminal {
				c.terminalWritten(o)
			}
		}
		if stopped {
			return
		}
		if len(batch) > 0 {
			// A frame may wait, or more was queued.
			continue
		}
		select {
		case <-c.wake:
		case <-ctx.Done():
			return
		}
	}
}

// terminalWritten counts terminal output written; once what is left is down to terminalLowWater, the drain asked for
// is told.
func (c *conn) terminalWritten(o out) {
	n := int64(len(o.text))
	if !o.screen {
		c.outputQueued.Add(-n)
	}
	if c.terminalQueued.Add(-n) <= terminalLowWater && c.drainWanted.CompareAndSwap(true, false) && c.drained != nil {
		c.drained()
	}
}

// Serve runs a connection that package ws took (ws.Serve).
func (h *Hub) Serve(ctx context.Context, socket *websocket.Conn, kind ws.Kind, r *http.Request) {
	c := &conn{ws: socket, daemon: kind == ws.Daemon, senju: kind == ws.Senju, wake: make(chan struct{}, 1), remote: r.RemoteAddr}
	c.drained = func() { h.enqueue(func() error { return h.onTerminalDrained(c) }) }
	if kind == ws.Client {
		device, err := h.browser(r)
		if err != nil {
			hublog.Errorf("cannot check the cookie: %v", err)
		}
		if device == nil {
			if err == nil {
				hublog.Refused(r.RemoteAddr, "the connection of a browser", "this browser is not registered")
			}
			_ = socket.Close(CloseUnauthorized, "this browser is not registered")
			return
		}
		c.device, c.deviceName = device.ID, device.Name
		c.who = named("browser", device.Name, device.ID)
		hublog.Logf("%s connected from %s", c.who, hublog.Host(c.remote))
		c.latestOperations = r.URL.Query().Get("operations") == "latest"
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	written := make(chan struct{})
	hublog.Go(func() {
		defer close(written)
		c.write(ctx)
	})
	hublog.Go(func() { pings(ctx, socket) })
	switch {
	case c.daemon:
		h.enqueue(func() error {
			h.daemonConns[c] = true
			return nil
		})
	case c.senju:
		h.enqueue(func() error {
			h.senjuConns[c] = true
			return nil
		})
	default:
		h.enqueue(func() error { return h.onClientConnect(c) })
	}
	var why string
	for {
		typ, data, err := socket.Read(ctx)
		if err != nil {
			why = endOf(err)
			break
		}
		// Text that is not UTF-8 is a frame it cannot take, as the Rust gasho-hub's WebSocket says: closed with 1007.
		// (One over the largest message is closed with 1009 by coder/websocket itself.)
		if typ == websocket.MessageText && !utf8.Valid(data) {
			who := "browser"
			if c.daemon {
				who = "daemon"
			} else if c.senju {
				who = "senju"
			}
			hublog.Warnf("%s connection error: text that is not UTF-8", who)
			why = "text that is not UTF-8"
			_ = socket.Close(websocket.StatusInvalidFramePayloadData, "")
			break
		}
		msg, raw, ok := parse(data, c.daemon)
		if !ok {
			continue
		}
		switch {
		case c.daemon:
			h.enqueue(func() error { return h.onDaemonMessage(c, msg, raw) })
		case c.senju:
			h.enqueue(func() error { return h.onSenjuMessage(c, msg) })
		default:
			h.enqueue(func() error { return h.onClientMessage(c, msg) })
		}
	}
	switch {
	case c.daemon:
		h.enqueue(func() error {
			logEnd(c, "gasho-daemon", why)
			return h.onDaemonClose(c)
		})
	case c.senju:
		h.enqueue(func() error {
			logEnd(c, "gasho-senju", why)
			return h.onSenjuClose(c)
		})
	default:
		logEnd(c, "browser", why)
		h.enqueue(func() error {
			h.onClientClose(c)
			return nil
		})
	}
	c.stop()
	cancel()
	<-written
}

// named is what the log calls a device that connected.
func named(what, name, id string) string { return fmt.Sprintf("%s %q (%s)", what, name, id) }

var versionForm = regexp.MustCompile(`^\d{1,9}(\.\d{1,9}){2}(-[0-9a-z.]{1,20})?$`)

// loggedVersion is the version that the other end says it is, when it has the form of one.
func loggedVersion(v any) string {
	if s, ok := v.(string); ok && versionForm.MatchString(s) {
		return s
	}
	return "unknown"
}

// endOf is how a connection ended, of the error of its last read: the code it was closed with, or what broke it. What the
// other end said with the code is not given: it may say anything, of a conversation too.
func endOf(err error) string {
	if closed, ok := errors.AsType[websocket.CloseError](err); ok {
		return fmt.Sprintf("closed with %d", closed.Code)
	}
	return err.Error()
}

// logEnd logs the end of a connection (why): of one that never said who it is, only now and then.
func logEnd(c *conn, what, why string) {
	switch {
	case c.who != "":
		hublog.Logf("%s disconnected: %s", c.who, why)
	case !c.turnedAway:
		hublog.Refused(c.remote, "the connection of a "+what, "it ended before its hello")
	}
}

// turnAway closes the connection of a gasho-daemon or a gasho-senju (what) for its hello, and logs why.
func (h *Hub) turnAway(c *conn, what, why string) {
	c.turnedAway = true
	hublog.Refused(c.remote, "the connection of a "+what, why)
	h.close(c, CloseInvalidCredentials, why)
}

// anotherRegistration closes a connection that said hello as another than it is: a connection is of one registration, or
// what is asked of the first would go to the other. It is over at once (gone is onDaemonClose or onSenjuClose, which does
// nothing more once the connection ends): the first is offline until it connects anew, and what the connection sent
// before it knew is dropped, as of one that is gone. Else its next hello would take the place of that new connection.
func (h *Hub) anotherRegistration(c *conn, what string, gone func(*conn) error) error {
	h.turnAway(c, what, "another registration on the same connection")
	return gone(c)
}

// pings pings the peer every heartbeat; one that did not answer within it is cut (the heartbeat of the TypeScript
// gasho-hub, which browsers are told of in the snapshot).
func pings(ctx context.Context, socket *websocket.Conn) {
	every := time.NewTicker(heartbeat)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		wait, cancel := context.WithTimeout(ctx, heartbeat)
		err := socket.Ping(wait)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				_ = socket.CloseNow()
			}
			return
		}
	}
}

func (h *Hub) browser(r *http.Request) (*store.Device, error) {
	id, token, ok := auth.ParseDeviceCookie(r.Header.Get("Cookie"))
	if !ok {
		return nil, nil
	}
	return store.VerifyDevice(h.ctx, id, token, store.Browser)
}

// parse reads a message as the TypeScript gasho-hub did (JSON.parse(String(data))): one that is not JSON is dropped;
// JSON that is not an object has no properties. A gasho-daemon's transcript.page (up to 16 MB of entries) is kept as
// it came (raw), to be relayed without decoding it.
func parse(data []byte, daemon bool) (map[string]any, map[string]json.RawMessage, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		if json.Valid(data) {
			return map[string]any{}, nil, true
		}
		return nil, nil, false
	}
	if daemon && bytes.Equal(raw["type"], []byte(`"transcript.page"`)) {
		return map[string]any{"type": "transcript.page"}, raw, true
	}
	// Terminal output is relayed as it came too, many times a second (terminal.go).
	if daemon && bytes.Equal(raw["type"], []byte(`"terminal.output"`)) {
		return map[string]any{"type": "terminal.output"}, raw, true
	}
	// A page of a log is read here, and not in the event loop (logs.go).
	if bytes.Equal(raw["type"], []byte(`"log.page"`)) {
		return readLogPage(len(data), raw), nil, true
	}
	// So is the load of a working server (monitor.go).
	if daemon && bytes.Equal(raw["type"], []byte(`"monitor"`)) {
		return map[string]any{"type": "monitor"}, raw, true
	}
	// So is a frame of a browser (browser.go).
	if daemon && bytes.Equal(raw["type"], []byte(`"browser.frame"`)) {
		return map[string]any{"type": "browser.frame"}, raw, true
	}
	// The tree of a view (up to 1 MiB) is relayed as it came too, unread (views.go).
	if daemon && bytes.Equal(raw["type"], []byte(`"plugin.view.tree"`)) {
		msg := make(map[string]any, len(raw))
		for k, v := range raw {
			if k != "tree" {
				msg[k] = decode(v)
			}
		}
		return msg, raw, true
	}
	msg := make(map[string]any, len(raw))
	for k, v := range raw {
		msg[k] = decode(v)
	}
	return msg, nil, true
}

// object writes a JSON object from its keys and values, in that order: a json.RawMessage as it is, anything else as
// JSON. It is cheaper than a map for the large pages relayed.
func object(pairs ...any) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i := 0; i+1 < len(pairs); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(encode(pairs[i]))
		b.WriteByte(':')
		switch v := pairs[i+1].(type) {
		case json.RawMessage:
			b.Write(v)
		case int64:
			b.WriteString(strconv.FormatInt(v, 10))
		default:
			b.Write(encode(v))
		}
	}
	b.WriteByte('}')
	return b.Bytes()
}
