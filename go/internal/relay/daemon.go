// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// ---- gasho-daemons ----

func (h *Hub) onDaemonMessage(c *conn, msg map[string]any, raw map[string]json.RawMessage) error {
	if !h.daemonConns[c] {
		return nil
	}
	t := strOr(msg["type"])
	if t == "hello" {
		return h.hello(c, msg)
	}
	id := c.machine
	if id == "" {
		h.turnAway(c, "gasho-daemon", "hello first")
		return nil
	}
	m := h.machines[id]
	if m == nil {
		return nil
	}
	m["lastSeen"] = now()
	switch t {
	case "sessions":
		sessions, leftOut, ok := sessionsOf(msg["sessions"])
		if !ok {
			return nil
		}
		c.sessionsTold, c.sessionsAsked = true, false
		c.sessionIDs, c.leftOutIDs = sessionIDsOf(msg["sessions"])
		return h.sessionsTaken(c, id, m, sessions, leftOut)
	case "sessions.changed":
		// Only the sessions that changed, from a gasho-daemon told it may (hub.features): applied to the list before,
		// they make the whole list, taken as the whole list told is. When they cannot make it, or nothing was told on
		// this connection to apply them to, the list stays as it is and the whole list is asked for. docs/sessions.md.
		before, _ := array(m["sessions"])
		sessions, ids, leftOut, ok := changedSessions(before, c.sessionIDs, c.leftOutIDs, msg)
		if !c.sessionsTold || c.sessionsAsked || !ok {
			h.askSessions(c)
			return nil
		}
		c.sessionIDs, c.leftOutIDs = ids, leftOut
		return h.sessionsTaken(c, id, m, sessions, len(leftOut))
	case "memory":
		if memory := get(msg, "memory"); isMemory(memory) {
			h.memory[id] = memory
			h.broadcast(map[string]any{"type": "machine.memory", "machine": id, "memory": memory})
		} else {
			h.forgetMemory(id)
		}
	case "monitor":
		h.monitorSample(c, raw["sample"])
	case "usage":
		h.usageRead(id, msg)
	case "token.days":
		days := tokenDaysOf(get(msg, "days"))
		h.tellTokenDays[id] = true
		kept := make([]store.TokenDay, len(days))
		told := make([]any, len(days))
		for i, d := range days {
			kept[i] = store.TokenDay{Day: d.Day, Tokens: d.Tokens}
			told[i] = []any{d.Day, d.Tokens}
		}
		// Without days, it only forgets old ones, which changes nothing most of the time (as MarkRead): only a failure
		// tells how writes go. With days, it writes them, and its working ends the failures of token_days.
		if err := store.SaveTokenDays(h.ctx, id, kept, now()); err != nil || len(kept) > 0 {
			h.kept("token_days", err)
		}
		h.broadcast(map[string]any{"type": "token.days.update", "machine": id, "days": told})
	case "transcript.append":
		entries, leftOut := transcriptEntriesOf(get(msg, "entries"))
		h.logLeftOutEntries(id, get(msg, "sessionId"), leftOut)
		if leftOut > 0 {
			msg["entries"] = entries
		}
		h.transcriptAppend(id, msg)
	case "transcript.turn":
		if isObject(get(msg, "turn")) {
			h.transcriptTurn(id, msg)
		}
	case "capabilities":
		// A connection replaced is taken from until it has closed: what it says it can do is not what the one in its place
		// can (hello).
		if h.daemons[id] != c {
			return nil
		}
		h.capabilities(m, msg)
		h.broadcastMachine(id)
		h.monitorSaid(c, msg)
		// A default model of Claude Code's list is told only once the working server's list has it (launchModelFor).
		if err := h.sendLaunchDefaultsOnceListed(c); err != nil {
			return err
		}
		h.daemonBetaSaid(c, msg)
		h.senjuSaid(c, msg)
	case "repos":
		if repos, ok := array(get(msg, "repos")); ok {
			m["repos"] = repos
		} else {
			m["repos"] = []any{}
		}
		h.broadcastMachine(id)
	case "automations":
		m["automations"] = automationsOf(get(msg, "automations"))
		h.broadcastMachine(id)
	case "scheduledMessages":
		m["scheduledMessages"] = scheduledMessagesOf(get(msg, "messages"))
		h.broadcastMachine(id)
	case "automationRun":
		if run := automationRunOf(get(msg, "run")); run != nil {
			h.broadcast(map[string]any{"type": "automationRun", "machine": id, "run": run})
		}
	case "command.result":
		rid, ok := str(get(msg, "requestId"))
		cmd := h.commands[rid]
		if !ok || cmd == nil {
			return nil
		}
		delete(h.commands, rid)
		result := get(msg, "result")
		if isAccountCommand(cmd.kind) {
			result = accountResultOf(result, cmd.secret)
		}
		h.send(cmd.client, obj("type", "command.result", "requestId", cmd.clientRequestID, "machine", id, "result", result))
	case "transcript.page":
		h.transcriptPage(id, raw)
	case "git.graph":
		rid, _ := str(get(msg, "requestId"))
		req := h.pending[rid]
		if req == nil || req.kind != graphRequest {
			return nil
		}
		delete(h.pending, rid)
		h.send(req.client, obj("type", "git.graph", "machine", id, "sessionId", get(msg, "sessionId"), "repo", req.repo,
			"graph", get(msg, "graph"), "error", get(msg, "error")))
	case "media", "plugin.asset":
		h.onMedia(id, t, msg)
	case "dir", "file":
		rid, _ := str(get(msg, "requestId"))
		req := h.pending[rid]
		want := dirRequest
		if t == "file" {
			want = fileRequest
		}
		if req == nil || !defined(req.path) || req.kind != want {
			return nil
		}
		delete(h.pending, rid)
		h.send(req.client, obj("type", t, "machine", id, "sessionId", req.sessionID, "path", req.path, t, get(msg, t), "error", get(msg, "error")))
	case "plugin.status":
		// It says this whenever its plugins change; the browsers hear of the plugin API only when it changed.
		api := undefined
		if a, ok := str(get(msg, "api")); ok {
			api = jsSlice(a, 20)
		}
		// wasmApi: the plugin API 2 whose components it runs, while wasm-plugins is enabled for it.
		wasmAPI := undefined
		if a, ok := str(get(msg, "wasmApi")); ok {
			wasmAPI = jsSlice(a, 20)
		}
		if !jsEq(api, get(m, "pluginApi")) || !jsEq(wasmAPI, get(m, "wasmApi")) {
			set(m, "pluginApi", api)
			set(m, "wasmApi", wasmAPI)
			h.broadcastMachine(id)
		}
		return h.onPluginDaemonMessage(id, c, msg)
	case "terminal.opened", "terminal.output", "terminal.exit":
		h.onTerminalDaemonMessage(id, t, msg, raw)
	case "browser.opened", "browser.state", "browser.frame", "browser.element", "browser.console", "browser.selection", "browser.select",
		"browser.ports", "browser.data.cleared", "browser.cursor", "browser.focus", "browser.closed", "browser.refused":
		h.onBrowserDaemonMessage(c, id, t, msg, raw)
	case "html.opened", "html.state", "html.frame", "html.blocked", "html.focus", "html.reveal", "html.selection", "html.select",
		"html.source", "html.closed", "html.refused":
		h.onHTMLDaemonMessage(c, id, t, msg, raw)
	case "plugin.code.get", "plugin.response", "plugin.event", "plugin.shared.set", "plugin.hub.call":
		return h.onPluginDaemonMessage(id, c, msg)
	case "plugin.operation":
		h.onPluginOperation(id, msg)
	case "plugin.view.tree", "plugin.view.result", "plugin.view.invalidate", "plugin.view.screen", "plugin.view.refresh":
		return h.onViewDaemonMessage(id, t, msg, raw)
	case "worktree.name":
		rid, ok := str(get(msg, "requestId"))
		if !ok || jsLen(rid) > 100 {
			return nil
		}
		result, err := h.nameWorktree(id, get(msg, "path"), get(msg, "name"))
		if err != nil {
			return err
		}
		h.send(c, map[string]any{"type": "worktree.name.result", "requestId": rid, "result": result})
	case "worktree.removed":
		h.broadcast(map[string]any{"type": "worktree.removed", "machine": id})
	case "setup.tool":
		h.onSetupTool(id, msg)
	case "hook":
		return h.onHook(id, msg)
	case "screen.request":
		h.onScreenRequest(c, id, msg)
	}
	return nil
}

