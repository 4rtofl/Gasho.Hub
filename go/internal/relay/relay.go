// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package relay is the WebSocket relay of gasho-hub (the Hub class of hub.ts of the TypeScript gasho-hub,
// 4rtofl/Gasho.Legacy 3cbef57; src/relay/ of the Rust one): working servers' gasho-daemons on /ws/daemon, browsers on
// /ws/client. It runs on the connections package ws takes, and reaches hub.db through the application's context
// (package store).
//
// Everything that happens (a message read, a connection opened or closed, a timer, a device revoked) is taken by one
// goroutine, one at a time, in the order it happened, as the TypeScript gasho-hub's single thread took it. What one
// event sends goes out once it is taken, in the order it was made: every message is handed to its connection's writer
// at once (each writer sends its own in order), and the next event waits until they are written (or for writeWait in
// all), as the TypeScript gasho-hub wrote what one event sent in one turn. A connection that did not write within it
// is behind: what goes to it is not waited for until it has written all it was handed, and a browser's that has more
// than maxClientQueued still to write is cut (flush).
//
// What other features fill in (the plugin catalog, the plugins, the latest versions, the Gasho server's own info and
// update, Web Push) comes through Sources; what it does for plugins is in plugins.go. The parts of files for /media/
// are read through Media (media.go).
package relay

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// The close codes of the protocol.
const (
	CloseInvalidCredentials websocket.StatusCode = 4001
	CloseReplaced           websocket.StatusCode = 4002
	CloseUnauthorized       websocket.StatusCode = 4401
)

// PluginAPI is the plugin API this Gasho server gives (plugins.ts).
const PluginAPI = plugins.API

const (
	// writeWait is how long the relay waits for what one event sent to be written before it goes on to the next.
	writeWait = 200 * time.Millisecond
	// maxClientQueued is what a browser's connection may have still to write: twice the largest message (a page of a
	// transcript, up to ws.MaxMessage), for one such page read slowly not to cut it. One with more is cut, and catches
	// up from its snapshot once it connects again.
	maxClientQueued = 2 * ws.MaxMessage
	// manyEvents is the events waiting to be taken over which the relay says so in its log, once until all are taken.
	manyEvents = 1000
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
	// gasho-daemon reads up to 3 pages of repositories, each in 20 seconds at most (repo.cloneable).
	cloneableTimeout = 65 * time.Second
	// gasho-daemon runs Claude Code's Haiku for up to 30 seconds (github.refs.resolve).
	resolveGitHubRefsTimeout = 35 * time.Second
	// gasho-daemon makes the subtask's worktree (git has up to 90 seconds), waits up to 30 for Claude Code to start, and
	// types its instructions (session.trustFolder).
	trustTimeout = 150 * time.Second
	// gasho-daemon waits up to 10 seconds for the URL of a login, 30 for a login to finish with the code given, 60 for
	// a change of the default account (Codex's app-server is started again), and 15 for the rest.
	accountTimeout        = 20 * time.Second
	loginCodeTimeout      = 40 * time.Second
	defaultAccountTimeout = 70 * time.Second
	// gasho-daemon looks at the tools of its machine for up to 35 seconds, as it does to answer most of setup.*, and
	// waits up to 30 for the code of the GitHub CLI's login.
	setupTimeout = 45 * time.Second
	// UsageWait is how long a read of a working server's plan usage is waited for.
	UsageWait = 100 * time.Second
	// presenceTTL is how long a page said to be on screen is taken to be, without hearing from it.
	presenceTTL = 60_000
	// recentEvents is how many of the latest events a browser is given as it connects (snapshot.events), and so how
	// many hooks of tools are kept (toolHooks).
	recentEvents = 200

	defaultAgentKey = "default_agent"
	// Claude Code's defaults; those of an agent that lists its models are agentDefaultKeys.
	defaultEffortKey = "default_effort"
	defaultModelKey  = "default_model"
	// homeKindsKey holds the kinds of notification the screens show on their home, as a JSON array; absent: all.
	homeKindsKey = "home_notification_kinds"

	// unanswerable is why an answer to a question that Claude Code now asks in the terminal is refused.
	unanswerable = "この質問は Gasho から答えられなくなりました。ターミナルで答えてください。"

	filesTooOld = "この working server の gasho-daemon は古いため、ファイルを扱えません。gasho-daemon を 0.11.0 以上に更新してください。"
	// encodingTooOld is why a file.get with an encoding is not sent to a gasho-daemon that does not say
	// canReadFileEncodings.
	encodingTooOld = "この working server の gasho-daemon は古いため、文字コードを指定してファイルを読めません。gasho-daemon を更新してください。"
	// Updating is why commands are held while the Gasho server updates itself.
	Updating = "Gasho サーバーを更新しています。起動し直したら、もう一度試してください。"
)

