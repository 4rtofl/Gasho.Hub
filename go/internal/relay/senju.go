// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// ---- Senjus (4rtofl/Gasho.Epic#782, docs/senju.md) ----
//
// A gasho-senju connects on /ws/senju with its device's token (hello), and tells its state (status). A session's
// screen tool goes gasho-daemon -> here (screen.request) -> gasho-senju, and its answer back (screen.result). The
// Gasho server passes a command on only when the Senju's policy lets it go, or the person allowed it: what it takes as
// the person's leave is what it recorded itself of the operations it relayed (answers to questions with `screen`,
// screen.grant, screen.revoke), never what gasho-daemon says of its grants (SessionInfo.screenGrants). The questions
// with `screen` are told to the browsers as it makes them of what it knows (shownSessions), and an answer is recorded
// only of what they were told (screenLeave). What it recorded lasts while the gasho-daemon's connection does, until the
// session ends, or until the Senju stops.

const (
	senjuFeature = "senju"
	// screenTimeout is how long a screen command waits for its Senju's answer.
	screenTimeout = 30 * time.Second
	// senjuUpdateTimeout is how long an update waits for its Senju's update.result (it says the update began).
	senjuUpdateTimeout = 60 * time.Second
	maxScreens         = 16
	maxNeedsHuman      = 500
	maxReason          = 2000
	// maxShownAsks is how many questions a gasho-daemon's connection remembers (rememberAsks).
	maxShownAsks = 1000
	// screenTool is the tool's name in the questions with `screen`; screenLeaveTool in the record of a leave given.
	screenTool      = "Gasho の画面の道具"
	screenLeaveTool = "画面の許可"
)

var (
	senjuPolicies  = []string{"off", "ask", "view", "operate"}
	senjuPlatforms = []string{"windows", "macos", "x11", "wayland"}
	screenActions  = []string{"screenshot", "zoom", "click", "type_text", "key", "scroll", "move", "drag"}
	screenLevels   = []string{"view", "operate"}
	mouseButtons   = []string{"left", "right", "middle"}
	refusalKinds   = []string{"stopped", "offline", "policy", "denied", "held", "needsHuman", "unsupported", "notAllowed", "failed"}
	// screenLevelWords are the levels in the words of the questions.
	screenLevelWords = map[string]string{"view": "見る", "operate": "操作する"}
)

// senju is a registered Senju as the relay knows it.
type senju struct {
	id, name string
	// lastSeen is when it last connected or went (Unix ms; 0: never).
	lastSeen int64
	// conn is its connection, once it said hello; nil while it is not connected.
	conn *conn
	// version and platform are as it said them in its hello (kept while it is not connected).
	version, platform string
	// host is the machine it runs on, as it said in its hello (MachineHost); nil when it said none. Kept in hub.db.
	host map[string]any
	// told: it told its state (status) since it connected. Commands wait for it (refused as offline).
	told       bool
	stopped    bool
	needsHuman string
	screens    []any
	// commands are the commands it can do; nil: all of them.
	commands []any
	policy   string
	// operator is the session that may operate it now, as the person granted it.
	operator *screenSession
	// update is what it last told of updating it from Gasho in its status (SenjuUpdateInfo, senjuUpdateOf); nil from a
	// gasho-senju that told none: it does not know update. Kept while it is not connected (it restarts into the new
	// version), until it says hello again.
	update map[string]any
	// canReadLogs: it last told that it sends its log (logs.go); kept as update is.
	canReadLogs bool
}

// screenSession is a session of a working server.
type screenSession struct{ machine, sessionID string }

// screenGrantKey is a session's grant of a Senju (its level: view or operate).
type screenGrantKey struct{ device, machine, sessionID string }

// screenAllow is an answer "allow" to a question with `screen`: one command of that session, on that Senju, at that
// level, which names the question (screen.request's permissionId).
type screenAllow struct{ machine, sessionID, device, level string }

// screenAsk is what a question asks for: a Senju and a level; none for a question without `screen`.
type screenAsk struct{ device, level string }

// shownAsk is what a question asked for as the browsers were first told it, on its gasho-daemon's connection. changed:
// it was told asking for something else since.
type shownAsk struct {
	screenAsk
	changed bool
}

// screenRequest is a screen command passed on to a Senju, waiting for its answer.
type screenRequest struct {
	seq     uint64
	daemon  *conn
	machine string
	// requestID is the gasho-daemon's.
	requestID string
	device    string
}

// The fields of the commands and of their session that gasho-senju knows, with the version of gasho-senju that first
// knew each. gasho-senju drops a command with a field it does not know: it is sent only the fields its version knows.
// A field added later is written here with the version that brought it.
var (
	screenCommandFields = map[string]map[string]string{
		"screenshot": {"screen": "0.0.0"},
		"zoom":       {"screen": "0.0.0", "x": "0.0.0", "y": "0.0.0", "width": "0.0.0", "height": "0.0.0"},
		"click": {"screen": "0.0.0", "x": "0.0.0", "y": "0.0.0", "button": "0.0.0", "count": "0.0.0",
			"modifiers": "0.0.0", "screenshot": "0.0.0"},
		"type_text": {"text": "0.0.0", "screenshot": "0.0.0"},
		"key":       {"keys": "0.0.0", "count": "0.0.0", "screenshot": "0.0.0"},
		"scroll": {"screen": "0.0.0", "x": "0.0.0", "y": "0.0.0", "dx": "0.0.0", "dy": "0.0.0", "modifiers": "0.0.0",
			"screenshot": "0.0.0"},
		"move": {"screen": "0.0.0", "x": "0.0.0", "y": "0.0.0", "screenshot": "0.0.0"},
		"drag": {"screen": "0.0.0", "x": "0.0.0", "y": "0.0.0", "toX": "0.0.0", "toY": "0.0.0", "button": "0.0.0",
			"modifiers": "0.0.0", "screenshot": "0.0.0"},
	}
	// screenCommandRequired are the fields a command must have.
	screenCommandRequired = map[string][]string{
		"zoom":      {"x", "y", "width", "height"},
		"click":     {"x", "y"},
		"type_text": {"text"},
		"key":       {"keys"},
		"scroll":    {"x", "y", "dx", "dy"},
		"move":      {"x", "y"},
		"drag":      {"x", "y", "toX", "toY"},
	}
	// screenSessionFields are those of ScreenSession that are not always there (machine and sessionId are).
	screenSessionFields = map[string]string{"name": "0.0.0"}
)