func (h *Hub) hello(c *conn, msg map[string]any) error {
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
		h.turnAway(c, "gasho-daemon", "invalid credentials")
		return nil
	}
	if previous := h.daemons[device.ID]; previous != nil && previous != c && h.daemonConns[previous] {
		h.close(previous, CloseReplaced, "replaced by a new connection")
	}
	// The samples of the connection it replaces are over: each starts without being asked for any.
	if previous := h.daemons[device.ID]; previous != nil {
		h.monitorEnded(previous)
	}
	c.machine = device.ID
	c.who = named("gasho-daemon", device.Name, device.ID)
	hublog.Logf("%s connected from %s, version %q", c.who, hublog.Host(c.remote), loggedVersion(get(msg, "daemonVersion")))
	// The views of the connection it replaces ended with it: gasho-daemon starts each connection without any.
	h.onBrowserDaemonClose(device.ID, browserGone)
	h.onHTMLDaemonClose(device.ID, browserGone)
	h.daemons[device.ID] = c
	// What was recorded of the person's leave for the screens of Senjus lasts while one connection does.
	h.forgetScreenMachine(device.ID)
	m := h.machines[device.ID]
	if m == nil {
		m = map[string]any{"id": device.ID, "name": device.Name, "connected": false, "lastSeen": now(), "sessions": []any{}, "sessionsSeq": int64(0)}
		h.machines[device.ID] = m
		h.order = append(h.order, device.ID)
		// It may have handed them over before it first connects.
		if err := h.worktreesKept(device.ID); err != nil {
			return err
		}
	}
	m["name"] = device.Name
	m["connected"] = true
	m["lastSeen"] = now()
	set(m, "daemonVersion", stringOrUndefined(msg["daemonVersion"]))
	// Said again by its capabilities and plugin.status; an update that ended with the restart is over.
	delete(m, "update")
	delete(m, "pluginApi")
	delete(m, "wasmApi")
	// The screens ask about their worktrees when a connected working server says it can: what the connection before said
	// would have them ask before this one says it (4rtofl/Gasho.Epic#1082).
	delete(m, "canCheckWorktrees")
	// Nor are the tools asked of an older one put back in its place, which would not answer (4rtofl/Gasho.Epic#2163).
	delete(m, "canSetUpTools")
	// Nor does a screen watch the load of one that does not read it (4rtofl/Gasho.Epic#2234).
	delete(m, "canMonitor")
	h.saveMachine(m)
	h.kept("devices", store.TouchDevice(h.ctx, device.ID, now()))
	h.send(c, map[string]any{"type": "welcome"})
	// It may tell only the sessions that changed (sessions.changed); one that does not know it passes it by and tells
	// the whole list, as before. docs/sessions.md.
	// plugin.hub: it relays the daemon parts' hub.call to the hub parts (plugin.hub.call, hubparts.go).
	h.send(c, map[string]any{"type": "hub.features", "features": []any{"sessions.changed", "plugin.hub"}})
	// gasho-daemon forgets it at each welcome; one that does not know it passes it by.
	h.send(c, appFeaturesMessage(h.appFeaturesTaken()))
	h.sendMachineName(c, device.Name)
	// Nothing to tell when neither is set: gasho-daemon starts each connection without them.
	effort, err := h.defaultEffort()
	if err != nil {
		return err
	}
	model, err := h.defaultModel()
	if err != nil {
		return err
	}
	// A model of Claude Code's list waits for the capabilities, which say whether this gasho-daemon takes it: an older
	// one does not take launch.defaults with it at all.
	if !isAlias(model) {
		model = ""
	}
	if effort != "" || model != "" {
		h.send(c, launchDefaults(effort, model))
	}
	agentDefaults, err := h.agentDefaults()
	if err != nil {
		return err
	}
	if len(agentDefaults) > 0 {
		h.send(c, map[string]any{"type": "agent.defaults", "defaults": agentDefaults})
	}
	orchestration, err := h.orchestrationSettings()
	if err != nil {
		return err
	}
	if len(orchestration) > 0 {
		h.send(c, orchestrationMessage(orchestration))
	}
	h.broadcastMachine(device.ID)
	// What the connection it replaces told: this gasho-daemon may be one that does not tell it.
	h.forgetMemory(device.ID)
	return h.onPluginDaemonReady(c)
}

