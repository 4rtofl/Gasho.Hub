// Package relay is the WebSocket relay of gasho-hub (the Hub class of hub.ts of the TypeScript gasho-hub, 4rtofl/Gasho
// 3cbef57; src/relay/ of the Rust one): working servers' gasho-daemons on /ws/daemon, browsers on /ws/client. It runs
// on the connections package ws takes, and reaches hub.db through the application's context (package store).
//
// Everything that happens (a message read, a connection opened or closed, a timer, a device revoked) is taken by one
// goroutine, one at a time, in the order it happened, as the TypeScript gasho-hub's single thread took it. What one
// event sends goes out once it is taken, in the order it was made: each message is handed to its connection's writer,
// and the next waits until it is written (or for WRITE_WAIT), so that messages reach the peers in that order across
// connections too.
//
// What other features fill in (the plugin catalog, the plugins, the latest versions, the Gasho server's own info and
// update, Web Push) comes through Sources. Not here yet (Gasho.Hub#13): the plugin messages (plugin.request,
// plugin.enable, plugin.setting, plugin.shared, plugin.install, plugin.update, plugin.remove from browsers;
// plugin.code.get, plugin.response, plugin.event and the plugin part of plugin.status from gasho-daemons). Each has a
// TODO where it plugs in. The parts of files for /media/ are read through Media (media.go).
package relay

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

// The close codes of the protocol.
const (
	CloseInvalidCredentials websocket.StatusCode = 4001
	CloseReplaced           websocket.StatusCode = 4002
	CloseUnauthorized       websocket.StatusCode = 4401
)

// PluginAPI is the plugin API this Gasho server gives (plugins.ts).
const PluginAPI = "1.21"

const (
	// writeWait is how long the relay waits for one message to be written before it goes on to the next.
	writeWait = 200 * time.Millisecond
	// heartbeat is how often connections are pinged (one that did not answer is cut), and revocations made from the
	// command line (another process) are looked for.
	heartbeat = 30 * time.Second

	requestTimeout        = 15 * time.Second
	launchTimeout         = 45 * time.Second
	inputTimeout          = 150 * time.Second
	forkTimeout           = 90 * time.Second
	renameTimeout         = 45 * time.Second
	removeTimeout         = 30 * time.Second
	worktreeRemoveTimeout = 150 * time.Second
	cloneTimeout          = 630 * time.Second
	stopTimeout           = 60 * time.Second
	// UsageWait is how long a read of a working server's plan usage is waited for.
	UsageWait = 100 * time.Second
	// presenceTTL is how long a page said to be on screen is taken to be, without hearing from it.
	presenceTTL = 60_000

	defaultAgentKey  = "default_agent"
	defaultEffortKey = "default_effort"
	defaultModelKey  = "default_model"

	filesTooOld = "この working server の gasho-daemon は古いため、ファイルを扱えません。gasho-daemon を 0.11.0 以上に更新してください。"
	// Updating is why commands are held while the Gasho server updates itself.
	Updating = "Gasho サーバーを更新しています。起動し直したら、もう一度試してください。"
)

// The versions of gasho-daemon that first did these.
var (
	sessionActionsSince = [2]int64{0, 9}
	folderActionsSince  = [2]int64{0, 10}
	filesSince          = [2]int64{0, 11}
)

// repoUpdateReason is why a Gasho server run from a clone of its repository cannot be updated from Gasho
// (self_update::repo_info of the Rust gasho-hub).
const repoUpdateReason = "リポジトリの clone からビルドして動かしているので、Gasho からは更新できません。git pull して go build し直し、Gasho サーバーを動かし直してください。"