// ---- the gasho-daemons told the Senjus ----

// The Senjus are always taken (their connections, browsers' senju, senju.policy.set). A gasho-daemon is told them,
// and its screen.request, screen.grant and screen.revoke go, only while it says it handles them: canSenju in its
// capabilities, or, one of before, the Beta feature senju among its betaFeatures (docs/senju.md).

// senjuSaid follows what a gasho-daemon says in its capabilities: it is told the Senjus, or no longer.
func (h *Hub) senjuSaid(d *conn, msg map[string]any) {
	want := isTrue(get(msg, "canSenju")) || slices.Contains(d.betaFeatures, senjuFeature)
	switch {
	case want && !d.senjuTold:
		d.senjuTold = true
		h.send(d, h.senjuMessage(false))
	case !want && d.senjuTold:
		d.senjuTold = false
		h.forgetScreenMachine(d.machine)
	}
}

// ---- what the Senjus are ----

// addSenju is a Senju known from now on.
func (h *Hub) addSenju(d store.SenjuDevice) *senju {
	s := &senju{id: d.ID, name: d.Name, policy: d.Policy, screens: []any{}}
	if !slices.Contains(senjuPolicies, s.policy) {
		s.policy = store.DefaultSenjuPolicy
	}
	if d.LastSeenAt != nil {
		s.lastSeen = *d.LastSeenAt
	}
	s.host = d.Host
	h.senjus[d.ID] = s
	h.senjuOrder = append(h.senjuOrder, d.ID)
	return s
}

// senjuInfo is a Senju as gasho-daemons and browsers are told it (SenjuInfo). browsers: with what only they are told,
// what it told of updating it, of its log and of its machine: a gasho-daemon drops a message with a field it does not know.
func (h *Hub) senjuInfo(s *senju, browsers bool) map[string]any {
	info := obj("id", s.id, "name", s.name, "connected", s.conn != nil, "screens", s.screens, "policy", s.policy)
	if s.lastSeen > 0 {
		info["lastSeen"] = s.lastSeen
	}
	if s.version != "" {
		info["version"] = s.version
	}
	if s.platform != "" {
		info["platform"] = s.platform
	}
	if s.stopped {
		info["stopped"] = true
	}
	if s.needsHuman != "" {
		info["needsHuman"] = s.needsHuman
	}
	if s.commands != nil {
		info["commands"] = s.commands
	}
	if s.operator != nil {
		info["operator"] = h.screenSessionInfo(*s.operator, "")
	}
	if browsers && s.update != nil {
		info["update"] = s.update
	}
	if browsers && s.canReadLogs {
		info["canReadLogs"] = true
	}
	if browsers && s.host != nil {
		info["host"] = s.host
	}
	return info
}

// screenSessionInfo is a session as ScreenSession names it, with the fields of version (of a gasho-senju; "": all).
func (h *Hub) screenSessionInfo(x screenSession, version string) map[string]any {
	return screenSessionOf(x, h.session(x.machine, x.sessionID), version)
}

// screenSessionOf is screenSessionInfo of a session as its working server tells it.
func screenSessionOf(x screenSession, session any, version string) map[string]any {
	out := map[string]any{"machine": x.machine, "sessionId": x.sessionID}
	if name, ok := str(get(session, "name")); ok && name != "" && senjuKnows(version, screenSessionFields["name"]) {
		out["name"] = name
	}
	return out
}

// senjuList is the Senjus, for the browsers or for the gasho-daemons (senjuInfo).
func (h *Hub) senjuList(browsers bool) []any {
	out := make([]any, 0, len(h.senjuOrder))
	for _, id := range h.senjuOrder {
		out = append(out, h.senjuInfo(h.senjus[id], browsers))
	}
	return out
}

func (h *Hub) senjuMessage(browsers bool) map[string]any {
	return map[string]any{"type": "senju", "devices": h.senjuList(browsers)}
}

// senjuSnapshot is the snapshot's senju: always there (4rtofl/Gasho.Hub#333).
func (h *Hub) senjuSnapshot() any {
	return h.senjuList(true)
}

// broadcastSenju tells the browsers, and the gasho-daemons told the Senjus, of the Senjus, when they changed: each of
// what it is told (the gasho-daemons are not told `update`, `canReadLogs` and `host`, nor again when only those changed).
func (h *Hub) broadcastSenju() {
	if text := encode(h.senjuMessage(true)); !slices.Equal(text, h.senjuLast) {
		h.senjuLast = text
		for _, c := range h.clients {
			h.sendBytes(c, text)
		}
	}
	if text := encode(h.senjuMessage(false)); !slices.Equal(text, h.senjuDaemonLast) {
		h.senjuDaemonLast = text
		for _, d := range h.daemonList() {
			if d.senjuTold {
				h.sendBytes(d, text)
			}
		}
	}
}

// ---- gasho-senjus ----