// sessionsTaken takes a working server's whole list of sessions, as it told it (sessions) or as made of the sessions
// that changed (sessions.changed), on its connection c.
func (h *Hub) sessionsTaken(c *conn, id string, m map[string]any, sessions []any, leftOut int) error {
	// A working server tells its sessions again on every change: the same left out are logged once.
	if leftOut != h.leftOutSessions[id] {
		if leftOut > 0 {
			hublog.Warnf("%s: left out %d session(s) without the fields a session must have", strOr(m["name"]), leftOut)
		}
		h.leftOutSessions[id] = leftOut
	}
	sessions = h.shownSessions(id, sessions)
	c.rememberAsks(sessions)
	if err := h.takeSessions(id, m, sessions); err != nil {
		return err
	}
	h.forgetEndedScreenSessions(id)
	h.hubDaemonsChanged()
	return nil
}

// sendMachineName tells a gasho-daemon the name its working server has in Gasho (machine.name), which its plugins are
// told (host.machine): it knows only its host name. One that does not know the message passes it by.
func (h *Hub) sendMachineName(c *conn, name string) {
	h.send(c, map[string]any{"type": "machine.name", "name": name})
}

// askSessions asks a gasho-daemon for its whole list of sessions (sessions.get), once until it tells it: what changed
// that it tells before is not applied, being of a list the whole one tells anew.
func (h *Hub) askSessions(c *conn) {
	if c.sessionsAsked {
		return
	}
	c.sessionsAsked = true
	h.send(c, map[string]any{"type": "sessions.get"})
}