// The versions of gasho-daemon that first did these.
// agentDefaultKeys are where the defaults of an agent that lists its models (AgentDefault) are kept in meta, by agent
// and field.
var agentDefaultKeys = map[string]map[string]string{
	"codex":       {"model": "default_model_codex", "effort": "default_effort_codex"},
	"antigravity": {"model": "default_model_antigravity", "effort": "default_effort_antigravity"},
	"qwen":        {"model": "default_model_qwen", "effort": "default_effort_qwen"},
}

var (
	sessionActionsSince = [2]int64{0, 9}
	folderActionsSince  = [2]int64{0, 10}
	filesSince          = [2]int64{0, 11}
)

// RepoUpdateReason is why a Gasho server run from a clone of its repository cannot be updated from Gasho
// (self_update::repo_info of the Rust gasho-hub; package selfupdate says it too).
const RepoUpdateReason = "リポジトリの clone からビルドして動かしているので、Gasho からは更新できません。git pull して go build し直し、Gasho サーバーを動かし直してください。"

// Sources are what the relay hands on from other features. Each may be nil: a default stands in for it (no plugins,
// an empty catalog, no latest versions, a Gasho server that cannot update itself, no Web Push).
type Sources struct {
	// Catalog is the plugin catalog (snapshot.catalog, plugin.catalog). Default: {"plugins": []}.
	Catalog func() any
	// CatalogRead reads the catalog again (plugin.catalog.get; refresh: whatever its age); every browser hears of it
	// through CatalogChanged. Default: nothing.
	CatalogRead func(refresh bool)
	// Plugins is the installed plugins (snapshot.plugins, plugins; what gasho-daemons are told to run; the files of
	// their daemon parts); the relay keeps what browsers change of them in hub.db (package plugins). Default: none.
	Plugins *plugins.Registry
	// PluginManager adds plugins from the catalog, updates and removes them (plugin.install, plugin.update,
	// plugin.remove). Default: refused.
	PluginManager *plugins.Manager
	// Latest is the latest published versions (snapshot.latest), absent when false. Default: absent.
	Latest func() (any, bool)
	// LatestCheck looks the latest versions up again now (latest.check); browsers hear of them through LatestChanged.
	// Default: nothing.
	LatestCheck func()
	// Server is the Gasho server itself: version, pluginApi, update (and web, the build of the screen of a version
	// that serves one). The relay adds the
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
	// PluginHost is how gasho-plugin-host is started, which runs the hub parts of plugins (hubparts.go). Default: none
	// (the hub parts do not run).
	PluginHost *PluginHost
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
	// kind is the command's type.
	kind string
	// late is what the browser is told when the time is up before the answer.
	late string
	// secret is what the command carried that its answer must not tell back (account.api.add's key), or "". It is
	// held in memory only, until the answer or the time-out.
	secret string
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
	// ending is set by Wait: the event loop ends once no event is left to take. done is closed as it ends.
	ending bool
	// manyLogged: more than manyEvents were waiting, and it was logged; cleared once all are taken.
	manyLogged bool
	done       chan struct{}
	// stopped is set by Stop: nothing is sent any more.
	stopped atomic.Bool

	// machines are the working servers known, in the order they became known (by name, from hub.db, first).
	machines      map[string]map[string]any
	order         []string
	memory        map[string]any
	usage         map[usageKey]any
	usageReads    map[usageKey]uint64
	usageAnswered map[usageKey]int64
	tellTokenDays map[string]bool
	// leftOutSessions is how many sessions each working server last told were left out (sessionsOf).
	leftOutSessions map[string]int
	// unsaved are the working servers' lists waiting to be written to hub.db, by machine id (sessions.go); made as the
	// first one waits.
	unsaved map[string]*unsavedSessions
	// daemons are the connections of the working servers said hello, by machine id; daemonConns all daemons' open.
	daemons     map[string]*conn
	daemonConns map[*conn]bool
	// clients are the browsers' connections, in the order they connected.
	clients  []*conn
	pending  map[string]*pendingRequest
	commands map[string]*pendingCommand
	seq      uint64
	holding  string
	presence map[*conn]*presence
	// appFeaturesTold is what the gasho-daemons were told last that the browsers take (app.features, trust.go).
	appFeaturesTold []string
	// watching is the conversations each page said it shows (transcript.watch), by watchKey; a page not here never
	// said it, and is sent every transcript.append (watch.go).
	watching map[*conn]map[string]bool
	gate     *notificationGate
	timers   uint64
	plugins  pluginHub
	outbox   []outgoing
	writes   dbWrites

	inFlight atomic.Int64

	// mediaParts are the reads of parts of files for /media/ waiting for their working server's answer (media.go).
	mediaParts map[string]*pendingMedia
	// terminals are the terminals browsers opened, by their id (terminal.go).
	terminals map[string]*terminal
	// views are the views of sessions' browsers apps opened, by their id (browser.go).
	views map[string]*browserView
	// htmls are the views of the HTML of replies the apps opened, by their id (html.go).
	htmls map[string]*browserView
	// toolHooks are the latest hooks of tools, in the order they came: kept here, not in hub.db (daemon.go).
	toolHooks []any

	// The Senjus (senju.go): those registered, in the order they were, by device id; the connections of gasho-senjus;
	// the person's grants and answers "allow" recorded; the screen commands waiting for their Senju's answer.
	senjus         map[string]*senju
	senjuOrder     []string
	senjuConns     map[*conn]bool
	screenGrants   map[screenGrantKey]string
	screenAllows   map[string]*screenAllow
	screenRequests map[string]*screenRequest
	// senjuLast is the senju told last (broadcastSenju).
	senjuLast []byte
	// senjuDaemonLast is the senju the gasho-daemons were told last: without what the Senjus told of updating them.
	senjuDaemonLast []byte
	// senjuUpdates are the updates passed on to a Senju, waiting for its update.result, by the request id it was sent.
	senjuUpdates map[string]*senjuUpdateRequest
}

