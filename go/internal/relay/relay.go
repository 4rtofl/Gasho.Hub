// Package relay is the WebSocket relay of gasho-hub (the Hub class of hub.ts of the TypeScript gasho-hub, 4rtofl/Gasho
// 3cbef57; src/relay/ of the Rust one): working servers' gasho-daemons on /ws/daemon, browsers on /ws/client. It runs
// on the connections package ws takes, and reaches hub.db through the application's context (package store).
//
// What one connection says is taken one message at a time, under one lock over the relay's state, as the TypeScript
// gasho-hub's single thread took it; what it sends goes to each connection's own queue, which its writer empties in
// order, so that a slow peer holds up no one else.
//
// Only what measuring it needs so far (Gasho.Hub#13, tests/perf): hello and sessions of a gasho-daemon, the snapshot
// of a browser, hooks kept and handed to every browser as events, and transcript.get and transcript.page relayed.
// The heartbeat, notifications, plugins, Web Push, commands and the other requests are not here yet.
package relay

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// The close codes of the protocol.
const (
	CloseInvalidCredentials websocket.StatusCode = 4001
	CloseReplaced           websocket.StatusCode = 4002
	CloseUnauthorized       websocket.StatusCode = 4401
)

// requestTimeout is how long a request to a working server waits for its answer.
const requestTimeout = 15 * time.Second

type pending struct {
	client    *conn
	machine   json.RawMessage
	sessionID json.RawMessage
	timer     *time.Timer
}

// Hub is the relay's state.
type Hub struct {
	// ctx reaches hub.db (the application's context).
	ctx context.Context

	mu sync.Mutex
	// machines are the working servers known, in the order they became known (by name, from hub.db, first).
	machines map[string]*store.MachineState
	order    []string
	// daemons are the connections of the working servers said hello, by machine id.
	daemons map[string]*conn
	// clients are the browsers' connections.
	clients map[*conn]struct{}
	pending map[string]*pending
}

// New makes the relay, with the working servers hub.db knows.
func New(ctx context.Context) (*Hub, error) {
	h := &Hub{ctx: ctx, machines: map[string]*store.MachineState{}, daemons: map[string]*conn{}, clients: map[*conn]struct{}{}, pending: map[string]*pending{}}
	machines, err := store.LoadMachines(ctx)
	if err != nil {
		return nil, err
	}
	for _, m := range machines {
		h.machines[m.ID] = m
		h.order = append(h.order, m.ID)
	}
	return h, nil
}

// Serve runs a connection that package ws took (ws.Serve).
func (h *Hub) Serve(ctx context.Context, socket *websocket.Conn, kind ws.Kind, r *http.Request) {
	c := &conn{ws: socket, daemon: kind == ws.Daemon, wake: make(chan struct{}, 1)}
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
	}
	written := make(chan struct{})
	go func() {
		defer close(written)
		c.write(ctx)
	}()
	h.handle(func() error { return h.open(c) })
	for {
		typ, data, err := socket.Read(ctx)
		if err != nil {
			break
		}
		_ = typ
		msg, ok := parse(data)
		if !ok {
			continue
		}
		if c.daemon {
			h.handle(func() error { return h.onDaemonMessage(c, msg) })
		} else {
			h.handle(func() error { return h.onClientMessage(c, msg) })
		}
	}
	h.handle(func() error { return h.closed(c) })
	c.stop()
	<-written
}

// handle runs one thing the relay takes, under its lock; what fails is logged.
func (h *Hub) handle(f func() error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := f(); err != nil {
		hublog.Logf("relay: %v", err)
	}
}

func (h *Hub) browser(r *http.Request) (*store.Device, error) {
	id, token, ok := auth.ParseDeviceCookie(r.Header.Get("Cookie"))
	if !ok {
		return nil, nil
	}
	return store.VerifyDevice(h.ctx, id, token, store.Browser)
}

func (h *Hub) open(c *conn) error {
	if c.daemon {
		return nil
	}
	if err := store.TouchDevice(h.ctx, c.device, now()); err != nil {
		return err
	}
	notifications, err := store.RecentNotifications(h.ctx, 100)
	if err != nil {
		return err
	}
	events, err := store.RecentEvents(h.ctx, 200)
	if err != nil {
		return err
	}
	machines := make([]*store.MachineState, 0, len(h.order))
	for _, id := range h.order {
		machines = append(machines, h.machines[id])
	}
	c.send(object(
		"type", "snapshot",
		"machines", machines,
		"notifications", list(notifications),
		"events", list(events),
		"memory", json.RawMessage("{}"),
		"usage", json.RawMessage("{}"),
	))
	h.clients[c] = struct{}{}
	return nil
}