// Sources are what the relay hands on from other features. Each may be nil: a default stands in for it (no plugins,
// an empty catalog, no latest versions, a Gasho server that cannot update itself, no Web Push).
type Sources struct {
	// Catalog is the plugin catalog (snapshot.catalog, plugin.catalog). Default: {"plugins": []}.
	Catalog func() any
	// CatalogRead reads the catalog again (plugin.catalog.get; refresh: whatever its age); every browser hears of it
	// through CatalogChanged. Default: nothing.
	CatalogRead func(refresh bool)
	// PluginInfos is the installed plugins as browsers see them (snapshot.plugins, plugins), with how their daemon
	// parts stand on each working server the relay knows (machines, in its order). Default: [].
	PluginInfos func(ctx context.Context, machines []PluginMachine) (any, error)
	// PluginDaemonEntries is what gasho-daemons are told to run (plugins to a daemon). Default: [].
	PluginDaemonEntries func(ctx context.Context) (any, error)
	// PluginEvents is the events of daemon parts kept for browsers that connect (snapshot.pluginEvents). Default: [].
	PluginEvents func() any
	// Latest is the latest published versions (snapshot.latest), absent when false. Default: absent.
	Latest func() (any, bool)
	// LatestCheck looks the latest versions up again now (latest.check); browsers hear of them through LatestChanged.
	// Default: nothing.
	LatestCheck func()
	// Server is the Gasho server itself: version, pluginApi, web (the build of the screen), update. The relay adds the
	// default agent, effort and model. Default: this version, PluginAPI, and an update it cannot do.
	Server func() map[string]any
	// Update starts updating the Gasho server to version (hub.update): {"ok": true} or {"ok": false, "error": ...}.
	// Default: refused with the reason of Server's update.
	Update func(version string) map[string]any
	// PushInfo is a browser's Web Push: its public key and its subscriptions (snapshot.push, push). Default:
	// {"subscriptions": []}.
	PushInfo func(ctx context.Context, device string) (any, error)
	// PushSubscribe keeps a browser's subscription (push.subscribe). Default: nothing.
	PushSubscribe func(ctx context.Context, device string, subscription, kinds any) error
	// PushUnsubscribe forgets one (push.unsubscribe). Default: nothing.
	PushUnsubscribe func(ctx context.Context, device string, endpoint any) error
	// Notify sends a notification by Web Push (label: the session's; badge: the app icon's; onScreen: the browsers
	// with a page on screen, sent nothing). It is called in a goroutine of its own. Default: nothing.
	Notify func(n map[string]any, label string, badge int, onScreen []string)
}

type requestKind int

const (
	transcriptRequest requestKind = iota
	graphRequest
	dirRequest
	fileRequest
)

// pendingRequest is a browser's request to a working server waiting for its answer. machine and sessionID are as the
// browser sent them (null when absent); repo and path are undefined when not part of it.
type pendingRequest struct {
	seq       uint64
	kind      requestKind
	client    *conn
	machine   any
	sessionID any
	repo      any
	path      any
}

// pendingCommand is a command relayed to a working server waiting for its result.
type pendingCommand struct {
	seq             uint64
	client          *conn
	clientRequestID any
	machine         any
}

type presence struct {
	visible bool
	at      int64
}

// Hub is the relay. Its state is the event loop's alone.
type Hub struct {
	// ctx reaches hub.db (the application's context).
	ctx context.Context
	src Sources

	// The events waiting to be taken.
	mu     sync.Mutex
	events []func() error
	wake   chan struct{}

	// machines are the working servers known, in the order they became known (by name, from hub.db, first).
	machines      map[string]map[string]any
	order         []string
	memory        map[string]any
	usage         map[string]any
	usageReads    map[string]uint64
	usageAnswered map[string]int64
	tellTokenDays map[string]bool
	// daemons are the connections of the working servers said hello, by machine id; daemonConns all daemons' open.
	daemons     map[string]*conn
	daemonConns map[*conn]bool
	// clients are the browsers' connections, in the order they connected.
	clients   []*conn
	pending   map[string]*pendingRequest
	commands  map[string]*pendingCommand
	seq       uint64
	holding   string
	presence  map[*conn]*presence
	gate      *notificationGate
	timers    uint64
	lastInfos string
	outbox    []outgoing

	inFlight atomic.Int64

	// mediaParts are the reads of parts of files for /media/ waiting for their working server's answer (media.go).
	mediaParts map[string]*pendingMedia
}