func (h *Hub) onSenjuMessage(c *conn, msg map[string]any) error {
	if !h.senjuConns[c] {
		return nil
	}
	t := strOr(msg["type"])
	if t == "hello" {
		return h.senjuHello(c, msg)
	}
	if c.senjuDevice == "" {
		h.turnAway(c, "gasho-senju", "hello first")
		return nil
	}
	s := h.senjus[c.senjuDevice]
	if s == nil || s.conn != c {
		return nil
	}
	switch t {
	case "status":
		h.senjuStatus(s, msg)
	case "screen.result":
		rid, _ := str(get(msg, "requestId"))
		r := h.screenRequests[rid]
		if r == nil || r.device != s.id {
			return nil
		}
		delete(h.screenRequests, rid)
		h.send(r.daemon, screenResultMessage(r.requestID, screenResultOf(get(msg, "result"))))
	case "update.result":
		h.senjuUpdateResult(s, msg)
	case "log.page":
		h.logPageSaid(c, msg)
	}
	return nil
}

func (h *Hub) senjuHello(c *conn, msg map[string]any) error {
	var device *store.Device
	id, ok1 := str(msg["deviceId"])
	token, ok2 := str(msg["token"])
	if ok1 && ok2 {
		var err error
		if device, err = store.VerifyDevice(h.ctx, id, token, store.Senju); err != nil {
			return err
		}
	}
	if device == nil {
		h.turnAway(c, "gasho-senju", "invalid credentials")
		return nil
	}
	if c.senjuDevice != "" && c.senjuDevice != device.ID {
		return h.anotherRegistration(c, "gasho-senju", h.onSenjuClose)
	}
	s := h.senjus[device.ID]
	if s == nil {
		s = h.addSenju(store.SenjuDevice{ID: device.ID, Name: device.Name, Policy: store.DefaultSenjuPolicy})
	}
	if s.conn != nil && s.conn != c {
		h.close(s.conn, CloseReplaced, "replaced by a new connection")
		h.failLogs(s.conn, connectedAgain)
		delete(h.senjuConns, s.conn)
		h.senjuGone(s)
	}
	c.senjuDevice = device.ID
	s.conn = c
	s.name = device.Name
	s.version = ""
	if v := versionOf(get(msg, "senjuVersion")); atLeast(v, "0.0.0") {
		s.version = v
	}
	s.platform = ""
	if p, ok := str(get(msg, "platform")); ok && slices.Contains(senjuPlatforms, p) {
		s.platform = p
	}
	var before any
	if s.host != nil {
		before = s.host
	}
	host := machineHostOf(get(msg, "host"))
	h.keepHost(s.id, before, host)
	s.host, _ = host.(map[string]any)
	c.who = named("gasho-senju", device.Name, device.ID)
	hublog.Logf("%s connected from %s, version %q", c.who, hublog.Host(c.remote), loggedVersion(s.version))
	// Said again in its status; an update that ended with the restart is over.
	s.update = nil
	s.canReadLogs = false
	s.lastSeen = now()
	h.kept("devices", store.TouchDevice(h.ctx, device.ID, s.lastSeen))
	h.send(c, map[string]any{"type": "welcome"})
	h.broadcastSenju()
	return nil
}

// senjuStatus takes a Senju's state. Once its stop switch is on, every grant of it is forgotten, and the commands it
// was given are refused.
func (h *Hub) senjuStatus(s *senju, msg map[string]any) {
	stopped := isTrue(get(msg, "stopped"))
	if stopped && (!s.stopped || !s.told) {
		h.forgetScreenDevice(s.id)
		h.failScreenRequests(func(r *screenRequest) bool { return r.device == s.id }, "stopped", stoppedReason)
	}
	s.told = true
	s.stopped = stopped
	s.needsHuman = ""
	if n, ok := str(get(msg, "needsHuman")); ok {
		s.needsHuman = jsSlice(jsTrim(n), maxNeedsHuman)
	}
	s.screens = screensOf(get(msg, "screens"))
	s.commands = nil
	if list, ok := array(get(msg, "commands")); ok {
		s.commands = []any{}
		for _, x := range list {
			if a, ok := str(x); ok && slices.Contains(screenActions, a) && !slices.Contains(s.commands, x) {
				s.commands = append(s.commands, a)
			}
		}
	}
	s.update = senjuUpdateOf(get(msg, "update"))
	s.canReadLogs = isTrue(get(msg, "canReadLogs"))
	h.broadcastSenju()
}

// senjuGone is a Senju whose connection went: the commands it was given are refused.
func (h *Hub) senjuGone(s *senju) {
	h.failLogs(s.conn, "Senju との接続が切れました。")
	s.conn = nil
	s.told = false
	s.stopped = false
	s.needsHuman = ""
	s.screens = []any{}
	s.commands = nil
	s.lastSeen = now()
	h.kept("devices", store.TouchDevice(h.ctx, s.id, s.lastSeen))
	h.failScreenRequests(func(r *screenRequest) bool { return r.device == s.id }, "offline", "Senju との接続が切れました。")
	h.failSenjuUpdates(s.id, "更新を始めたという答えを受ける前に、Senju との接続が切れました。つなぎ直したあとのバージョンで確かめてください。")
}

func (h *Hub) onSenjuClose(c *conn) error {
	if !h.senjuConns[c] {
		return nil
	}
	delete(h.senjuConns, c)
	s := h.senjus[c.senjuDevice]
	if s == nil || s.conn != c {
		return nil
	}
	h.senjuGone(s)
	h.broadcastSenju()
	return nil
}

// senjuRevoked lets a Senju whose device was revoked go, with all that was recorded of it.
func (h *Hub) senjuRevoked(id string) {
	s := h.senjus[id]
	if s == nil {
		return
	}
	if s.conn != nil {
		h.close(s.conn, CloseInvalidCredentials, "registration revoked")
		delete(h.senjuConns, s.conn)
		h.failLogs(s.conn, "Senju の登録が外されました。")
		s.conn = nil
	}
	h.failScreenRequests(func(r *screenRequest) bool { return r.device == id }, "offline", "Senju の登録が外されました。")
	h.failSenjuUpdates(id, "Senju の登録が外されました。")
	h.forgetScreenDevice(id)
	delete(h.senjus, id)
	h.senjuOrder = slices.DeleteFunc(h.senjuOrder, func(x string) bool { return x == id })
	h.broadcastSenju()
}