func (h *Hub) closed(c *conn) error {
	if !c.daemon {
		delete(h.clients, c)
		return nil
	}
	id := c.machine
	if id == "" || h.daemons[id] != c {
		return nil
	}
	delete(h.daemons, id)
	if m := h.machines[id]; m != nil {
		m.Connected = false
		m.LastSeen = now()
		if err := store.SaveMachine(h.ctx, m); err != nil {
			return err
		}
		h.broadcastMachine(id)
	}
	for rid, p := range h.pending {
		if machine, ok := str(p.machine); ok && machine == id {
			delete(h.pending, rid)
			p.timer.Stop()
			h.failRequest(p, "working server との接続が切れました。")
		}
	}
	return nil
}

// ---- gasho-daemon ----

func (h *Hub) onDaemonMessage(c *conn, msg map[string]json.RawMessage) error {
	t, _ := str(msg["type"])
	if t == "hello" {
		return h.hello(c, msg)
	}
	id := c.machine
	if id == "" {
		c.close(CloseInvalidCredentials, "hello first")
		return nil
	}
	m := h.machines[id]
	if m == nil {
		return nil
	}
	m.LastSeen = now()
	switch t {
	case "sessions":
		if !isSessionList(msg["sessions"]) {
			return nil
		}
		m.Sessions = msg["sessions"]
		if err := store.SaveMachine(h.ctx, m); err != nil {
			return err
		}
		h.broadcastMachine(id)
	case "hook":
		return h.hook(id, msg["event"])
	case "transcript.page":
		rid, ok := str(msg["requestId"])
		if !ok {
			return nil
		}
		p := h.pending[rid]
		if p == nil {
			return nil
		}
		delete(h.pending, rid)
		p.timer.Stop()
		out := make([]any, 0, 2*len(msg)+4)
		out = append(out, "type", "transcript.page", "machine", id)
		for k, v := range msg {
			if k != "type" && k != "requestId" && k != "machine" {
				out = append(out, k, v)
			}
		}
		p.client.send(object(out...))
	}
	return nil
}

func (h *Hub) hello(c *conn, msg map[string]json.RawMessage) error {
	var device *store.Device
	id, ok1 := str(msg["machineId"])
	token, ok2 := str(msg["token"])
	if ok1 && ok2 {
		var err error
		if device, err = store.VerifyDevice(h.ctx, id, token, store.Machine); err != nil {
			return err
		}
	}
	if device == nil {
		c.close(CloseInvalidCredentials, "invalid credentials")
		return nil
	}
	if previous := h.daemons[device.ID]; previous != nil && previous != c {
		previous.close(CloseReplaced, "replaced by a new connection")
	}
	c.machine = device.ID
	h.daemons[device.ID] = c
	m := h.machines[device.ID]
	if m == nil {
		m = &store.MachineState{ID: device.ID, Sessions: json.RawMessage("[]")}
		h.machines[device.ID] = m
		h.order = append(h.order, device.ID)
	}
	m.Name = device.Name
	m.Connected = true
	m.LastSeen = now()
	m.DaemonVersion = nil
	if v, ok := str(msg["daemonVersion"]); ok {
		m.DaemonVersion = &v
	}
	if err := store.SaveMachine(h.ctx, m); err != nil {
		return err
	}
	if err := store.TouchDevice(h.ctx, device.ID, now()); err != nil {
		return err
	}
	c.send(object("type", "welcome"))
	h.broadcastMachine(device.ID)
	return nil
}

// hook keeps a hook event of a working server and hands it to every browser.
func (h *Hub) hook(machine string, raw json.RawMessage) error {
	var event map[string]json.RawMessage
	if json.Unmarshal(raw, &event) != nil || event == nil {
		return nil
	}
	_, ok1 := str(event["sessionId"])
	_, ok2 := str(event["event"])
	at, ok3 := finite(event["at"])
	if !ok1 || !ok2 || !ok3 {
		return nil
	}
	event["machine"], _ = json.Marshal(machine)
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if err := store.AddEvent(h.ctx, at, data); err != nil {
		return err
	}
	h.broadcast(object("type", "event", "event", json.RawMessage(data)))
	return nil
}

// ---- browsers ----