// New makes the relay with the working servers hub.db knows, and starts taking what happens.
func New(ctx context.Context, src Sources) (*Hub, error) {
	machines, err := store.LoadMachines(ctx)
	if err != nil {
		return nil, err
	}
	h := &Hub{
		ctx: ctx, src: src, wake: make(chan struct{}, 1),
		machines: map[string]map[string]any{}, memory: map[string]any{}, usage: map[string]any{},
		usageReads: map[string]uint64{}, usageAnswered: map[string]int64{}, tellTokenDays: map[string]bool{},
		daemons: map[string]*conn{}, daemonConns: map[*conn]bool{},
		pending: map[string]*pendingRequest{}, commands: map[string]*pendingCommand{},
		presence: map[*conn]*presence{}, gate: newNotificationGate(),
		mediaParts: map[string]*pendingMedia{},
	}
	for _, m := range machines {
		id := m["id"].(string)
		h.machines[id] = m
		h.order = append(h.order, id)
	}
	go h.run()
	// Devices revoked from the command line (another process) are found here.
	go func() {
		every := time.NewTicker(heartbeat)
		defer every.Stop()
		for range every.C {
			h.enqueue(h.checkRevocations)
		}
	}()
	return h, nil
}

// ---- what happens outside, to take in turn ----

// DeviceRevoked closes the connections of a device revoked (/api/devices), and takes its machine off the browsers.
func (h *Hub) DeviceRevoked(id string) {
	h.enqueue(func() error { return h.disconnectRevoked([]string{id}) })
}

// DeviceRenamed tells the browsers of a working server renamed.
func (h *Hub) DeviceRenamed(id, name string) {
	h.enqueue(func() error {
		if m := h.machines[id]; m != nil {
			m["name"] = name
			h.broadcastMachine(id)
		}
		return nil
	})
}

// CatalogChanged tells the browsers of the plugin catalog read again.
func (h *Hub) CatalogChanged() {
	h.enqueue(func() error {
		h.broadcast(map[string]any{"type": "plugin.catalog", "catalog": h.catalog()})
		return nil
	})
}

// LatestChanged tells the browsers of the latest published versions (looked up again, or asked for again).
func (h *Hub) LatestChanged(latest any) {
	h.enqueue(func() error {
		h.broadcast(map[string]any{"type": "latest", "latest": latest})
		return nil
	})
}

// ServerChanged tells the browsers of the Gasho server's own state (its update, the build of the screen it serves).
func (h *Hub) ServerChanged() { h.enqueue(h.broadcastServer) }

// Hold makes commands wait with why (the Gasho server updates itself), or takes them again ("").
func (h *Hub) Hold(why string) {
	h.enqueue(func() error {
		// TODO(Gasho.Hub#13): plugin calls and changes are held too (hub_plugins.rs).
		h.holding = why
		return nil
	})
}

// PluginsChanged tells browsers and gasho-daemons of a plugin, its files, its state or its settings changed.
func (h *Hub) PluginsChanged() {
	h.enqueue(func() error {
		// TODO(Gasho.Hub#13): the events kept of plugins no longer there are forgotten (forget_plugin_events).
		if err := h.pluginsToClients(); err != nil {
			return err
		}
		entries, err := h.pluginDaemonEntries()
		if err != nil {
			return err
		}
		msg := map[string]any{"type": "plugins", "plugins": entries}
		for _, d := range h.daemonList() {
			h.send(d, msg)
		}
		return nil
	})
}

// InFlight is the commands under way (waiting for a working server's answer), for an update to wait for.
func (h *Hub) InFlight() int { return int(h.inFlight.Load()) }

// ---- the event loop ----