// New makes the relay with the working servers hub.db knows, and starts taking what happens.
func New(ctx context.Context, src Sources) (*Hub, error) {
	machines, err := store.LoadMachines(ctx)
	if err != nil {
		return nil, err
	}
	senjus, err := store.ListSenjus(ctx)
	if err != nil {
		return nil, err
	}
	h := &Hub{
		ctx: ctx, src: src, wake: make(chan struct{}, 1), done: make(chan struct{}),
		machines: map[string]map[string]any{}, memory: map[string]any{}, usage: map[usageKey]any{},
		usageReads: map[usageKey]uint64{}, usageAnswered: map[usageKey]int64{}, tellTokenDays: map[string]bool{},
		leftOutSessions: map[string]int{},
		daemons:         map[string]*conn{}, daemonConns: map[*conn]bool{},
		pending: map[string]*pendingRequest{}, commands: map[string]*pendingCommand{},
		presence: map[*conn]*presence{}, watching: map[*conn]map[string]bool{}, gate: newNotificationGate(),
		plugins:      newPluginHub(src.PluginHost),
		mediaParts:   map[string]*pendingMedia{},
		terminals:    map[string]*terminal{},
		views:        map[string]*browserView{},
		htmls:        map[string]*browserView{},
		senjuUpdates: map[string]*senjuUpdateRequest{},
		senjus:       map[string]*senju{}, senjuConns: map[*conn]bool{}, screenGrants: map[screenGrantKey]string{},
		screenAllows: map[string]*screenAllow{}, screenRequests: map[string]*screenRequest{},
	}
	for _, d := range senjus {
		h.addSenju(d)
	}
	for _, m := range machines {
		id := m["id"].(string)
		// What an earlier gasho-hub kept is told to browsers while the working server is offline.
		sessions, leftOut, _ := sessionsOf(m["sessions"])
		if leftOut > 0 {
			hublog.Warnf("%s: left out %d kept session(s) without the fields a session must have", strOr(m["name"]), leftOut)
		}
		m["sessions"] = sessions
		m["sessionsSeq"] = int64(0)
		h.machines[id] = m
		h.order = append(h.order, id)
	}
	if _, err := h.placeHeadings(); err != nil {
		return nil, err
	}
	// The hub parts of the plugins enabled run from the start (gasho-plugin-host, hubparts.go).
	h.enqueue(h.hubSync)
	hublog.Go(h.run)
	// Devices revoked from the command line (another process) are found here, until the event loop ends.
	hublog.Go(func() {
		every := time.NewTicker(heartbeat)
		defer every.Stop()
		for {
			select {
			case <-every.C:
				h.enqueue(h.checkRevocations)
			case <-h.done:
				return
			}
		}
	})
	return h, nil
}