func (h *Hub) onClientMessage(c *conn, msg map[string]json.RawMessage) error {
	if _, ok := h.clients[c]; !ok {
		return nil
	}
	t, _ := str(msg["type"])
	switch t {
	case "ping":
		c.send(object("type", "pong"))
	case "transcript.get":
		h.transcriptGet(c, msg)
	}
	return nil
}

func (h *Hub) transcriptGet(c *conn, msg map[string]json.RawMessage) {
	machine, hasMachine := msg["machine"]
	sessionID, hasSession := msg["sessionId"]
	reply := func(err string) {
		out := []any{"type", "transcript.page"}
		if hasMachine {
			out = append(out, "machine", machine)
		}
		if hasSession {
			out = append(out, "sessionId", sessionID)
		}
		c.send(object(append(out, "entries", json.RawMessage("[]"), "start", 0, "total", 0, "error", err)...))
	}
	before, hasBefore := msg["before"]
	beforeOK := true
	if hasBefore {
		b, ok := safeInteger(before)
		beforeOK = ok && b >= 0
	}
	limit, ok := safeInteger(msg["limit"])
	if !ok || !beforeOK {
		reply("読む範囲の指定が正しくありません。")
		return
	}
	id, _ := str(machine)
	daemon := h.daemons[id]
	if daemon == nil {
		reply("working server がオフラインです。")
		return
	}
	rid := uuid.NewString()
	p := &pending{client: c, machine: orNull(machine), sessionID: orNull(sessionID)}
	p.timer = time.AfterFunc(requestTimeout, func() {
		h.handle(func() error {
			if h.pending[rid] == p {
				delete(h.pending, rid)
				h.failRequest(p, "working server から応答がありません。")
			}
			return nil
		})
	})
	h.pending[rid] = p
	out := []any{"type", "transcript.get", "requestId", rid}
	if hasSession {
		out = append(out, "sessionId", sessionID)
	}
	if hasBefore {
		out = append(out, "before", before)
	}
	daemon.send(object(append(out, "limit", min(max(limit, 1), 500))...))
}

func (h *Hub) failRequest(p *pending, err string) {
	p.client.send(object("type", "transcript.page", "machine", p.machine, "sessionId", p.sessionID,
		"entries", json.RawMessage("[]"), "start", 0, "total", 0, "error", err))
}

// ---- sending ----

func (h *Hub) broadcast(msg []byte) {
	for c := range h.clients {
		c.send(msg)
	}
}

func (h *Hub) broadcastMachine(id string) {
	if m := h.machines[id]; m != nil {
		h.broadcast(object("type", "machine", "machine", m))
	}
}

// ---- what messages say, as JavaScript reads them ----

// parse reads a message as the TypeScript gasho-hub did (JSON.parse(String(data))): one that is not JSON is dropped;
// JSON that is not an object has no properties.
func parse(data []byte) (map[string]json.RawMessage, bool) {
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		if json.Valid(data) {
			return map[string]json.RawMessage{}, true
		}
		return nil, false
	}
	if msg == nil {
		msg = map[string]json.RawMessage{}
	}
	return msg, true
}

// str is a string value.
func str(v json.RawMessage) (string, bool) {
	if len(v) == 0 || v[0] != '"' {
		return "", false
	}
	var s string
	return s, json.Unmarshal(v, &s) == nil
}

// finite is a number value (typeof v === "number", and finite).
func finite(v json.RawMessage) (float64, bool) {
	if len(v) == 0 || !(v[0] == '-' || v[0] >= '0' && v[0] <= '9') {
		return 0, false
	}
	var f float64
	if json.Unmarshal(v, &f) != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// safeInteger is Number.isSafeInteger.
func safeInteger(v json.RawMessage) (int64, bool) {
	f, ok := finite(v)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 9007199254740991 {
		return 0, false
	}
	return int64(f), true
}

// isSessionList is an array of objects each with a sessionId and a cwd of strings.
func isSessionList(v json.RawMessage) bool {
	var list []map[string]json.RawMessage
	if json.Unmarshal(v, &list) != nil || list == nil {
		return false
	}
	for _, s := range list {
		_, ok1 := str(s["sessionId"])
		_, ok2 := str(s["cwd"])
		if s == nil || !ok1 || !ok2 {
			return false
		}
	}
	return true
}

func orNull(v json.RawMessage) json.RawMessage {
	if len(v) == 0 {
		return json.RawMessage("null")
	}
	return v
}

func list(items []json.RawMessage) json.RawMessage {
	if len(items) == 0 {
		return json.RawMessage("[]")
	}
	b, _ := json.Marshal(items)
	return b
}

func now() int64 { return auth.NowMs() }