// senjuRenamed tells of a Senju renamed.
func (h *Hub) senjuRenamed(id, name string) {
	if s := h.senjus[id]; s != nil {
		s.name = name
		h.broadcastSenju()
	}
}

// screensOf is the screens a Senju told, those that have what a screen must have.
func screensOf(v any) []any {
	out := []any{}
	list, _ := array(v)
	for _, x := range list {
		if len(out) == maxScreens {
			break
		}
		id, ok := str(get(x, "id"))
		width, okW := safeInteger(get(x, "width"))
		height, okH := safeInteger(get(x, "height"))
		if !ok || id == "" || jsLen(id) > 100 || !okW || !okH || width < 1 || height < 1 || width > 100_000 || height > 100_000 {
			continue
		}
		screen := map[string]any{"id": id, "width": width, "height": height}
		if name, ok := str(get(x, "name")); ok && name != "" {
			screen["name"] = jsSlice(name, 200)
		}
		if isTrue(get(x, "primary")) {
			screen["primary"] = true
		}
		if scale, ok := finite(get(x, "scale")); ok && scale > 0 && scale <= 16 {
			screen["scale"] = scale
		}
		out = append(out, screen)
	}
	return out
}

// senjuSetPolicy is a browser's senju.policy.set, answered with server.result once every browser and gasho-daemon was
// told. Set "off", every grant of the Senju is forgotten.
func (h *Hub) senjuSetPolicy(c *conn, rid any, msg map[string]any) error {
	s := h.senjus[strOr(get(msg, "device"))]
	if s == nil {
		h.serverResult(c, rid, failed("この Senju は登録されていません。"))
		return nil
	}
	policy, ok := str(get(msg, "policy"))
	if !ok || !slices.Contains(senjuPolicies, policy) {
		h.serverResult(c, rid, failed("端末の設定の指定が正しくありません（off・ask・view・operate のどれか）。"))
		return nil
	}
	if err := store.SetSenjuPolicy(h.ctx, s.id, policy); err != nil {
		h.serverResult(c, rid, failed("端末の設定を保存できませんでした。"))
		return err
	}
	s.policy = policy
	if policy == "off" {
		h.forgetScreenDevice(s.id)
	}
	h.broadcastSenju()
	h.serverResult(c, rid, succeeded())
	return nil
}

// ---- updating a gasho-senju from Gasho (4rtofl/Gasho.Epic#1979) ----
//
// A browser's senju.update goes to that Senju's gasho-senju as update, and its update.result (the update began, or why
// not) comes back to the browser as server.result. How the update goes on is told in the status's `update`, and by
// gasho-senju connecting again as the new version. update is sent only to a gasho-senju whose status had `update`: an
// older one does not know it, and would not answer.

const (
	senjuNotConnected = "この Senju はつながっていません。Senju の機械で gasho-senju が動いているかを確かめてください。"
	senjuUpdateOld    = "この Senju の gasho-senju は、Gasho からの更新に対応していません。Senju の機械で入れ直してください。"
	senjuCannotUpdate = "この Senju は、Gasho から更新できません。"
)

var senjuUpdateSteps = []string{"install", "restart"}

// senjuUpdateRequest is an update passed on to a Senju, waiting for its update.result.
type senjuUpdateRequest struct {
	client *conn
	// requestID is the browser's.
	requestID any
	device    string
}

// senjuUpdateOf is what a gasho-senju says of updating it in its status (SenjuUpdateInfo), kept to what is expected;
// nil when it says none (canUpdate is not a boolean).
func senjuUpdateOf(u any) map[string]any {
	can, ok := get(u, "canUpdate").(bool)
	if !ok {
		return nil
	}
	text := func(v any) (string, bool) {
		s, ok := str(v)
		s = jsSlice(s, maxReason)
		return s, ok && s != ""
	}
	version := func(v any) (string, bool) {
		s, ok := str(v)
		return s, ok && isVersion(s)
	}
	at := func(v any) (any, bool) {
		_, ok := finite(v)
		return v, ok
	}
	out := map[string]any{"canUpdate": can}
	if reason, ok := text(get(u, "reason")); ok {
		out["reason"] = reason
	}
	if p := get(u, "progress"); isObject(p) {
		v, okV := version(get(p, "version"))
		a, okA := at(get(p, "at"))
		if step := get(p, "step"); okV && okA && oneOf(step, senjuUpdateSteps) {
			out["progress"] = map[string]any{"version": v, "step": step, "at": a}
		}
	}
	if f := get(u, "failed"); isObject(f) {
		v, okV := version(get(f, "version"))
		e, okE := text(get(f, "error"))
		if a, okA := at(get(f, "at")); okV && okE && okA {
			out["failed"] = map[string]any{"version": v, "error": e, "at": a}
		}
	}
	if b := get(u, "rolledBack"); isObject(b) {
		from, okF := version(get(b, "from"))
		to, okT := version(get(b, "to"))
		if a, okA := at(get(b, "at")); okF && okT && okA {
			rolledBack := map[string]any{"from": from, "to": to, "at": a}
			if e, ok := text(get(b, "error")); ok {
				rolledBack["error"] = e
			}
			out["rolledBack"] = rolledBack
		}
	}
	return out
}