// ---- what happens outside, to take in turn ----

// Stop is called as the Gasho server stops, before its connections are cut: nothing is sent any more, as the
// TypeScript gasho-hub exits at once on SIGTERM. Without it, a connection cut before another (a gasho-daemon's) could
// still be told of to the other (the machine offline), which the TypeScript gasho-hub never sends.
func (h *Hub) Stop() {
	h.stopped.Store(true)
}

// ErrStopped is what is answered, once the event loop has ended (Wait), to what waits for it: the Gasho server stops.
var ErrStopped = errors.New("Gasho サーバーを止めているところです。")

// Wait is called as the Gasho server stops, once its connections have ended (ws.Relay.Wait) and before hub.db is
// closed: the events they left are taken, which write what the relay keeps (a working server's last time seen and its
// sessions, as it goes offline), and then the event loop and the relay's own timer end. It stops the relay first
// (Stop): nothing is sent any more. It returns once the event loop has ended, or as ctx ends (and says why): what is
// left is not waited for then. It may be called again.
func (h *Hub) Wait(ctx context.Context) error {
	h.Stop()
	h.mu.Lock()
	h.ending = true
	h.mu.Unlock()
	h.wakeUp()
	select {
	case <-h.done:
		return nil
	case <-ctx.Done():
		// Ended all the same, as ctx ended.
		select {
		case <-h.done:
			return nil
		default:
			return ctx.Err()
		}
	}
}

// DeviceRevoked closes the connections of a device revoked (/api/devices), and takes its machine off the browsers.
func (h *Hub) DeviceRevoked(id string) {
	h.enqueue(func() error { return h.disconnectRevoked([]string{id}) })
}

