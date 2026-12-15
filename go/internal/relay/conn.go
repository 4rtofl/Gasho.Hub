// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/beta"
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
	// the Senjus, as the Beta feature senju is enabled for it (senju.go).
	senju       bool
	senjuDevice string
	senjuTold   bool
	// machine is the working server's id once it said hello; device is the browser's.
	machine string
	device  string
	// latestOperations is a browser that asked for the latest operations only (/ws/client?operations=latest): it counts
	// the instructions from the times of them it is sent (sentAt). A screen that does not ask counts them among the
	// operations, and is sent those of 48 hours (4rtofl/Gasho.Epic#45).
	latestOperations bool
	// sessionDiffs: the browser said it takes machine.sessions (sessions.go).
	sessionDiffs bool
	// accountUsage: the browser asked for the usage of an account (usage.get with agent or account), so it reads
	// machine.usage's agent and account: it is told the usage of every account (usage.go).
	accountUsage bool
	// web is what a page said of itself for the Beta features (features: web, beta); nil until it says it. betaFeatures
	// are the ids of the Beta features a gasho-daemon said it knows (capabilities); nil until it says them. betaSent
	// is the beta it was sent last (beta.go).
	web          *beta.Part
	betaFeatures []string
	betaSent     []byte

	mu      sync.Mutex
	queue   []out
	stopped bool
	wake    chan struct{}

	// terminalQueued is the bytes of terminal output handed to the writer and not written yet (terminal.go): over
	// maxTerminalQueued, more is dropped. drainWanted asks the writer to call drained once they are down to
	// terminalLowWater, for the terminals whose output was dropped to be drawn again.
	terminalQueued atomic.Int64
	drainWanted    atomic.Bool
	drained        func()
}

// out is a message to send, or the close to send (code set); written is closed once it is written (or dropped).
// terminal is set for terminal output (terminal.go): its bytes are counted in terminalQueued until written, and the
// event loop does not wait for it.
type out struct {
	text     []byte
	code     websocket.StatusCode
	reason   string
	terminal bool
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
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
	return true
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

// write sends what is queued, in order, until stop or a close.
func (c *conn) write(ctx context.Context) {
	defer func() {
		c.mu.Lock()
		c.stopped = true
		rest := c.queue
		c.queue = nil
		c.mu.Unlock()
		for _, o := range rest {
			o.done()
		}
	}()
	for {
		c.mu.Lock()
		batch, stopped := c.queue, c.stopped
		c.queue = nil
		c.mu.Unlock()
		for i, o := range batch {
			if stopped {
				o.done()
				continue
			}
			if o.code != 0 {
				c.mu.Lock()
				c.stopped = true
				c.mu.Unlock()
				o.done()
				for _, rest := range batch[i+1:] {
					rest.done()
				}
				_ = c.ws.Close(o.code, o.reason)
				return
			}
			// A failed write is not retried: the connection is ending, and its reader says so.
			_ = c.ws.Write(ctx, websocket.MessageText, o.text)
			o.done()
			if o.terminal {
				c.terminalWritten(int64(len(o.text)))
			}
		}
		if stopped {
			return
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
func (c *conn) terminalWritten(n int64) {
	if c.terminalQueued.Add(-n) <= terminalLowWater && c.drainWanted.CompareAndSwap(true, false) && c.drained != nil {
		c.drained()
	}
}

// Serve runs a connection that package ws took (ws.Serve).
func (h *Hub) Serve(ctx context.Context, socket *websocket.Conn, kind ws.Kind, r *http.Request) {
	c := &conn{ws: socket, daemon: kind == ws.Daemon, senju: kind == ws.Senju, wake: make(chan struct{}, 1)}
	c.drained = func() { h.enqueue(func() error { return h.onTerminalDrained(c) }) }
	if kind == ws.Client {
		device, err := h.browser(r)
		if err != nil {
			hublog.Logf("cannot check the cookie: %v", err)
		}
		if device == nil {
			_ = socket.Close(CloseUnauthorized, "this browser is not registered")
			return
		}
		c.device = device.ID
		c.latestOperations = r.URL.Query().Get("operations") == "latest"
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	written := make(chan struct{})
	go func() {
		defer close(written)
		c.write(ctx)
	}()
	go pings(ctx, socket)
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
	for {
		typ, data, err := socket.Read(ctx)
		if err != nil {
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
			hublog.Logf("%s connection error: text that is not UTF-8", who)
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
		h.enqueue(func() error { return h.onDaemonClose(c) })
	case c.senju:
		h.enqueue(func() error { return h.onSenjuClose(c) })
	default:
		h.enqueue(func() error {
			h.onClientClose(c)
			return nil
		})
	}
	c.stop()
	cancel()
	<-written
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