// senjuUpdate is a browser's senju.update: passed on to its Senju as update, or refused with why. Its answer is the
// Senju's update.result (senjuUpdateResult).
func (h *Hub) senjuUpdate(c *conn, rid any, msg map[string]any) {
	refuse := func(why string) { h.serverResult(c, rid, failed(why)) }
	s := h.senjus[strOr(get(msg, "device"))]
	version, ok := str(get(msg, "version"))
	switch {
	case s == nil:
		refuse("この Senju は登録されていません。")
		return
	case s.conn == nil || !s.told:
		refuse(senjuNotConnected)
		return
	case s.update == nil:
		refuse(senjuUpdateOld)
		return
	case s.update["canUpdate"] != true:
		if reason, ok := s.update["reason"].(string); ok {
			refuse(reason)
		} else {
			refuse(senjuCannotUpdate)
		}
		return
	case !ok || !isVersion(version):
		refuse("バージョンの指定が正しくありません。")
		return
	}
	for _, r := range h.senjuUpdates {
		if r.device == s.id {
			refuse("この Senju は、いま更新しています。")
			return
		}
	}
	hrid := newID()
	r := &senjuUpdateRequest{client: c, requestID: rid, device: s.id}
	h.senjuUpdates[hrid] = r
	h.after(senjuUpdateTimeout, func() {
		if h.senjuUpdates[hrid] == r {
			delete(h.senjuUpdates, hrid)
			h.serverResult(c, rid, failed("Senju から 60 秒のあいだ答えがありませんでした。"))
		}
	})
	h.send(s.conn, map[string]any{"type": "update", "requestId": hrid, "version": version})
}

// senjuUpdateResult is a Senju's update.result: told to the browser that asked.
func (h *Hub) senjuUpdateResult(s *senju, msg map[string]any) {
	rid, _ := str(get(msg, "requestId"))
	r := h.senjuUpdates[rid]
	if r == nil || r.device != s.id {
		return
	}
	delete(h.senjuUpdates, rid)
	if isTrue(get(msg, "ok")) {
		h.serverResult(r.client, r.requestID, succeeded())
		return
	}
	why := jsSlice(strOr(get(msg, "error")), maxReason)
	if why == "" {
		why = "Senju が更新を断りました。"
	}
	h.serverResult(r.client, r.requestID, failed(why))
}

// failSenjuUpdates answers the updates waiting for a Senju's update.result with why there will be none.
func (h *Hub) failSenjuUpdates(device, why string) {
	for rid, r := range h.senjuUpdates {
		if r.device == device {
			delete(h.senjuUpdates, rid)
			h.serverResult(r.client, r.requestID, failed(why))
		}
	}
}

// ---- the commands of the screen tools ----

const (
	stoppedReason = "Senju の止めるスイッチが入っています。人がスイッチを切るまで、画面は使えません。自分で試し直さず、人に知らせてください。"
	offlineReason = "Senju がつながっていません。Senju の機械で gasho-senju が動いているかを、人に確かめてもらってください。"
	policyReason  = "この Senju は、端末の設定で、セッションに使わせないようになっています。"
	notAllowed    = "Gasho サーバーに、人がこの命令を許した記録がありません。もう一度、人に聞いてください。"
	heldReason    = "ほかのセッションが、この Senju を操作しています。操作の許可をこのセッションに移すかを、人に聞いてください。"
)

func screenResultMessage(requestID string, result map[string]any) map[string]any {
	return map[string]any{"type": "screen.result", "requestId": requestID, "result": result}
}

func refusal(kind, reason string) map[string]any {
	return map[string]any{"refused": map[string]any{"kind": kind, "reason": reason}}
}

// screenLevelOf is the level a command needs.
func screenLevelOf(action string) string {
	if action == "screenshot" || action == "zoom" {
		return "view"
	}
	return "operate"
}

// covers: a grant at level have lets a command that needs need go.
func covers(have, need string) bool {
	return have == "operate" || have == "view" && need == "view"
}

// onScreenRequest is a gasho-daemon's screen.request: checked, and passed on to its Senju, or refused.
func (h *Hub) onScreenRequest(d *conn, machine string, msg map[string]any) {
	if !d.senjuTold {
		return
	}
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return
	}
	refuse := func(kind, reason string) { h.send(d, screenResultMessage(rid, refusal(kind, reason))) }
	sid, ok := str(get(msg, "sessionId"))
	if !ok || sid == "" || jsLen(sid) > maxSessionID {
		refuse("failed", "セッションの指定が正しくありません。")
		return
	}
	cmd, _ := get(msg, "command").(map[string]any)
	action := strOr(get(cmd, "type"))
	if !slices.Contains(screenActions, action) {
		refuse("unsupported", "命令の種類が正しくありません。")
		return
	}
	s := h.senjus[strOr(get(msg, "device"))]
	switch {
	case s == nil:
		refuse("offline", "この Senju は登録されていません。")
		return
	case s.conn == nil || !s.told:
		refuse("offline", offlineReason)
		return
	case s.stopped:
		refuse("stopped", stoppedReason)
		return
	case s.needsHuman != "":
		refuse("needsHuman", "Senju は人の操作を待っています（"+s.needsHuman+"）。自分で試し直さず、人に知らせてください。")
		return
	case s.policy == "off":
		refuse("policy", policyReason)
		return
	case s.commands != nil && !slices.Contains(s.commands, any(action)):
		refuse("unsupported", "この Senju は、この命令（"+action+"）をできません。")
		return
	}
	command, ok := senjuCommand(cmd, s.version)
	if !ok {
		refuse("unsupported", "命令を読めませんでした。欄の名前と値を確かめてください。")
		return
	}
	if kind, reason := h.screenAllowed(machine, sid, s, screenLevelOf(action), get(msg, "permissionId")); kind != "" {
		refuse(kind, reason)
		return
	}
	hrid := newID()
	r := &screenRequest{seq: h.nextSeq(), daemon: d, machine: machine, requestID: rid, device: s.id}
	h.screenRequests[hrid] = r
	h.after(screenTimeout, func() {
		if h.screenRequests[hrid] == r {
			delete(h.screenRequests, hrid)
			h.send(d, screenResultMessage(rid, refusal("failed", "Senju から 30 秒のあいだ答えがありませんでした。")))
		}
	})
	h.send(s.conn, map[string]any{
		"type": "screen.request", "requestId": hrid,
		"session": h.screenSessionInfo(screenSession{machine, sid}, s.version), "command": command,
	})
}