// enqueue hands something to take to the event loop.
func (h *Hub) enqueue(f func() error) {
	h.mu.Lock()
	h.events = append(h.events, f)
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// run takes what happens, one at a time, for as long as the process runs.
func (h *Hub) run() {
	for {
		h.mu.Lock()
		if len(h.events) == 0 {
			h.mu.Unlock()
			<-h.wake
			continue
		}
		f := h.events[0]
		h.events[0] = nil
		h.events = h.events[1:]
		h.mu.Unlock()
		if err := f(); err != nil {
			hublog.Logf("relay error %v", err)
		}
		// TODO(Gasho.Hub#13): with the plugin calls and changes under way.
		h.inFlight.Store(int64(len(h.commands)))
		h.flush()
	}
}

// after takes f in turn after d; f finds nothing to do when what it waited for is over.
func (h *Hub) after(d time.Duration, f func()) {
	time.AfterFunc(d, func() {
		h.enqueue(func() error {
			f()
			return nil
		})
	})
}

// ---- sending ----

type outgoing struct {
	c *conn
	o out
}

// send queues a message for a connection, written once the event is taken (flush).
func (h *Hub) send(c *conn, msg any) {
	h.sendBytes(c, encode(msg))
}

func (h *Hub) sendBytes(c *conn, text []byte) {
	if c != nil {
		h.outbox = append(h.outbox, outgoing{c, out{text: text}})
	}
}

// close queues a close with its code; the connection's writer sends nothing after it.
func (h *Hub) close(c *conn, code websocket.StatusCode, reason string) {
	h.outbox = append(h.outbox, outgoing{c, out{code: code, reason: reason}})
}

func (h *Hub) broadcast(msg any) {
	text := encode(msg)
	for _, c := range h.clients {
		h.sendBytes(c, text)
	}
}

func (h *Hub) broadcastMachine(id string) {
	if m := h.machines[id]; m != nil {
		h.broadcast(map[string]any{"type": "machine", "machine": m})
	}
}

// flush writes what one event sent, in the order it was made, each once the one before is written (or took too long).
// Everything one event sends goes out together, as the TypeScript gasho-hub sent it in one turn: a peer that closes on
// the first message still gets the rest.
func (h *Hub) flush() {
	all := h.outbox
	h.outbox = nil
	for _, x := range all {
		written := make(chan struct{})
		x.o.written = written
		if !x.c.push(x.o) {
			continue
		}
		t := time.NewTimer(writeWait)
		select {
		case <-written:
		case <-t.C:
		}
		t.Stop()
	}
}

// ---- helpers ----

func now() int64 { return auth.NowMs() }

func newID() string { return uuid.NewString() }

func (h *Hub) nextSeq() uint64 {
	h.seq++
	return h.seq
}

func (h *Hub) isClient(c *conn) bool { return slices.Contains(h.clients, c) }

func (h *Hub) removeClient(c *conn) bool {
	i := slices.Index(h.clients, c)
	if i < 0 {
		return false
	}
	h.clients = slices.Delete(h.clients, i, i+1)
	return true
}

// daemonList is the connections of the working servers said hello, in the order of the machines.
func (h *Hub) daemonList() []*conn {
	var out []*conn
	for _, id := range h.order {
		if d := h.daemons[id]; d != nil {
			out = append(out, d)
		}
	}
	return out
}

func (h *Hub) machineList() []any {
	out := make([]any, 0, len(h.order))
	for _, id := range h.order {
		out = append(out, h.machines[id])
	}
	return out
}

// removeMachine forgets a working server; false when it was not known.
func (h *Hub) removeMachine(id string) bool {
	if _, ok := h.machines[id]; !ok {
		return false
	}
	delete(h.machines, id)
	h.order = slices.DeleteFunc(h.order, func(x string) bool { return x == id })
	return true
}

// ---- what Sources give, or their defaults ----

func (h *Hub) catalog() any {
	if h.src.Catalog != nil {
		return h.src.Catalog()
	}
	return map[string]any{"plugins": []any{}}
}

// PluginMachine is a working server the relay knows, for the daemon parts of plugins: Connected when it is connected
// with a gasho-daemon that said hello.
type PluginMachine struct {
	ID        string
	Connected bool
}

func (h *Hub) pluginInfos() (any, error) {
	if h.src.PluginInfos != nil {
		machines := make([]PluginMachine, 0, len(h.order))
		for _, id := range h.order {
			_, daemon := h.daemons[id]
			machines = append(machines, PluginMachine{ID: id, Connected: isTrue(get(h.machines[id], "connected")) && daemon})
		}
		return h.src.PluginInfos(h.ctx, machines)
	}
	return []any{}, nil
}

func (h *Hub) pluginDaemonEntries() (any, error) {
	if h.src.PluginDaemonEntries != nil {
		return h.src.PluginDaemonEntries(h.ctx)
	}
	return []any{}, nil
}

func (h *Hub) pluginEvents() any {
	if h.src.PluginEvents != nil {
		return h.src.PluginEvents()
	}
	return []any{}
}

func (h *Hub) latest() any {
	if h.src.Latest != nil {
		if v, ok := h.src.Latest(); ok {
			return v
		}
	}
	return undefined
}

func (h *Hub) serverSource() map[string]any {
	if h.src.Server != nil {
		return clone(h.src.Server())
	}
	return ServerInfo("")
}

// ServerInfo is the Gasho server itself for browsers (ServerSource.info of the Rust gasho-hub): its version, its
// plugin API, the build of the screen it serves (web, left out when unknown) and its update. Updating from Gasho is
// not moved yet (Gasho.Hub#13): it says it cannot be updated, as one run from a clone.
func ServerInfo(web string) map[string]any {
	info := map[string]any{
		"version":   version.Version,
		"pluginApi": PluginAPI,
		"update":    map[string]any{"canUpdate": false, "reason": repoUpdateReason},
	}
	if web != "" {
		info["web"] = web
	}
	return info
}

func (h *Hub) pushInfo(device string) (any, error) {
	if h.src.PushInfo != nil {
		return h.src.PushInfo(h.ctx, device)
	}
	return map[string]any{"subscriptions": []any{}}, nil
}

// update starts updating the Gasho server (hub.update).
func (h *Hub) update(to string) map[string]any {
	if h.src.Update != nil {
		return h.src.Update(to)
	}
	reason := get(h.serverSource()["update"], "reason")
	if !defined(reason) {
		reason = "Gasho からは更新できません。"
	}
	return map[string]any{"ok": false, "error": reason}
}

// ---- plugins: what the relay does for them so far ----

// pluginsToClients tells browsers of the plugins when what they see changed (a daemon part's state, a working server
// connected or gone).
func (h *Hub) pluginsToClients() error {
	plugins, err := h.pluginInfos()
	if err != nil {
		return err
	}
	text := string(encode(plugins))
	if text == h.lastInfos {
		return nil
	}
	h.lastInfos = text
	h.broadcast(map[string]any{"type": "plugins", "plugins": plugins})
	return nil
}

// onPluginDaemonReady tells a gasho-daemon said hello what to run.
func (h *Hub) onPluginDaemonReady(c *conn) error {
	entries, err := h.pluginDaemonEntries()
	if err != nil {
		return err
	}
	h.send(c, map[string]any{"type": "plugins", "plugins": entries})
	return h.pluginsToClients()
}

// onPluginDaemonClose: a working server is gone.
func (h *Hub) onPluginDaemonClose(string) error {
	// TODO(Gasho.Hub#13): its plugin status is forgotten, and the plugin calls under way on it fail.
	return h.pluginsToClients()
}

// onPluginClientClose: a browser's page is gone.
func (*Hub) onPluginClientClose(*conn) {
	// TODO(Gasho.Hub#13): its plugin calls under way are forgotten.
}