func stringOrUndefined(v any) any {
	if s, ok := str(v); ok {
		return s
	}
	return undefined
}

// capabilities keeps what a working server's gasho-daemon says it can do.
func (h *Hub) capabilities(m, msg map[string]any) {
	set(m, "canLaunch", get(msg, "canLaunch"))
	set(m, "folders", get(msg, "folders"))
	folderRepos := undefined
	if _, ok := array(get(msg, "folderRepos")); ok {
		folderRepos = get(msg, "folderRepos")
	}
	set(m, "folderRepos", folderRepos)
	models := undefined
	if list, ok := array(get(msg, "models")); ok {
		kept := []any{}
		for _, o := range list {
			name, ok := str(get(o, "name"))
			if isAlias(get(o, "id")) && ok && jsLen(name) >= 1 && jsLen(name) <= 60 {
				kept = append(kept, map[string]any{"id": get(o, "id"), "name": name})
			}
		}
		models = kept
	}
	set(m, "models", models)
	// The models the default account offers, which the sessions started from now on choose among (4rtofl/Gasho.Epic#1159).
	set(m, "modelCatalog", catalogOf(get(msg, "modelCatalog")))
	sub := undefined
	if s, ok := str(get(msg, "claudeSubscriptionType")); ok && isSubscriptionType(s) {
		sub = s
	}
	set(m, "claudeSubscriptionType", sub)
	modelsAt := undefined
	if _, ok := finite(get(msg, "modelsAt")); ok {
		modelsAt = get(msg, "modelsAt")
	}
	set(m, "modelsAt", modelsAt)
	set(m, "features", featuresOf(get(msg, "features")))
	for _, key := range []string{"canResume", "canEnd", "canRemoveWorktree", "canCheckWorktrees", "canSetUpTools", "canMonitor", "canListSkills", "canReadUsage", "canTerminal", "canManageAccounts", "canCancelInput", "canAutomations", "canReactions", "canListCloneable", "canPickAccount", "canPickCodexAccount", "canReadAccountUsage", "canReadAntigravityUsage", "canManageAntigravityAccounts", "canPickAntigravityAccount", "canAddApiAccount", "canPinSessions", "canSwitchAccount", "canScheduleMessages", "canSetAccountCvp", "canSenju", "canLaunchTables", "canLaunchG2rusl", "canBrowser", "canLaunchBrowser", "canHtml", "canLaunchHtml", "canLaunchOrchestration", "canLaunchAgentModel", "canReadGitHubRefs", "canResolveGitHubRefs", "canReadFileEncodings", "canTakePluginCaller"} {
		v := undefined
		if isTrue(get(msg, key)) {
			v = true
		}
		set(m, key, v)
	}
	set(m, "agents", agentsOf(get(msg, "agents")))
	set(m, "accounts", machineAccountsOf(get(msg, "accounts")))
	set(m, "profiles", profilesOf(get(msg, "profiles")))
	set(m, "orchestrationDefaults", orchestrationDefaultsOf(get(msg, "orchestrationDefaults")))
	set(m, "update", updateInfoFor(strOr(m["daemonVersion"]), get(msg, "update")))
	host := machineHostOf(get(msg, "host"))
	h.keepHost(strOr(m["id"]), m["host"], host)
	set(m, "host", host)
}