// DeviceRenamed tells the browsers, and its own gasho-daemon, of a working server renamed.
func (h *Hub) DeviceRenamed(id, name string) {
	h.enqueue(func() error {
		if m := h.machines[id]; m != nil {
			m["name"] = name
			h.broadcastMachine(id)
			if d := h.daemons[id]; d != nil {
				h.sendMachineName(d, name)
			}
		}
		h.senjuRenamed(id, name)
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

// ServerChanged tells the browsers of the Gasho server's own state (its update).
func (h *Hub) ServerChanged() { h.enqueue(h.broadcastServer) }

// Hold makes commands wait with why (the Gasho server updates itself), or takes them again ("").
func (h *Hub) Hold(why string) {
	h.enqueue(func() error {
		// Plugin calls and changes too (onPluginClientMessage).
		h.holding = why
		return nil
	})
}

// PluginsChanged tells browsers and gasho-daemons of a plugin, its files, its state or its settings changed: the
// registry read the plugins folder again (generation: its change, taken in once).
func (h *Hub) PluginsChanged(generation uint64) {
	h.enqueue(func() error { return h.onPluginsChanged(generation) })
}

// InFlight is the commands under way (waiting for a working server's answer), with the plugin calls waiting for one
// and the plugins being added, updated or removed, for an update to wait for.
func (h *Hub) InFlight() int { return int(h.inFlight.Load()) }

// ---- the event loop ----

// enqueue hands something to take to the event loop.
func (h *Hub) enqueue(f func() error) {
	h.mu.Lock()
	h.events = append(h.events, f)
	n := len(h.events)
	logged := n > manyEvents && !h.manyLogged
	if logged {
		h.manyLogged = true
	}
	h.mu.Unlock()
	if logged {
		hublog.Warnf("the relay has %d events waiting to be taken", n)
	}
	h.wakeUp()
}

// wakeUp tells the event loop that there is something to take (or that it is to end, Wait).
func (h *Hub) wakeUp() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// run takes what happens, one at a time, until Wait ends it: as the Gasho server stops, once all that is left is
// taken.
func (h *Hub) run() {
	defer close(h.done)
	for {
		h.mu.Lock()
		if len(h.events) == 0 {
			ending := h.ending
			h.mu.Unlock()
			if ending {
				// gasho-plugin-host ends with the relay.
				h.closeHub()
				return
			}
			<-h.wake
			continue
		}
		f := h.events[0]
		h.events[0] = nil
		h.events = h.events[1:]
		if len(h.events) == 0 {
			h.manyLogged = false
		}
		h.mu.Unlock()
		if err := f(); err != nil {
			hublog.Errorf("relay error %v", err)
		}
		h.inFlight.Store(int64(len(h.commands) + h.plugins.inFlight()))
		h.flush()
	}
}

// after takes f in turn after d; f finds nothing to do when what it waited for is over.
func (h *Hub) after(d time.Duration, f func()) {
	time.AfterFunc(d, func() {
		defer hublog.Crash()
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
		// The hub parts are told the working servers too (daemons).
		h.hubDaemonsChanged()
	}
}

// flush hands what one event sent to the connections' writers, all at once and in the order it was made, then waits
// until each is written, or for writeWait in all. Everything one event sends goes out together, as the TypeScript
// gasho-hub wrote it to the sockets in one turn: a peer that closes on the first message still gets the rest (a message
// handed out only once the one before was written would be refused by a peer that closed meanwhile).
//
// A connection whose message was not written within writeWait is behind (its peer reads slower than it is sent to, or
// not at all): what goes to it is not waited for until its writer has written all it was handed, for one slow screen
// not to hold up every other relay. A browser's connection with more than maxClientQueued still to write is cut.
func (h *Hub) flush() {
	all := h.outbox
	h.outbox = nil
	if h.stopped.Load() {
		return
	}
	type wait struct {
		c       *conn
		written chan struct{}
	}
	waits := make([]wait, 0, len(all))
	for _, x := range all {
		if x.o.frame != "" {
			// A frame of a browser is not waited for, nor counted in what the connection has to write: it holds the
			// last one of each view (browser.go).
			x.c.pushFrame(x.o.frame, x.o.text)
			continue
		}
		written := make(chan struct{})
		x.o.written = written
		if !x.c.push(x.o) {
			continue
		}
		h.cutIfTooFarBehind(x.c)
		// Terminal output, and what goes to a connection with terminal output still to write, is not waited for
		// either: a slow browser's terminal would hold up every other relay (terminal.go). Nor is what goes to
		// one that shows a browser, or the HTML of a reply: a frame may be before it (browser.go, html.go).
		if !x.o.terminal && x.c.terminalQueued.Load() == 0 && x.c.views+x.c.htmls == 0 && !x.c.behind.Load() && !x.c.cut.Load() {
			waits = append(waits, wait{x.c, written})
		}
	}
	if len(waits) == 0 {
		return
	}
	t := time.NewTimer(writeWait)
	defer t.Stop()
	for i, w := range waits {
		select {
		case <-w.written:
			continue
		case <-t.C:
		}
		for _, w := range waits[i:] {
			select {
			case <-w.written:
			default:
				w.c.fellBehind()
			}
		}
		return
	}
}

// cutIfTooFarBehind cuts a browser's connection that has more than maxClientQueued still to write: it catches up from
// its snapshot once it connects again. It is closed at once (CloseNow), as a close queued would wait behind the rest;
// its reader ends, and the relay is told it closed (onClientClose), as when a ping is not answered. Connections of
// gasho-daemons and gasho-senjus are not cut: what they are sent is small.
func (h *Hub) cutIfTooFarBehind(c *conn) {
	if c.daemon || c.senju {
		return
	}
	n := c.queued.Load()
	if n <= maxClientQueued || !c.cut.CompareAndSwap(false, true) {
		return
	}
	hublog.Warnf("cut the connection of browser %q (%s): %d bytes not written yet, over %d", c.deviceName, c.device, n, maxClientQueued)
	// Not in the event loop: CloseNow waits for a write under way to give up.
	hublog.Go(func() { _ = c.ws.CloseNow() })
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
	delete(h.leftOutSessions, id)
	// Its row is deleted (store.RevokeDevice): a write waiting would make it again.
	delete(h.unsaved, id)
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
// plugin API, the plugin API 2 it relays the views of (wasmApi), the build of the screen it serves (web: left out when "", as gasho-hub serves none since gasho-web took
// the screen over) and its update: as one run from a clone
// here; the Gasho server puts its updater's (package selfupdate) in its place (Sources.Server).
func ServerInfo(web string) map[string]any {
	info := map[string]any{
		"version":   version.Version,
		"pluginApi": PluginAPI,
		"wasmApi":   plugins.WasmAPI,
		"update":    map[string]any{"canUpdate": false, "reason": RepoUpdateReason},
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