// screenAllowed is why a command of a session that needs level may not go to the Senju ("" when it may): its policy
// lets it go, a grant the person gave the session does, or the person's answer "allow" to the question it names
// (permissionID), which is then spent. Operating once is refused while another session may operate the Senju.
func (h *Hub) screenAllowed(machine, sid string, s *senju, level string, permissionID any) (string, string) {
	pid, _ := str(permissionID)
	allow := h.screenAllows[pid]
	if allow != nil && (allow.machine != machine || allow.sessionID != sid || allow.device != s.id) {
		allow = nil
	}
	switch {
	case s.policy == "operate", s.policy == "view" && level == "view":
	case covers(h.screenGrants[screenGrantKey{s.id, machine, sid}], level):
	case allow != nil && covers(allow.level, level):
		if level == "operate" && s.operator != nil && *s.operator != (screenSession{machine, sid}) {
			return "held", heldReason
		}
	default:
		return "notAllowed", notAllowed
	}
	if allow != nil {
		delete(h.screenAllows, pid)
	}
	return "", ""
}

// senjuCommand is a command as a gasho-senju of version is sent it: the fields its version knows, each checked; false
// when it cannot be read (a field of a wrong value, or one it must have missing).
func senjuCommand(cmd map[string]any, version string) (map[string]any, bool) {
	action := strOr(cmd["type"])
	out := map[string]any{"type": action}
	for field, since := range screenCommandFields[action] {
		v, has := cmd[field]
		if !has || !senjuKnows(version, since) {
			continue
		}
		if !screenFieldOK(field, v) {
			return nil, false
		}
		out[field] = v
	}
	for _, field := range screenCommandRequired[action] {
		if _, has := out[field]; !has {
			return nil, false
		}
	}
	return out, true
}

// senjuKnows: a gasho-senju of version knows a field brought by since. One of no version ("") is sent every field
// (the browsers' SenjuInfo); one that told no version it can be read as knows the first ones only.
func senjuKnows(version, since string) bool {
	if version == "" {
		return true
	}
	return atLeast(version, since)
}

// versionOf is a version a part said: "" when it is not a string, or longer than 64.
func versionOf(v any) string {
	if s, ok := str(v); ok && len(s) <= 64 {
		return s
	}
	return ""
}

// atLeast is whether version (x.y.z; anything after a - or a + is not looked at) is want or newer. A version that is
// not x.y.z is not.
func atLeast(version, want string) bool {
	a, ok1 := versionNumbers(version)
	b, ok2 := versionNumbers(want)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return true
}