// isSubscriptionType is ^[a-z][a-z0-9_-]{0,31}$.
func isSubscriptionType(s string) bool {
	if len(s) < 1 || len(s) > 32 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if c := s[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// transcriptPage relays a page of a transcript to the browser that asked for it, its entries as they came (those left
// out aside).
func (h *Hub) transcriptPage(id string, raw map[string]json.RawMessage) {
	var rid string
	if json.Unmarshal(raw["requestId"], &rid) != nil {
		return
	}
	req := h.pending[rid]
	if req == nil || req.kind != transcriptRequest {
		return
	}
	delete(h.pending, rid)
	pairs := make([]any, 0, 2*len(raw)+4)
	pairs = append(pairs, "type", "transcript.page")
	// The page's own machine, if it says one, stands (as {type, machine, ...rest} in the TypeScript gasho-hub).
	if _, ok := raw["machine"]; !ok {
		pairs = append(pairs, "machine", id)
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		if k != "type" && k != "requestId" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		v := raw[k]
		if k == "entries" {
			var leftOut int
			v, leftOut = keptEntries(v)
			h.logLeftOutEntries(id, req.sessionID, leftOut)
		}
		pairs = append(pairs, k, v)
	}
	h.sendBytes(req.client, object(pairs...))
}

// keptEntries is a page's entries without those transcriptEntriesOf leaves out, each as it came, and how many it left
// out. What is not a list is kept as it is. A page (up to 16 MB) is decoded once; it is split into the bytes of each
// entry only when one is left out.
func keptEntries(raw json.RawMessage) (json.RawMessage, int) {
	var entries []any
	if json.Unmarshal(raw, &entries) != nil || entries == nil {
		return raw, 0
	}
	var list []json.RawMessage
	if !slices.ContainsFunc(entries, func(e any) bool { return !isTranscriptEntry(e) }) || json.Unmarshal(raw, &list) != nil {
		return raw, 0
	}
	kept := make([][]byte, 0, len(list))
	for i, e := range list {
		if isTranscriptEntry(entries[i]) {
			kept = append(kept, e)
		}
	}
	return slices.Concat([]byte("["), bytes.Join(kept, []byte(",")), []byte("]")), len(list) - len(kept)
}

func (h *Hub) logLeftOutEntries(id string, sessionID any, leftOut int) {
	if leftOut > 0 {
		hublog.Warnf("%s: left out %d entr(ies) of session %s without the fields an entry must have", strOr(get(h.machines[id], "name")), leftOut, jsString(sessionID))
	}
}

func (h *Hub) onHook(id string, msg map[string]any) error {
	ev := get(msg, "event")
	if !isHookEvent(ev) {
		return nil
	}
	event := boundedHook(ev.(map[string]any))
	event["machine"] = id
	if slices.Contains(toolHookEvents, event["event"]) {
		h.keepToolHook(event)
	} else {
		h.kept("events", store.AddEvent(h.ctx, event))
	}
	h.broadcast(map[string]any{"type": "event", "event": event})
	sessionID := strOr(event["sessionId"])
	session := undefined
	if list, ok := array(get(h.machines[id], "sessions")); ok {
		for _, s := range list {
			if sid, ok := str(get(s, "sessionId")); ok && sid == sessionID {
				session = s
				break
			}
		}
	}
	// Gasho shows only the sessions it started; one known to be started elsewhere gets no notification.
	if defined(session) && !truthy(get(session, "managed")) {
		return nil
	}
	made := notificationFor(id, event, session, newID())
	lastUnread := false
	if last := h.gate.lastOf(id, sessionID); last != "" {
		var err error
		if lastUnread, err = store.NotificationUnread(h.ctx, last); err != nil {
			return err
		}
	}
	if !h.gate.pass(id, event, made, func(string) bool { return lastUnread }) || made == nil {
		return nil
	}
	h.kept("notifications", store.AddNotification(h.ctx, made))
	h.broadcast(map[string]any{"type": "notification", "notification": made})
	if h.src.Notify == nil {
		return nil
	}
	// The badge counts this session too when the notification is what makes it wait.
	badge := h.waitingCount()
	if made["kind"] == "permission" && strOr(get(session, "status")) != "waiting" {
		badge++
	}
	label := sessionLabel(session, sessionID)
	var onScreen []string
	for _, c := range h.clients {
		if h.onScreen(c.device) {
			onScreen = append(onScreen, c.device)
		}
	}
	notify := h.src.Notify
	hublog.Go(func() { notify(made, label, badge, onScreen) })
	return nil
}

// toolHookEvents are the hooks of tools. They are most of the hooks there are, and of use only while recent (what a
// session is working on, the plugins' useSessionActivity), so they are kept in memory rather than in hub.db, and are
// gone once gasho-hub restarts (4rtofl/Gasho.Epic#44).
var toolHookEvents = []any{"PreToolUse", "PostToolUse", "PostToolUseFailure"}

// keepToolHook keeps a hook of a tool among the latest recentEvents.
func (h *Hub) keepToolHook(event map[string]any) {
	h.toolHooks = append(h.toolHooks, event)
	if len(h.toolHooks) > recentEvents {
		h.toolHooks = slices.Delete(h.toolHooks, 0, len(h.toolHooks)-recentEvents)
	}
}

// withToolHooks is the latest recentEvents of the events of hub.db (oldest first) and the hooks of tools kept, by
// their time; of one time, those of hub.db first.
func (h *Hub) withToolHooks(kept []any) []any {
	all := append(slices.Clip(kept), h.toolHooks...)
	slices.SortStableFunc(all, func(a, b any) int {
		x, _ := finite(get(a, "at"))
		y, _ := finite(get(b, "at"))
		return cmp.Compare(x, y)
	})
	return all[max(0, len(all)-recentEvents):]
}

func (h *Hub) onDaemonClose(c *conn) error {
	if !h.daemonConns[c] {
		return nil
	}
	delete(h.daemonConns, c)
	id := c.machine
	if id == "" || h.daemons[id] != c {
		return nil
	}
	delete(h.daemons, id)
	h.forgetScreenMachine(id)
	if m := h.machines[id]; m != nil {
		m["connected"] = false
		m["lastSeen"] = now()
		// Not kept in the database: kept while offline, it would be shown or not as the Gasho server restarted since.
		delete(m, "pluginApi")
		delete(m, "wasmApi")
		// Nor is there a load to watch until it connects again and says so.
		delete(m, "canMonitor")
		h.saveMachine(m)
		h.broadcastMachine(id)
	}
	h.forgetMemory(id)
	h.monitorEnded(c)
	// A read under way will not be answered; what was read stays, shown as of its time.
	for k := range h.usageReads {
		if k.machine == id {
			known := map[string]any{}
			if u, ok := h.usage[k].(map[string]any); ok {
				known = clone(u)
			}
			h.setUsage(k, known)
		}
	}
	const gone = "working server との接続が切れました。"
	h.failPending(func(r *pendingRequest) bool { return jsEq(r.machine, id) }, gone)
	h.failCommands(func(c *pendingCommand) bool { return jsEq(c.machine, id) }, gone)
	h.failMedia(id, gone)
	h.onTerminalDaemonClose(id, gone)
	h.onBrowserDaemonClose(id, browserGone)
	h.onHTMLDaemonClose(id, browserGone)
	h.onHubDaemonClose(c)
	return h.onPluginDaemonClose(id)
}