func versionNumbers(v string) ([3]uint64, bool) {
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out [3]uint64
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func screenFieldOK(field string, v any) bool {
	between := func(lo, hi int64) bool {
		n, ok := safeInteger(v)
		return ok && n >= lo && n <= hi
	}
	text := func(most int) bool {
		s, ok := str(v)
		return ok && s != "" && jsLen(s) <= most
	}
	switch field {
	case "screen", "modifiers":
		return text(100)
	case "keys":
		return text(200)
	case "text":
		return text(10_000)
	case "x", "y", "toX", "toY":
		return between(0, 100_000)
	case "width", "height":
		return between(1, 100_000)
	case "dx", "dy":
		return between(-1000, 1000)
	case "count":
		return between(1, 100)
	case "button":
		return oneOf(v, mouseButtons)
	case "screenshot":
		return isBool(v)
	}
	return false
}

// screenResultOf is a Senju's answer as gasho-daemon is told it: only the fields it knows (it drops a message with a
// field it does not know), each checked.
func screenResultOf(v any) map[string]any {
	out := map[string]any{}
	if img := get(v, "image"); isObject(img) {
		mime, okM := str(get(img, "mime"))
		data, okD := str(get(img, "data"))
		width, okW := safeInteger(get(img, "width"))
		height, okH := safeInteger(get(img, "height"))
		if okM && mime != "" && jsLen(mime) <= 100 && okD && okW && okH && width > 0 && height > 0 {
			image := map[string]any{"mime": mime, "data": data, "width": width, "height": height}
			if screen, ok := str(get(img, "screen")); ok && screen != "" && jsLen(screen) <= 100 {
				image["screen"] = screen
			}
			out["image"] = image
		}
	}
	if text, ok := str(get(v, "text")); ok {
		out["text"] = text
	}
	if r := get(v, "refused"); isObject(r) {
		kind := strOr(get(r, "kind"))
		if !slices.Contains(refusalKinds, kind) {
			kind = "failed"
		}
		reason := jsSlice(strOr(get(r, "reason")), maxReason)
		if reason == "" {
			reason = "Senju が命令を断りました。"
		}
		out["refused"] = map[string]any{"kind": kind, "reason": reason}
	}
	if len(out) == 0 {
		return refusal("failed", "Senju の答えを読めませんでした。")
	}
	return out
}

// failScreenRequests refuses the commands waiting for a Senju that match, in the order they were passed on.
func (h *Hub) failScreenRequests(match func(*screenRequest) bool, kind, reason string) {
	var failing []*screenRequest
	for rid, r := range h.screenRequests {
		if match(r) {
			delete(h.screenRequests, rid)
			failing = append(failing, r)
		}
	}
	slices.SortFunc(failing, func(a, b *screenRequest) int { return cmp.Compare(a.seq, b.seq) })
	for _, r := range failing {
		h.send(r.daemon, screenResultMessage(r.requestID, refusal(kind, reason)))
	}
}

// ---- the questions with `screen` ----

// shownSessions is a working server's list of sessions as the browsers are told it: of the sessions of one id, and of
// the questions of one id in a session, the first one only, so that what a browser shows is what an answer is taken to
// be to; the questions with `screen` and with `browser` as the Gasho server makes them (screenQuestion,
// browserQuestion), those it cannot make left out; and what a session tells of the orchestration as orchestrationOf
// keeps it. The rest is as the working server told it. It makes the same of the same list, and of one it made already:
// a list told again changes nothing for the browsers.
func (h *Hub) shownSessions(machine string, list []any) []any {
	shown := make([]any, 0, len(list))
	told := make(map[string]bool, len(list))
	for _, s := range list {
		if sid := strOr(get(s, "sessionId")); !told[sid] {
			told[sid] = true
			shown = append(shown, orchestrationOf(s))
		}
	}
	for i, s := range shown {
		requests, ok := array(get(s, "permissionRequests"))
		if !ok || len(requests) == 0 {
			continue
		}
		me := screenSession{machine, strOr(get(s, "sessionId"))}
		kept := make([]any, 0, len(requests))
		asked := make(map[string]bool, len(requests))
		for _, r := range requests {
			if ask := get(r, "screen"); defined(ask) && ask != nil {
				q := h.screenQuestion(me, r, shown)
				if q == nil {
					continue
				}
				r = q
			} else if ask := get(r, "browser"); defined(ask) && ask != nil {
				q := browserQuestion(r)
				if q == nil {
					continue
				}
				r = q
			}
			if pid, ok := str(get(r, "id")); ok {
				if asked[pid] {
					continue
				}
				asked[pid] = true
			}
			kept = append(kept, r)
		}
		// Not changed in place: it may be the one of the list before, which the new list is compared with.
		session := clone(s.(map[string]any))
		session["permissionRequests"] = kept
		shown[i] = session
	}
	return shown
}

// screenQuestion is a question with `screen` of a session as the browsers are told it. Of what gasho-daemon told, only
// its id, its time, and the Senju and the level it asks for are read. The rest is what the Gasho server knows: the
// Senju's registered name, the session that may operate it now when that is another one (holder), and its words, which
// are those of gasho-daemon (QUESTION_TOOL and always_words in its senju.rs). nil when the Senju is not registered,
// there is no such level, or it has no id. list is the sessions of the working server told with it.
func (h *Hub) screenQuestion(me screenSession, r any, list []any) map[string]any {
	pid, ok := str(get(r, "id"))
	ask := screenAskOf(r)
	s, words := h.senjus[ask.device], screenLevelWords[ask.level]
	if !ok || s == nil || words == "" {
		return nil
	}
	at := get(r, "at")
	if _, ok := finite(at); !ok {
		at = 0
	}
	screen := map[string]any{"device": s.id, "deviceName": s.name, "level": ask.level}
	summary := s.name + "の画面を" + words
	always := "このセッションのあいだ、画面を" + words
	if holder := h.screenHolder(me, s, list); holder != nil && ask.level == "operate" {
		screen["holder"] = holder
		name := strOr(holder["name"])
		if name == "" {
			name = strOr(holder["sessionId"])
		}
		summary += "（いまは「" + name + "」が操作できます）"
		always += "（ほかのセッションから移す）"
	}
	return map[string]any{
		"id": pid, "toolName": screenTool, "input": "", "summary": summary, "at": at, "always": always, "screen": screen,
	}
}

// screenHolder is the session that may operate a Senju now, when it is another one than me: nil when there is none.
// One of me's working server is looked for in the list told now (list), which it may have left.
func (h *Hub) screenHolder(me screenSession, s *senju, list []any) map[string]any {
	if s.operator == nil || *s.operator == me {
		return nil
	}
	if s.operator.machine != me.machine {
		return h.screenSessionInfo(*s.operator, "")
	}
	session := sessionIn(list, s.operator.sessionID)
	if !defined(session) {
		return nil
	}
	return screenSessionOf(*s.operator, session, "")
}

// screenAskOf is what a question asks for.
func screenAskOf(r any) screenAsk {
	ask := get(r, "screen")
	return screenAsk{device: strOr(get(ask, "device")), level: strOr(get(ask, "level"))}
}

// rememberAsks remembers what each question of a list told to the browsers asks for, as they were first told it on this
// gasho-daemon's connection, the questions that ask for no screen too (screenLeave). Past maxShownAsks, those no
// longer in the list are forgotten; one there is no room for is not remembered, and an answer to it gives no leave.
func (c *conn) rememberAsks(list []any) {
	each := func(f func(pid string, ask screenAsk)) {
		for _, s := range list {
			requests, _ := array(get(s, "permissionRequests"))
			for _, r := range requests {
				if pid, ok := str(get(r, "id")); ok && jsLen(pid) <= maxPermissionID {
					f(pid, screenAskOf(r))
				}
			}
		}
	}
	listed := map[string]bool{}
	each(func(pid string, _ screenAsk) { listed[pid] = true })
	if len(c.asks)+len(listed) > maxShownAsks {
		maps.DeleteFunc(c.asks, func(pid string, _ shownAsk) bool { return !listed[pid] })
	}
	if c.asks == nil {
		c.asks = map[string]shownAsk{}
	}
	each(func(pid string, ask screenAsk) {
		first, known := c.asks[pid]
		if !known {
			if len(c.asks) >= maxShownAsks {
				return
			}
			first.screenAsk = ask
		}
		first.changed = first.changed || ask != first.screenAsk
		c.asks[pid] = first
	})
}

// ---- what the person allowed ----

// recordScreenOperation records what a person's command relayed to a gasho-daemon told of the Senjus: an answer to a
// question with `screen`, screen.grant, screen.revoke. Only for a gasho-daemon told the Senjus.
func (h *Hub) recordScreenOperation(d *conn, machine string, cmd map[string]any) {
	if !d.senjuTold {
		return
	}
	sid := strOr(cmd["sessionId"])
	switch strOr(cmd["type"]) {
	case "permission.answer":
		pid := strOr(cmd["permissionId"])
		if a := h.screenAllows[pid]; a != nil && a.machine == machine && a.sessionID == sid && cmd["decision"] == "deny" {
			delete(h.screenAllows, pid)
		}
		ask, ok := h.screenLeave(d, machine, cmd)
		switch {
		case !ok:
		case cmd["decision"] == "allow":
			h.screenAllows[pid] = &screenAllow{machine: machine, sessionID: sid, device: ask.device, level: ask.level}
		default:
			h.grantScreen(machine, sid, ask.device, ask.level)
		}
	case "screen.grant":
		h.grantScreen(machine, sid, strOr(cmd["device"]), strOr(cmd["level"]))
	case "screen.revoke":
		h.revokeScreen(machine, sid, strOr(cmd["device"]))
	}
}

// screenLeave is what the person's answer to a question ("allow" or "always") gives its session leave for; false when
// it gives none: a question without `screen`, or one that does not ask for what the browsers were first told it asks
// for (rememberAsks). gasho-daemon asks anew, in a question of another id, once it is refused.
func (h *Hub) screenLeave(d *conn, machine string, cmd map[string]any) (screenAsk, bool) {
	pid := strOr(cmd["permissionId"])
	r := h.permissionRequest(machine, strOr(cmd["sessionId"]), pid)
	ask := screenAskOf(r)
	if first, ok := d.asks[pid]; !d.senjuTold || !ok || first.changed || first.screenAsk != ask {
		return ask, false
	}
	switch cmd["decision"] {
	case "allow":
		// With a holder, "allow" is not offered: only "always" moves the grant.
		return ask, h.senjus[ask.device] != nil && !defined(get(get(r, "screen"), "holder"))
	case "always":
		return ask, h.canGrantScreen(ask.device, ask.level)
	}
	return ask, false
}

// canGrantScreen: a session can be granted a Senju at level now.
func (h *Hub) canGrantScreen(device, level string) bool {
	s := h.senjus[device]
	return s != nil && !s.stopped && s.policy != "off" && slices.Contains(screenLevels, level)
}

// grantScreen lets a session use a Senju at level for the rest of its life. Operating moves the grant from the session
// that had it (the operator), which keeps viewing.
func (h *Hub) grantScreen(machine, sid, device, level string) {
	if !h.canGrantScreen(device, level) {
		return
	}
	s := h.senjus[device]
	me := screenSession{machine, sid}
	if level == "operate" && (s.operator == nil || *s.operator != me) {
		if s.operator != nil {
			before := screenGrantKey{device, s.operator.machine, s.operator.sessionID}
			if h.screenGrants[before] == "operate" {
				h.screenGrants[before] = "view"
			}
		}
		s.operator = &me
	}
	key := screenGrantKey{device, machine, sid}
	if !covers(h.screenGrants[key], level) {
		h.screenGrants[key] = level
	}
	h.broadcastSenju()
}

// revokeScreen takes a session's grant of a Senju back, with the answers "allow" not spent yet.
func (h *Hub) revokeScreen(machine, sid, device string) {
	delete(h.screenGrants, screenGrantKey{device, machine, sid})
	for pid, a := range h.screenAllows {
		if a.machine == machine && a.sessionID == sid && a.device == device {
			delete(h.screenAllows, pid)
		}
	}
	if s := h.senjus[device]; s != nil && s.operator != nil && *s.operator == (screenSession{machine, sid}) {
		s.operator = nil
		h.broadcastSenju()
	}
}

// forgetScreen forgets the grants, the answers "allow" and the operators that match.
func (h *Hub) forgetScreen(match func(device, machine, sid string) bool) {
	for k := range h.screenGrants {
		if match(k.device, k.machine, k.sessionID) {
			delete(h.screenGrants, k)
		}
	}
	for pid, a := range h.screenAllows {
		if match(a.device, a.machine, a.sessionID) {
			delete(h.screenAllows, pid)
		}
	}
	changed := false
	for _, id := range h.senjuOrder {
		s := h.senjus[id]
		if s.operator != nil && match(id, s.operator.machine, s.operator.sessionID) {
			s.operator = nil
			changed = true
		}
	}
	if changed {
		h.broadcastSenju()
	}
}

// forgetScreenDevice forgets all that was recorded of a Senju (it stopped, was set off, or revoked).
func (h *Hub) forgetScreenDevice(device string) {
	h.forgetScreen(func(d, _, _ string) bool { return d == device })
}

// forgetScreenMachine forgets all that was recorded of a working server's sessions, and the commands of its gasho-daemon
// waiting for an answer: its connection went, or a new one said hello.
func (h *Hub) forgetScreenMachine(machine string) {
	if machine == "" {
		return
	}
	h.forgetScreen(func(_, m, _ string) bool { return m == machine })
	for rid, r := range h.screenRequests {
		if r.machine == machine {
			delete(h.screenRequests, rid)
		}
	}
}

// forgetEndedScreenSessions forgets what was recorded of the sessions a working server no longer has.
func (h *Hub) forgetEndedScreenSessions(machine string) {
	live := map[string]bool{}
	for _, s := range h.sessions(machine) {
		live[strOr(get(s, "sessionId"))] = true
	}
	h.forgetScreen(func(_, m, sid string) bool { return m == machine && !live[sid] })
}
