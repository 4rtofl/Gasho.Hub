// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/headings"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/machinepath"
	"github.com/4rtofl/Gasho.Hub/go/internal/sidebaritems"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

// ---- browsers ----

func (h *Hub) onClientConnect(c *conn) error {
	h.kept("devices", store.TouchDevice(h.ctx, c.device, now()))
	notifications, err := store.RecentNotifications(h.ctx, 100)
	if err != nil {
		return err
	}
	kept, err := store.RecentEvents(h.ctx, recentEvents)
	if err != nil {
		return err
	}
	var operations []any
	var sentAt any = undefined
	if c.latestOperations {
		if operations, err = store.LatestOperations(h.ctx); err != nil {
			return err
		}
		if sentAt, err = store.SentTimes(h.ctx, now()); err != nil {
			return err
		}
	} else if operations, err = store.RecentOperations(h.ctx, now()); err != nil {
		return err
	}
	plugins, err := h.pluginInfos()
	if err != nil {
		return err
	}
	server, err := h.serverInfo()
	if err != nil {
		return err
	}
	push, err := h.pushInfo(c.device)
	if err != nil {
		return err
	}
	h.send(c, obj(
		"type", "snapshot",
		"machines", h.machineList(),
		"notifications", notifications,
		"events", h.withToolHooks(kept),
		"operations", operations,
		"sentAt", sentAt,
		"plugins", plugins,
		"pluginEvents", h.pluginEvents(),
		"catalog", h.catalog(),
		"latest", h.latest(),
		"server", server,
		"push", push,
		"heartbeat", true,
		"memory", h.memory,
		"usage", h.defaultUsage(),
		"beta", betaInfo,
		"senju", h.senjuSnapshot(),
	))
	h.clients = append(h.clients, c)
	return nil
}

// waitingCount is how many sessions (of those Gasho shows) wait for a confirmation: the app icon's badge.
func (h *Hub) waitingCount() int {
	n := 0
	for _, id := range h.order {
		m := h.machines[id]
		if !isTrue(m["connected"]) {
			continue
		}
		list, _ := array(m["sessions"])
		for _, s := range list {
			if truthy(get(s, "managed")) && strOr(get(s, "status")) == "waiting" {
				n++
			}
		}
	}
	return n
}

// onScreen is whether a page of this browser is on screen now: it is sent no Web Push meanwhile.
func (h *Hub) onScreen(device string) bool {
	t := now()
	for c, p := range h.presence {
		if p.visible && t-p.at < presenceTTL && c.device == device && h.isClient(c) {
			return true
		}
	}
	return false
}

func (h *Hub) serverInfo() (map[string]any, error) {
	info := h.serverSource()
	agent, _, err := store.GetMeta(h.ctx, defaultAgentKey)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(agentKinds, agent) {
		agent = "claude"
	}
	info["defaultAgent"] = agent
	effort, err := h.defaultEffort()
	if err != nil {
		return nil, err
	}
	if effort != "" {
		info["defaultEffort"] = effort
	}
	model, err := h.defaultModel()
	if err != nil {
		return nil, err
	}
	if model != "" {
		info["defaultModel"] = model
	}
	if info["homeNotificationKinds"], err = h.homeKinds(); err != nil {
		return nil, err
	}
	if info["headings"], err = headings.List(h.ctx); err != nil {
		return nil, err
	}
	// Absent while nobody has changed the sidebar's items: the screens show their default order.
	if items, changed, err := sidebaritems.Get(h.ctx); err != nil {
		return nil, err
	} else if changed {
		info["sidebarItems"] = map[string]any{"order": items.Order, "hidden": items.Hidden}
	}
	// Always there, so that a screen can tell a Gasho server that keeps them.
	agentDefaults, err := h.agentDefaults()
	if err != nil {
		return nil, err
	}
	info["agentDefaults"] = agentDefaults
	// Always there too, {} while no one has changed anything.
	if info["orchestration"], err = h.orchestrationSettings(); err != nil {
		return nil, err
	}
	if failed := h.writes.info(); failed != nil {
		info["dbWriteFailed"] = failed
	}
	return info, nil
}

// agentDefaults is what a new session of each agent that lists its models starts with (AgentDefaults); an agent with
// none is left out.
func (h *Hub) agentDefaults() (map[string]any, error) {
	all := map[string]any{}
	for agent, keys := range agentDefaultKeys {
		d := map[string]any{}
		for field, key := range keys {
			v, _, err := store.GetMeta(h.ctx, key)
			if err != nil {
				return nil, err
			}
			if v != "" && validAgentDefault(field, v) {
				d[field] = v
			}
		}
		if len(d) > 0 {
			all[agent] = d
		}
	}
	return all, nil
}

func validAgentDefault(field string, v any) bool {
	if field == "effort" {
		return isAgentEffort(v)
	}
	return isAgentModel(v)
}

func (h *Hub) sendAgentDefaults() error {
	defaults, err := h.agentDefaults()
	if err != nil {
		return err
	}
	msg := map[string]any{"type": "agent.defaults", "defaults": defaults}
	for _, d := range h.daemonList() {
		h.send(d, msg)
	}
	return nil
}

// defaultModel is the model every launch of Claude Code starts with; "" for Claude Code's own ("default" is not kept).
func (h *Hub) defaultModel() (string, error) {
	m, _, err := store.GetMeta(h.ctx, defaultModelKey)
	if err != nil || m == "default" || !isModelValue(m) {
		return "", err
	}
	return m, nil
}

// catalogFor is the list of models a launch on a working server chooses among: the account's, when the launch names
// one that has a list, and the working server's (its default account's) otherwise; undefined when it told none.
func (h *Hub) catalogFor(machine, account string) any {
	if account != "" {
		if c := get(h.account(machine, "claude", account), "modelCatalog"); defined(c) {
			return c
		}
	}
	return get(h.machines[machine], "modelCatalog")
}

// launchModelFor is the model a working server is to launch with by default: an alias, or a model of Claude Code's
// list that the list the launch chooses among has (4rtofl/Gasho.Epic#1159); "" otherwise, as an older gasho-daemon does
// not take one, and an account without it could not run it.
func (h *Hub) launchModelFor(machine, account, model string) string {
	if model == "" || isAlias(model) || catalogHas(h.catalogFor(machine, account), model) {
		return model
	}
	return ""
}

// sendLaunchDefaultsOnceListed tells a gasho-daemon the defaults again once it said its capabilities, when the default
// model is a model of Claude Code's list (one it was not told as it connected).
func (h *Hub) sendLaunchDefaultsOnceListed(c *conn) error {
	model, err := h.defaultModel()
	if err != nil || isAlias(model) || model == "" {
		return err
	}
	effort, err := h.defaultEffort()
	if err != nil {
		return err
	}
	h.send(c, launchDefaults(effort, h.launchModelFor(c.machine, "", model)))
	return nil
}

// knowsCatalog is whether a working server's gasho-daemon takes a model of Claude Code's list: it tells such a list,
// its own or an account's, or says it knows the Beta feature model-catalog.
func (h *Hub) knowsCatalog(machine string) bool {
	m := h.machines[machine]
	if defined(get(m, "modelCatalog")) {
		return true
	}
	list, _ := array(get(get(get(m, "accounts"), "claude"), "accounts"))
	for _, a := range list {
		if defined(get(a, "modelCatalog")) {
			return true
		}
	}
	d := h.daemons[machine]
	return d != nil && slices.Contains(d.betaFeatures, "model-catalog")
}

// homeKinds is the kinds of notification the screens show on their home: all until they are changed. Every kind is
// still made and kept; this decides only what the home lists and counts.
func (h *Hub) homeKinds() ([]string, error) {
	kept, ok, err := store.GetMeta(h.ctx, homeKindsKey)
	if err != nil {
		return nil, err
	}
	var list []any
	if !ok || json.Unmarshal([]byte(kept), &list) != nil {
		return slices.Clone(notifyKinds), nil
	}
	kinds, _ := checkKinds(list)
	return kinds, nil
}

// checkKinds is the kinds of notification of a list, in notifyKinds' order, each once; ok is false when the list holds
// anything else.
func checkKinds(list []any) (kinds []string, ok bool) {
	kinds = []string{}
	for _, k := range notifyKinds {
		if slices.Contains(list, any(k)) {
			kinds = append(kinds, k)
		}
	}
	return kinds, !slices.ContainsFunc(list, func(x any) bool { return !oneOf(x, notifyKinds) })
}

// defaultEffort is the effort level every launch of Claude Code starts with; "" for none.
func (h *Hub) defaultEffort() (string, error) {
	e, _, err := store.GetMeta(h.ctx, defaultEffortKey)
	if err != nil || !isEffort(e) {
		return "", err
	}
	return e, nil
}

func launchDefaults(effort, model string) map[string]any {
	m := map[string]any{"type": "launch.defaults"}
	if effort != "" {
		m["effort"] = effort
	}
	if model != "" {
		m["model"] = model
	}
	return m
}

func (h *Hub) sendLaunchDefaults() error {
	effort, err := h.defaultEffort()
	if err != nil {
		return err
	}
	model, err := h.defaultModel()
	if err != nil {
		return err
	}
	for _, d := range h.daemonList() {
		h.send(d, launchDefaults(effort, h.launchModelFor(d.machine, "", model)))
	}
	return nil
}

func (h *Hub) broadcastServer() error {
	info, err := h.serverInfo()
	if err != nil {
		return err
	}
	h.broadcast(map[string]any{"type": "server", "server": info})
	return nil
}

func (h *Hub) serverResult(c *conn, requestID any, result any) {
	h.send(c, map[string]any{"type": "server.result", "requestId": requestID, "result": result})
}

func failed(e string) map[string]any { return map[string]any{"ok": false, "error": e} }

func succeeded() map[string]any { return map[string]any{"ok": true} }

// commandTypes are the commands relayed to working servers.
var commandTypes = []string{
	"session.launch", "session.input", "session.cancelInput", "session.interrupt", "session.stopTask", "session.rename", "session.pin",
	"session.switchAccount", "session.handoff", "session.trustFolder",
	"schedule.create", "schedule.edit", "schedule.cancel",
	"session.fork", "session.remove", "session.history", "session.skills", "session.resume", "session.wake", "session.end",
	"permission.answer", "folder.create", "repo.clone", "repo.register", "repo.unregister", "repo.cloneable", "github.refs", "github.refs.resolve", "file.write",
	"worktree.remove", "worktree.check", "daemon.update", "account.login.start", "account.login.code", "account.login.cancel",
	"account.logout", "account.default.set", "account.api.add", "account.cvp.set", "automation.set", "automation.runs", "automation.create",
	"automation.edit", "automation.remove", "automation.run", "automation.chat",
	"screen.grant", "screen.revoke",
	"setup.get", "setup.install", "setup.git", "setup.github.login", "setup.github.login.cancel",
}

func (h *Hub) onClientMessage(c *conn, msg map[string]any) error {
	if !h.isClient(c) {
		return nil
	}
	if p := h.presence[c]; p != nil {
		p.at = now()
	}
	t := strOr(msg["type"])
	requestID := func() (any, bool) {
		if r, ok := str(msg["requestId"]); ok && r != "" && jsLen(r) <= 100 {
			return r, true
		}
		return nil, false
	}
	switch t {
	case "ping":
		h.send(c, map[string]any{"type": "pong"})
	case "presence":
		h.presence[c] = &presence{visible: isTrue(msg["visible"]), at: now()}
	case "features":
		c.features = appFeaturesOf(get(msg, "features"))
		c.sessionDiffs = slices.Contains(c.features, "machine.sessions")
		h.appsChanged()
		h.betaSaid(c, msg)
	case "senju.policy.set":
		if rid, ok := requestID(); ok {
			return h.senjuSetPolicy(c, rid, msg)
		}
	case "senju.update":
		if rid, ok := requestID(); ok {
			h.senjuUpdate(c, rid, msg)
		}
	case "machine.get":
		if m := h.machines[strOr(get(msg, "machine"))]; m != nil {
			h.send(c, map[string]any{"type": "machine", "machine": m})
		}
	case "push.subscribe", "push.unsubscribe":
		var err error
		if t == "push.subscribe" && h.src.PushSubscribe != nil {
			err = h.src.PushSubscribe(h.ctx, c.device, orNull(get(msg, "subscription")), orNull(get(msg, "kinds")))
		} else if t == "push.unsubscribe" && h.src.PushUnsubscribe != nil {
			err = h.src.PushUnsubscribe(h.ctx, c.device, orNull(get(msg, "endpoint")))
		}
		if err != nil {
			return err
		}
		// Every page of this browser shows its subscriptions; an invalid one is answered too, unchanged.
		push, err := h.pushInfo(c.device)
		if err != nil {
			return err
		}
		out := encode(map[string]any{"type": "push", "push": push})
		for _, x := range h.clients {
			if x.device == c.device {
				h.sendBytes(x, out)
			}
		}
	case "transcript.watch":
		h.transcriptWatch(c, msg)
	case "monitor.watch":
		h.monitorWatch(c, msg)
	case "transcript.get":
		h.transcriptGet(c, msg)
	case "git.graph.get":
		h.gitGraphGet(c, msg)
	case "dir.get", "file.get":
		h.fileGet(c, t, msg)
	case "notification.read":
		list, ok := array(get(msg, "ids"))
		if !ok {
			return nil
		}
		ids := make([]string, 0, len(list))
		for _, id := range list {
			s, ok := str(id)
			if !ok {
				return nil
			}
			ids = append(ids, s)
		}
		// Marking what was not kept changes nothing, and works on a full disk: only a failure tells how writes go.
		if err := store.MarkRead(h.ctx, ids); err != nil {
			h.kept("notifications", err)
		}
		h.broadcast(map[string]any{"type": "notification.read", "ids": ids})
	case "latest.check":
		if h.src.LatestCheck != nil {
			hublog.Go(h.src.LatestCheck)
		}
	case "usage.get":
		machine, ok1 := str(get(msg, "machine"))
		maxAge, ok2 := number(get(msg, "maxAgeMs"))
		k, ok3 := usageKeyOf(machine, get(msg, "agent"), get(msg, "account"))
		if ok1 && ok2 && ok3 {
			if !k.isDefault() {
				c.accountUsage = true
			}
			h.readUsage(c, k, maxAge)
		}
	case "token.days.get":
		days, err := store.TokenDays(h.ctx, now())
		if err != nil {
			return err
		}
		reported := len(h.tellTokenDays) > 0 || len(days) > 0
		h.send(c, map[string]any{"type": "token.days", "days": days, "reported": reported})
	case "hub.update":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		to := strOr(get(msg, "version"))
		result := h.update(to)
		if isTrue(result["ok"]) {
			// The operations log: which version the Gasho server went to, and who asked.
			event := map[string]any{
				"machine": "", "sessionId": "", "event": "Gasho:hub.update", "at": now(),
				"summary": fmt.Sprintf("Gasho サーバー %s → %s (by %s)", version.Version, to, c.device),
			}
			h.kept("events", store.AddEvent(h.ctx, event))
			h.broadcast(map[string]any{"type": "event", "event": event})
		}
		h.serverResult(c, rid, result)
	case "defaultAgent.set":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		agent, isString := str(get(msg, "agent"))
		if !isString || !slices.Contains(agentKinds, agent) {
			h.serverResult(c, rid, failed("エージェントの指定が正しくありません。"))
			return nil
		}
		if err := store.SetMeta(h.ctx, defaultAgentKey, agent); err != nil {
			h.serverResult(c, rid, notSaved("既定のエージェント", err))
			return err
		}
		if err := h.broadcastServer(); err != nil {
			return err
		}
		h.serverResult(c, rid, succeeded())
	case "homeNotificationKinds.set":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		list, isArray := array(get(msg, "kinds"))
		kinds, known := checkKinds(list)
		if !isArray || !known {
			h.serverResult(c, rid, failed("通知の種類の指定が正しくありません。"))
			return nil
		}
		kept, err := json.Marshal(kinds)
		if err != nil {
			return err
		}
		if err := store.SetMeta(h.ctx, homeKindsKey, string(kept)); err != nil {
			h.serverResult(c, rid, notSaved("ホームの通知の種類", err))
			return err
		}
		if err := h.broadcastServer(); err != nil {
			return err
		}
		h.serverResult(c, rid, succeeded())
	case "defaultEffort.set":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		effort := get(msg, "effort")
		if defined(effort) && !isEffort(effort) {
			h.serverResult(c, rid, failed("Effort の指定が正しくありません。"))
			return nil
		}
		if err := store.SetMeta(h.ctx, defaultEffortKey, strOr(effort)); err != nil {
			h.serverResult(c, rid, notSaved("既定の Effort", err))
			return err
		}
		if err := h.broadcastServer(); err != nil {
			return err
		}
		if err := h.sendLaunchDefaults(); err != nil {
			return err
		}
		h.serverResult(c, rid, succeeded())
	case "defaultModel.set":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		model := get(msg, "model")
		if defined(model) && !isModel(model) {
			h.serverResult(c, rid, failed("モデルの指定が正しくありません。"))
			return nil
		}
		kept := strOr(model)
		if kept == "default" {
			kept = ""
		}
		if err := store.SetMeta(h.ctx, defaultModelKey, kept); err != nil {
			h.serverResult(c, rid, notSaved("既定のモデル", err))
			return err
		}
		if err := h.broadcastServer(); err != nil {
			return err
		}
		if err := h.sendLaunchDefaults(); err != nil {
			return err
		}
		h.serverResult(c, rid, succeeded())
	case "agentDefault.set":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		agent, _ := str(get(msg, "agent"))
		keys, known := agentDefaultKeys[agent]
		if !known {
			h.serverResult(c, rid, failed("エージェントの指定が正しくありません。"))
			return nil
		}
		field, _ := str(get(msg, "field"))
		key, known := keys[field]
		if !known {
			h.serverResult(c, rid, failed("既定の項目の指定が正しくありません。"))
			return nil
		}
		// Any model or effort level the agent may name: which ones an agent offers differs between working servers.
		value := get(msg, "value")
		if defined(value) && !validAgentDefault(field, value) {
			wrong := "モデルの指定が正しくありません。"
			if field == "effort" {
				wrong = "Effort の指定が正しくありません。"
			}
			h.serverResult(c, rid, failed(wrong))
			return nil
		}
		if err := store.SetMeta(h.ctx, key, strOr(value)); err != nil {
			h.serverResult(c, rid, notSaved("エージェントの既定", err))
			return err
		}
		if err := h.broadcastServer(); err != nil {
			return err
		}
		if err := h.sendAgentDefaults(); err != nil {
			return err
		}
		h.serverResult(c, rid, succeeded())
	case "worktree.name":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		machine, isString := str(get(msg, "machine"))
		if _, known := h.machines[machine]; !isString || !known {
			h.serverResult(c, rid, failed("working server が見つかりません。"))
			return nil
		}
		result, err := h.nameWorktree(machine, get(msg, "path"), get(msg, "name"))
		if err != nil {
			return err
		}
		h.serverResult(c, rid, result)
	case "heading.add", "heading.rename", "heading.move", "heading.remove", "worktree.place":
		return h.onHeadingMessage(c, t, msg)
	case "sidebarItems.set":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		return h.sidebarItemsSet(c, rid, msg)
	case "orchestration.set":
		rid, ok := requestID()
		if !ok {
			return nil
		}
		return h.orchestrationSet(c, rid, msg)
	case "plugin.catalog.get":
		// Every browser hears of the catalog read again (plugin.catalog).
		if h.src.CatalogRead != nil {
			refresh := isTrue(get(msg, "refresh"))
			hublog.Go(func() { h.src.CatalogRead(refresh) })
		}
	case "terminal.open", "terminal.input", "terminal.resize", "terminal.close", "terminal.end":
		return h.onTerminalClientMessage(c, t, msg)
	case "browser.open", "browser.close", "browser.show", "browser.resize", "browser.tab.add", "browser.tab.close",
		"browser.tab.select", "browser.navigate", "browser.history", "browser.input", "browser.frame.ack",
		"browser.element.get", "browser.element.reveal", "browser.marks.set", "browser.console.get",
		"browser.selection.get", "browser.select.choose", "browser.ports.get", "browser.data.clear", "browser.control", "browser.install":
		return h.onBrowserClientMessage(c, t, msg)
	case "html.open", "html.close", "html.show", "html.layout", "html.page.select", "html.reload", "html.theme", "html.input",
		"html.frame.ack", "html.selection.get", "html.select.choose", "html.source.get":
		h.onHTMLClientMessage(c, t, msg)
	case "plugin.request", "plugin.enable", "plugin.setting", "plugin.shared", "plugin.install", "plugin.update", "plugin.remove":
		return h.onPluginClientMessage(c, msg)
	case "plugin.view.render", "plugin.view.contributions", "plugin.view.event", "plugin.view.close":
		return h.onViewClientMessage(c, t, msg)
	default:
		if !slices.Contains(commandTypes, t) {
			return nil
		}
		cmd := clone(msg)
		clientRequestID, machine := orNull(get(cmd, "requestId")), orNull(get(cmd, "machine"))
		delete(cmd, "requestId")
		delete(cmd, "machine")
		return h.relayCommand(c, clientRequestID, machine, cmd)
	}
	return nil
}

func (h *Hub) transcriptGet(c *conn, msg map[string]any) {
	machine, sessionID := get(msg, "machine"), get(msg, "sessionId")
	reply := func(e string) {
		h.send(c, obj("type", "transcript.page", "machine", machine, "sessionId", sessionID,
			"entries", []any{}, "start", 0, "total", 0, "error", e))
	}
	before := get(msg, "before")
	beforeOK := true
	if defined(before) {
		b, ok := safeInteger(before)
		beforeOK = ok && b >= 0
	}
	limit, ok := safeInteger(get(msg, "limit"))
	if !ok || !beforeOK {
		reply("読む範囲の指定が正しくありません。")
		return
	}
	daemon := h.daemons[strOr(machine)]
	if _, isString := str(machine); !isString || daemon == nil {
		reply("working server がオフラインです。")
		return
	}
	rid := h.request(&pendingRequest{kind: transcriptRequest, client: c, machine: orNull(machine), sessionID: orNull(sessionID), repo: undefined, path: undefined})
	// turns: the page carries the list of the conversation's turns (the paged session screen, docs/session-paging.md).
	turns := undefined
	if isTrue(get(msg, "turns")) {
		turns = true
	}
	h.send(daemon, obj("type", "transcript.get", "requestId", rid, "sessionId", sessionID, "before", before,
		"limit", min(max(limit, 1), 500), "turns", turns))
}

func (h *Hub) gitGraphGet(c *conn, msg map[string]any) {
	machine, sessionID, repo := get(msg, "machine"), get(msg, "sessionId"), get(msg, "repo")
	reply := func(e string) {
		h.send(c, obj("type", "git.graph", "machine", machine, "sessionId", sessionID, "repo", repo, "error", e))
	}
	if defined(repo) {
		if r, ok := str(repo); !ok || r == "" || jsLen(r) > 500 {
			reply("リポジトリの指定が正しくありません。")
			return
		}
	}
	daemon := h.daemons[strOr(machine)]
	if _, isString := str(machine); !isString || daemon == nil {
		reply("この working server はオフラインです。")
		return
	}
	rid := h.request(&pendingRequest{kind: graphRequest, client: c, machine: orNull(machine), sessionID: orNull(sessionID), repo: repo, path: undefined})
	h.send(daemon, obj("type", "git.graph.get", "requestId", rid, "sessionId", sessionID, "repo", repo))
}

func (h *Hub) fileGet(c *conn, t string, msg map[string]any) {
	kind := strings.TrimSuffix(t, ".get")
	// Not answered at all when the path is not a string: there is nothing to answer for.
	path := get(msg, "path")
	if _, ok := str(path); !ok {
		return
	}
	machine, sessionID := get(msg, "machine"), get(msg, "sessionId")
	fail := func(e string) {
		h.send(c, obj("type", kind, "machine", machine, "sessionId", sessionID, "path", path, "error", e))
	}
	if wrong := filePathError(path, kind == "file"); wrong != "" {
		fail(wrong)
		return
	}
	// The encoding to read a file's text in, which gasho-daemon knows the names of (4rtofl/Gasho.Epic#1273).
	encoding := undefined
	if kind == "file" {
		encoding = get(msg, "encoding")
	}
	if defined(encoding) {
		if e, ok := str(encoding); !ok || e == "" || jsLen(e) > 40 {
			fail("文字コードの指定が正しくありません。")
			return
		}
	}
	daemon := h.daemons[strOr(machine)]
	if _, isString := str(machine); !isString || daemon == nil {
		fail("この working server はオフラインです。")
		return
	}
	if !versionAtLeast(strOr(get(h.machines[strOr(machine)], "daemonVersion")), filesSince[0], filesSince[1]) {
		fail(filesTooOld)
		return
	}
	if defined(encoding) && !isTrue(get(h.machines[strOr(machine)], "canReadFileEncodings")) {
		fail(encodingTooOld)
		return
	}
	k := dirRequest
	if kind == "file" {
		k = fileRequest
	}
	rid := h.request(&pendingRequest{kind: k, client: c, machine: orNull(machine), sessionID: orNull(sessionID), repo: undefined, path: path})
	h.send(daemon, obj("type", t, "requestId", rid, "sessionId", sessionID, "path", path, "encoding", encoding))
}

// request keeps a request to a working server until it is answered, or for requestTimeout: its id.
func (h *Hub) request(r *pendingRequest) string {
	rid := newID()
	r.seq = h.nextSeq()
	h.pending[rid] = r
	h.after(requestTimeout, func() {
		if h.pending[rid] == r {
			delete(h.pending, rid)
			h.failRequest(r, noAnswer)
		}
	})
	return rid
}

const noAnswer = "working server から応答がありません。"

// commandTimeout is how long a command waits for its working server's result.
func commandTimeout(t string) time.Duration {
	switch t {
	case "session.launch", "session.resume":
		return launchTimeout
	// A Reaction is made, run or has its conversation started again with a session gasho-daemon launches; removing
	// one ends its conversation's session.
	case "automation.create", "automation.run", "automation.chat":
		return launchTimeout
	case "automation.remove":
		return removeTimeout
	case "session.input":
		return inputTimeout
	case "session.interrupt", "session.stopTask":
		return stopTimeout
	case "session.rename":
		return renameTimeout
	// A handoff starts a session too, once gasho-daemon has put together what it goes on with.
	case "session.fork", "session.handoff":
		return forkTimeout
	case "session.trustFolder":
		return trustTimeout
	case "session.remove", "session.end":
		return removeTimeout
	case "repo.clone":
		return cloneTimeout
	case "repo.cloneable":
		return cloneableTimeout
	case "github.refs.resolve":
		return resolveGitHubRefsTimeout
	case "worktree.remove":
		return worktreeRemoveTimeout
	case "account.login.start", "account.login.cancel", "account.logout", "account.api.add", "account.cvp.set":
		return accountTimeout
	case "account.login.code":
		return loginCodeTimeout
	case "account.default.set":
		return defaultAccountTimeout
	case "setup.get", "setup.install", "setup.git", "setup.github.login":
		return setupTimeout
	}
	return requestTimeout
}

// cannotTakeModel is the error for a session asked to launch with, or switch to, a model of Claude Code's list (not an
// alias, 4rtofl/Gasho.Epic#1159) where it cannot be: on a gasho-daemon that does not take one, or in a session of another
// agent; "" otherwise.
func (h *Hub) cannotTakeModel(machine string, cmd map[string]any) string {
	t := strOr(cmd["type"])
	model := get(cmd, "model")
	if t != "session.launch" && t != "session.input" || !defined(model) || isAlias(model) {
		return ""
	}
	if t == "session.launch" && isOtherAgent(cmd["agent"]) {
		return "" // A model of that agent's own list (unsupported).
	}
	if t == "session.input" && isOtherAgent(get(h.session(machine, cmd["sessionId"]), "agent")) {
		return "モデルの指定が正しくありません。"
	}
	if !h.knowsCatalog(machine) {
		return "この working server の gasho-daemon は古いため、Claude Code の一覧のモデルを扱えません。gasho-daemon を更新してください。"
	}
	return ""
}

// relayCommand checks a browser's command and relays it to its working server, which answers with command.result.
func (h *Hub) relayCommand(c *conn, clientRequestID, machine any, cmd map[string]any) error {
	reply := func(result any) {
		h.send(c, obj("type", "command.result", "requestId", nullUndefined(clientRequestID), "machine", nullUndefined(machine), "result", result))
	}
	t := strOr(cmd["type"])
	// A listing changes nothing: it goes on while an update waits.
	listing := t == "session.history" || t == "session.skills" || t == "automation.runs" || t == "repo.cloneable" ||
		t == "github.refs" || t == "github.refs.resolve" || t == "worktree.check" || t == "setup.get"
	if h.holding != "" && !listing {
		reply(failed(h.holding))
		return nil
	}
	machineID, hasMachine := str(machine)
	invalid := validateCommand(cmd)
	if invalid == "" {
		invalid = h.unsupported(machineID, hasMachine, cmd)
	}
	if invalid != "" {
		reply(failed(invalid))
		return nil
	}
	// Every launch of Claude Code from Gasho starts with the default effort level and model. The other agents start with
	// their own defaults (agent.defaults), which gasho-daemon applies.
	if agent := strOr(cmd["agent"]); t == "session.launch" && (agent == "" || agent == "claude") {
		effort, err := h.defaultEffort()
		if err != nil {
			return err
		}
		model, err := h.defaultModel()
		if err != nil {
			return err
		}
		if _, has := cmd["effort"]; !has && effort != "" {
			cmd["effort"] = effort
		}
		pro := hasMachine && strOr(get(h.machines[machineID], "claudeSubscriptionType")) == "pro"
		model = h.launchModelFor(machineID, strOr(cmd["account"]), model)
		if _, has := cmd["model"]; !has && model != "" && (model != "fable" || !pro) {
			cmd["model"] = model
		}
	}
	daemon := h.daemons[machineID]
	if !hasMachine || daemon == nil {
		reply(failed("この working server はオフラインです。"))
		return nil
	}
	// Audit trail of what browsers asked working servers to do (a listing changes nothing).
	if !listing {
		sessionID := get(cmd, "sessionId")
		if !defined(sessionID) {
			sessionID = ""
		}
		event := map[string]any{
			"machine": machineID, "sessionId": sessionID, "event": "Gasho:" + t, "at": now(),
			"summary": h.summaryOf(machineID, cmd) + " (by " + c.device + ")",
		}
		h.kept("events", store.AddEvent(h.ctx, event))
		h.broadcast(map[string]any{"type": "event", "event": event})
	}
	h.recordScreenOperation(daemon, machineID, cmd)
	rid := newID()
	pc := &pendingCommand{seq: h.nextSeq(), client: c, clientRequestID: clientRequestID, machine: machine, kind: t, late: noAnswer}
	if t == "session.handoff" && defined(get(cmd, "to")) {
		pc.late = handoffLate(strOr(get(h.machines[machineID], "name")))
	}
	if t == "session.trustFolder" && isTrue(get(cmd, "trust")) {
		pc.late = trustLate(strOr(get(h.machines[machineID], "name")))
	}
	out := clone(cmd)
	if t == "account.api.add" {
		// The key goes to gasho-daemon and nowhere else: it is kept only while the answer is awaited, to take it out of
		// the answer should gasho-daemon tell it back (4rtofl/Gasho.Epic#777).
		out = apiAddCommand(cmd)
		pc.secret = strOr(cmd["key"])
	}
	h.commands[rid] = pc
	h.after(commandTimeout(t), func() { h.commandTimeUp(rid) })
	out["requestId"] = rid
	h.send(daemon, out)
	return nil
}

// commandTimeUp answers a command still not answered by its working server, whose own answer is passed by from then on.
func (h *Hub) commandTimeUp(rid string) {
	pc := h.commands[rid]
	if pc == nil {
		return
	}
	delete(h.commands, rid)
	h.send(pc.client, obj("type", "command.result", "requestId", nullUndefined(pc.clientRequestID),
		"machine", nullUndefined(pc.machine), "result", failed(pc.late)))
}

// nullUndefined is undefined for null: what the browser did not send is left out of the answer.
func nullUndefined(v any) any {
	if v == nil {
		return undefined
	}
	return v
}

func (h *Hub) session(machine string, sessionID any) any {
	if !defined(sessionID) {
		return undefined
	}
	return sessionIn(h.sessions(machine), sessionID)
}

// sessionIn is a session of a list: undefined when it is not there.
func sessionIn(list []any, sessionID any) any {
	for _, s := range list {
		if jsEq(get(s, "sessionId"), sessionID) {
			return s
		}
	}
	return undefined
}

func (h *Hub) sessions(machine string) []any {
	list, _ := array(get(h.machines[machine], "sessions"))
	return list
}

// permissionRequest is one of a session's permission requests, as its working server last sent them.
func (h *Hub) permissionRequest(machine string, sessionID, id any) any {
	if !defined(id) {
		return undefined
	}
	list, _ := array(get(h.session(machine, sessionID), "permissionRequests"))
	for _, r := range list {
		if jsEq(get(r, "id"), id) {
			return r
		}
	}
	return undefined
}

// summaryOf is the audit log's words for a command.
func (h *Hub) summaryOf(machine string, cmd map[string]any) string {
	v := func(k string) any { return get(cmd, k) }
	s := func(k string) string { return strOr(v(k)) }
	join := func(parts ...string) string {
		kept := parts[:0]
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		return strings.Join(kept, " ")
	}
	tagged := func(k, format string) string {
		if x, ok := str(v(k)); ok && x != "" {
			return fmt.Sprintf(format, x)
		}
		return ""
	}
	pick := func(x any, k string) string {
		if y := get(x, k); truthy(y) {
			return jsString(y)
		}
		return ""
	}
	if isAccountCommand(s("type")) {
		return h.accountSummary(machine, cmd)
	}
	if isAutomationCommand(s("type")) {
		return h.automationSummary(machine, cmd)
	}
	if isSetupCommand(s("type")) {
		return setupSummary(cmd)
	}
	switch s("type") {
	case "file.write":
		kb := (len(s("content")) + 1023) / 1024
		created := ""
		if truthy(v("create")) {
			created = " [new]"
		}
		return fmt.Sprintf("%s%s [%dKB]", jsSlice(s("path"), 300), created, kb)
	case "session.input":
		parts := []string{
			jsSlice(s("text"), 300), tagged("model", "[model: %s]"), tagged("effort", "[effort: %s]"),
			tagged("agentModel", "[model: %s]"), tagged("agentEffort", "[effort: %s]"),
		}
		// Not gasshoMode: the app sends it with every message, as it does a launch's tables and g2rusl.
		for _, k := range []string{"ultracode", "fast", "simplify", "plan", "goal", "orchestration"} {
			if u := v(k); defined(u) {
				onOff := "off"
				if truthy(u) {
					onOff = "on"
				}
				parts = append(parts, "["+k+": "+onOff+"]")
			}
		}
		files, _ := array(v("files"))
		for _, f := range files {
			name := jsSlice(strOr(get(f, "name")), 100)
			kb := (base64Bytes(strOr(get(f, "data"))) + 1023) / 1024
			parts = append(parts, fmt.Sprintf("[file: %s, %dKB]", name, kb))
		}
		parts = append(parts, tagged("via", "[via: %s]"))
		return join(parts...)
	case "session.launch":
		trust, agent, model := "", "", ""
		if truthy(v("trust")) {
			trust = "[trust]"
		}
		if a := s("agent"); a != "" && a != "claude" {
			agent = "[" + a + "]"
		}
		if s("model") != "default" {
			model = tagged("model", "[model: %s]")
		}
		return join(s("cwd"), trust, agent, tagged("profile", "[profile: %s]"), model, tagged("effort", "[effort: %s]"),
			h.sessionAccountSummary(machine, s("agent"), cmd))
	case "folder.create":
		return joined(s("parent"), s("name"))
	case "repo.clone":
		to := s("parent")
		if truthy(v("name")) {
			to = joined(s("parent"), s("name"))
		}
		return s("repo") + " → " + to
	case "repo.register", "repo.unregister":
		return jsSlice(s("path"), 300)
	case "session.rename":
		return jsTrim(s("name"))
	case "session.pin":
		pin := "[unpin]"
		if isTrue(v("pinned")) {
			pin = "[pin]"
		}
		session := h.session(machine, v("sessionId"))
		name := pick(session, "name")
		if name == "" {
			name = pick(session, "title")
		}
		return join(name, pin)
	case "schedule.create":
		return join(jsSlice(s("text"), 300), sendAtTag(v("sendAt")))
	case "schedule.edit":
		return join(s("id"), sendAtTag(v("sendAt")))
	case "schedule.cancel":
		return s("id")
	case "session.fork":
		agent := strOr(get(h.session(machine, v("sessionId")), "agent"))
		return join(jsTrim(s("name")), h.sessionAccountSummary(machine, agent, cmd))
	case "session.switchAccount":
		session := h.session(machine, v("sessionId"))
		name := pick(session, "name")
		if name == "" {
			name = pick(session, "title")
		}
		return join(name, h.sessionAccountSummary(machine, "claude", cmd))
	case "session.handoff":
		session := h.session(machine, v("sessionId"))
		name := pick(session, "name")
		if name == "" {
			name = pick(session, "title")
		}
		to, ok := v("to").(map[string]any)
		if !ok {
			return join(name, "[stay]")
		}
		agent := strOr(to["agent"])
		return join(name, "→", agent, strOr(to["model"]), h.sessionAccountSummary(machine, agent, to))
	case "session.trustFolder":
		session := h.session(machine, v("sessionId"))
		name := pick(session, "name")
		if name == "" {
			name = pick(session, "title")
		}
		trust := "[not trusted]"
		if isTrue(v("trust")) {
			trust = "[trust]"
		}
		for _, r := range h.trustRequests(machine, v("sessionId")) {
			if jsEq(get(r, "id"), v("trustRequest")) {
				return join(name, "→", pick(r, "name"), jsSlice(pick(r, "folder"), 300), trust)
			}
		}
		return join(name, trust)
	case "session.remove":
		session := h.session(machine, v("sessionId"))
		name := ""
		if defined(session) {
			n := get(session, "name")
			if n == nil || !defined(n) {
				n = get(session, "title")
			}
			if defined(n) {
				name = jsString(n)
			}
		}
		return join(name, tagged("via", "[via: %s]"))
	case "permission.answer":
		// The leave for a screen the answer gives, as recordScreenOperation records it, is told as such.
		if d := h.daemons[machine]; d != nil {
			if ask, ok := h.screenLeave(d, machine, cmd); ok {
				return answerSummary(cmd, map[string]any{
					"toolName": screenLeaveTool, "summary": h.senjus[ask.device].name + "の画面を" + screenLevelWords[ask.level]})
			}
		}
		return answerSummary(cmd, h.permissionRequest(machine, v("sessionId"), v("permissionId")))
	case "screen.grant", "screen.revoke":
		device := s("device")
		if x := h.senjus[device]; x != nil {
			device = x.name
		}
		return join(s("sessionId"), device, s("level"))
	case "session.resume":
		return join(s("sessionId"), h.sessionAccountSummary(machine, "", cmd))
	case "session.wake":
		return s("sessionId")
	case "session.end":
		sessions := h.sessions(machine)
		ids, _ := array(v("sessionIds"))
		names := make([]string, 0, len(ids))
		for _, id := range ids {
			var found any = undefined
			for _, x := range sessions {
				if jsEq(get(x, "sessionId"), id) {
					found = x
					break
				}
			}
			name := pick(found, "title")
			if name == "" {
				name = pick(found, "name")
			}
			if name == "" {
				name = jsString(id)
			}
			names = append(names, name)
		}
		return jsSlice(strings.Join(names, ", "), 300)
	case "session.stopTask":
		taskID := v("taskId")
		if !defined(taskID) {
			return "[all]"
		}
		background, _ := array(get(h.session(machine, v("sessionId")), "background"))
		for _, task := range background {
			if jsEq(get(task, "id"), taskID) {
				kind := ""
				if k := get(task, "kind"); defined(k) {
					kind = jsString(k)
				}
				return fmt.Sprintf("%s [%s]", jsSlice(strOr(get(task, "title")), 300), kind)
			}
		}
		return jsString(taskID)
	case "worktree.remove":
		path := s("path")
		var inside []string
		for _, x := range h.sessions(machine) {
			cwd, ok := str(get(x, "cwd"))
			if !ok || !machinepath.Inside(path, cwd) {
				continue
			}
			name := pick(x, "name")
			if name == "" {
				name = pick(x, "title")
			}
			if name == "" {
				name = jsSlice(strOr(get(x, "sessionId")), 8)
			}
			inside = append(inside, name)
		}
		branch, force, sessions := "", "", ""
		if b, ok := str(v("branch")); ok && b != "" {
			branch = "[branch: " + jsSlice(b, 100) + "]"
		}
		if truthy(v("force")) {
			force = "[force]"
		}
		if len(inside) > 0 {
			sessions = "[sessions: " + jsSlice(strings.Join(inside, ", "), 300) + "]"
		}
		return join(jsSlice(path, 300), branch, force, sessions, tagged("via", "[via: %s]"))
	case "session.cancelInput":
		// What was taken back, as the session listed it waiting.
		for _, x := range h.sessions(machine) {
			if !jsEq(get(x, "sessionId"), v("sessionId")) {
				continue
			}
			inputs, _ := array(get(x, "queuedInputs"))
			for _, q := range inputs {
				if jsEq(get(q, "id"), v("inputId")) {
					return jsSlice(pick(q, "text"), 300)
				}
			}
		}
		return ""
	case "daemon.update":
		from := "?"
		if d, ok := str(get(h.machines[machine], "daemonVersion")); ok {
			from = d
		}
		return from + " → " + s("version")
	}
	return ""
}

// unsupported is the error to show for a command that asks for more than the working server's gasho-daemon can do,
// or "".
func (h *Hub) unsupported(machine string, hasMachine bool, cmd map[string]any) string {
	m, known := h.machines[machine]
	known = known && hasMachine
	mf := func(k string) any {
		if !known {
			return undefined
		}
		return get(m, k)
	}
	daemonVersion := strOr(mf("daemonVersion"))
	t := strOr(cmd["type"])
	old := func(what string) string { return "この working server の gasho-daemon は古いため、" + what }
	if known {
		if e := h.cannotPickAccount(machine, cmd); e != "" {
			return e
		}
		if e := h.cannotSetDefault(machine, cmd); e != "" {
			return e
		}
		if e := h.cannotTakeModel(machine, cmd); e != "" {
			return e
		}
		// An older one does not take a session.launch with it at all.
		if t == "session.launch" && defined(get(cmd, "browser")) && !truthy(mf("canLaunchBrowser")) {
			return old(browserToolsTooOld)
		}
		if t == "session.launch" && defined(get(cmd, "html")) && !truthy(mf("canLaunchHtml")) {
			return old(htmlToolsTooOld)
		}
	}
	switch t {
	case "screen.grant", "screen.revoke":
		if h.senjus[strOr(cmd["device"])] == nil {
			return "この Senju は登録されていません。"
		}
		if d := h.daemons[machine]; known && d != nil && !d.senjuTold {
			return "この working server の gasho-daemon は、Senju の画面の許可を扱えません。gasho-daemon を更新してください。"
		}
		return ""
	case "daemon.update":
		update := mf("update")
		if truthy(get(update, "canUpdate")) {
			return ""
		}
		if reason, ok := str(get(update, "reason")); ok {
			return reason
		}
		return updateTooOld
	case "session.launch":
		// A gasho-daemon that does not know a profile would start an ordinary session in its place.
		if profile, ok := str(cmd["profile"]); ok && known && !slices.Contains(stringsOf(mf("profiles")), profile) {
			if profile == "chat" {
				return old("チャットを起動できません。gasho-daemon を更新してください。")
			}
			return old("この設定でセッションを起動できません。gasho-daemon を更新してください。")
		}
		// A gasho-daemon that does not know the agent would start Claude Code in its place.
		if agent, name := strOr(cmd["agent"]), agentNames[strOr(cmd["agent"])]; name != "" && known {
			info := get(mf("agents"), agent)
			if !truthy(info) {
				info = undefined
			}
			if !truthy(get(info, "canLaunch")) {
				if defined(info) {
					return old(name + " のセッションを起動できません。gasho-daemon を更新してください。")
				}
				return "この working server では " + name + " を使えません。" + agentInstallHints[agent]
			}
			// An alias goes to any gasho-daemon, as before.
			if model := get(cmd, "model"); defined(model) && !isAlias(model) && !truthy(mf("canLaunchAgentModel")) {
				return old(name + " のモデルを指定してセッションを起動できません。gasho-daemon を更新してください。")
			}
		}
		// A gasho-daemon that does not know the field drops the whole launch, without an answer.
		if known && defined(get(cmd, "orchestration")) && !truthy(mf("canLaunchOrchestration")) {
			return old("オーケストレーションを指定してセッションを起動できません。gasho-daemon を更新してください。")
		}
		if known && defined(get(cmd, "gasshoMode")) {
			if !slices.Contains(stringsOf(mf("features")), "gasshoMode") {
				return old("合掌モードを指定してセッションを起動できません。gasho-daemon を更新してください。")
			}
			agent := strOr(cmd["agent"])
			if agent == "" {
				agent = "claude"
			}
			if ops, said := array(get(get(mf("agents"), agent), "operations")); said && !slices.Contains(ops, any("gasshoMode")) {
				return "このエージェントでは、合掌モードを使えません。"
			}
		}
	case "file.write":
		if !known || versionAtLeast(daemonVersion, filesSince[0], filesSince[1]) {
			return ""
		}
		return filesTooOld
	case "repo.register", "repo.unregister":
		if !truthy(mf("connected")) || truthy(mf("repos")) {
			return ""
		}
		return old("リポジトリを登録できません。gasho-daemon を更新してください。")
	case "worktree.remove":
		if !known || truthy(mf("canRemoveWorktree")) {
			return ""
		}
		return old("worktree を削除できません。gasho-daemon を更新してください。")
	case "worktree.check":
		if !known || truthy(mf("canCheckWorktrees")) {
			return ""
		}
		return old("worktree が残っているかを確かめられません。gasho-daemon を更新してください。")
	case "setup.get", "setup.install", "setup.git", "setup.github.login", "setup.github.login.cancel":
		if !known || truthy(mf("canSetUpTools")) {
			return ""
		}
		return old(setupTooOld)
	case "session.end":
		if !known || truthy(mf("canEnd")) {
			return ""
		}
		return old("Gasho の外で開いている会話を終了できません。gasho-daemon を更新してください。")
	case "session.pin":
		if !known || truthy(mf("canPinSessions")) {
			return ""
		}
		return old("タブを固定できません。gasho-daemon を更新してください。")
	case "session.switchAccount":
		if !known || truthy(mf("canSwitchAccount")) {
			return ""
		}
		return old("セッションのアカウントを切り替えられません。gasho-daemon を更新してください。")
	case "session.handoff":
		// One not as expected was left out of the session (handoffOf): it is on no screen.
		if known && !defined(get(h.session(machine, cmd["sessionId"]), "handoff")) {
			return "このセッションに、引き継ぎの確認はありません。"
		}
		return ""
	case "session.trustFolder":
		// A gasho-daemon that does not know it would not answer.
		if known && len(h.trustRequests(machine, cmd["sessionId"])) == 0 {
			return "このセッションに、フォルダーを信頼するかの確認はありません。"
		}
		return ""
	case "schedule.create", "schedule.edit", "schedule.cancel":
		if !known || truthy(mf("canScheduleMessages")) {
			return ""
		}
		return old("メッセージを予約できません。gasho-daemon を更新してください。")
	case "session.cancelInput":
		if !known || truthy(mf("canCancelInput")) {
			return ""
		}
		return old("送った指示を取り消せません。gasho-daemon を更新してください。")
	case "repo.cloneable":
		if !known || truthy(mf("canListCloneable")) {
			return ""
		}
		return old("GitHub のリポジトリの一覧を出せません。gasho-daemon を更新してください。")
	case "github.refs":
		// Said only while the Beta feature github-ref-cards is enabled for that gasho-daemon (4rtofl/Gasho.Epic#1156).
		if !known || truthy(mf("canReadGitHubRefs")) {
			return ""
		}
		return old("GitHub の Issue・PR を読めません。gasho-daemon を更新してください。")
	case "github.refs.resolve":
		if !known || truthy(mf("canResolveGitHubRefs")) {
			return ""
		}
		return old("文脈から GitHub のリポジトリを推定できません。gasho-daemon を更新してください。")
	case "session.skills":
		if !known || truthy(mf("canListSkills")) {
			return ""
		}
		return old("スキルの候補を出せません。gasho-daemon を更新してください。")
	case "account.login.start", "account.login.code", "account.login.cancel", "account.logout", "account.default.set":
		if !known {
			return ""
		}
		// Antigravity's accounts need a gasho-daemon that handles them: an older one knows only Claude's and Codex's.
		if strOr(cmd["agent"]) == "antigravity" && !truthy(mf("canManageAntigravityAccounts")) {
			return old(antigravityAccountsTooOld)
		}
		if truthy(mf("canManageAccounts")) {
			return ""
		}
		return old(accountsTooOld)
	case "account.api.add":
		if !known || truthy(mf("canAddApiAccount")) {
			return ""
		}
		return old(addAPITooOld)
	case "account.cvp.set":
		if !known || truthy(mf("canSetAccountCvp")) {
			return ""
		}
		return old(cvpTooOld)
	case "automation.set", "automation.runs":
		if !known || truthy(mf("canAutomations")) {
			return ""
		}
		return old(automationsTooOld)
	case "automation.create", "automation.edit", "automation.remove", "automation.run", "automation.chat":
		if !known || truthy(mf("canReactions")) {
			return ""
		}
		return old(reactionsTooOld)
	case "session.history", "session.resume":
		if !known || truthy(mf("canResume")) {
			return ""
		}
		return old("過去の会話を一覧にも開き直しもできません。gasho-daemon を更新してください。")
	case "permission.answer":
		r := undefined
		if hasMachine {
			r = h.permissionRequest(machine, get(cmd, "sessionId"), get(cmd, "permissionId"))
		}
		// A question whose hook ran out or never reached gasho-daemon (4rtofl/Gasho.Hub#102): Claude Code asks it in
		// the terminal now, and no answer from Gasho, not even a deny, would reach it. Any reason, known or not.
		if s, ok := str(get(r, "unanswerable")); ok && s != "" {
			return unanswerable
		}
		if strOr(cmd["decision"]) == "deny" {
			break
		}
		tool := strOr(get(r, "toolName"))
		if tool == "AskUserQuestion" {
			if !truthy(get(r, "questions")) {
				return "この質問は Gasho から答えられません。ターミナルか公式アプリで答えてください。"
			}
			if answers, ok := array(get(cmd, "answers")); !ok || len(answers) == 0 {
				return "答えが選ばれていません。画面を読み込み直してから、もう一度答えてください。"
			}
		}
		if tool == "ExitPlanMode" && !defined(get(r, "plan")) {
			return "この確認は Gasho から答えられません。ターミナルか公式アプリで答えてください。"
		}
		return ""
	case "session.rename", "session.fork", "session.remove":
		if !known || versionAtLeast(daemonVersion, sessionActionsSince[0], sessionActionsSince[1]) {
			return ""
		}
		return old("セッションの名前の変更、フォーク、削除を扱えません。gasho-daemon を更新してください。")
	}
	trust := t == "session.launch" && truthy(get(cmd, "trust"))
	if t == "folder.create" || t == "repo.clone" || trust {
		if !known || versionAtLeast(daemonVersion, folderActionsSince[0], folderActionsSince[1]) {
			return ""
		}
		if t == "session.launch" {
			return old("Gasho からフォルダーを信頼できません。gasho-daemon を更新してください。")
		}
		return old("フォルダーの作成と clone を扱えません。gasho-daemon を更新してください。")
	}
	if t != "session.input" {
		return ""
	}
	var have []string
	if list, ok := array(mf("features")); ok {
		for _, f := range list {
			if s, ok := str(f); ok {
				have = append(have, s)
			}
		}
	} else {
		have = legacyFeatures(daemonVersion)
	}
	// What the session's agent can do, as gasho-daemon says; said is whether it says it at all.
	agent := strOr(get(h.session(machine, cmd["sessionId"]), "agent"))
	if agent == "" {
		agent = "claude"
	}
	info := get(mf("agents"), agent)
	ops, said := array(get(info, "operations"))
	// A model of the agent's own list (agentModel, agentEffort) needs a gasho-daemon that lists the models of the
	// session's agent, and switches them.
	agentCan := func(op string) bool {
		_, listed := array(get(info, "models"))
		return listed && slices.Contains(ops, any(op))
	}
	files, _ := array(get(cmd, "files"))
	var missing []string
	for _, x := range []struct {
		asked bool
		can   bool
		name  string
	}{
		{defined(get(cmd, "model")), slices.Contains(have, "model"), "モデル"},
		{defined(get(cmd, "effort")), slices.Contains(have, "effort"), "Effort"},
		{defined(get(cmd, "agentModel")), agentCan("model"), "モデル"},
		{defined(get(cmd, "agentEffort")), agentCan("effort"), "Effort"},
		{defined(get(cmd, "ultracode")), slices.Contains(have, "ultracode"), "Ultracode"},
		{defined(get(cmd, "fast")), slices.Contains(have, "fast"), "Fast"},
		{defined(get(cmd, "simplify")), slices.Contains(have, "simplify"), "回答を簡略化"},
		{defined(get(cmd, "gasshoMode")), slices.Contains(have, "gasshoMode"), "合掌モード"},
		{defined(get(cmd, "plan")), slices.Contains(have, "plan"), "Plan"},
		{defined(get(cmd, "goal")), slices.Contains(have, "goal"), "ゴール"},
		{defined(get(cmd, "orchestration")), slices.Contains(have, "orchestration"), "オーケストレーション"},
		{len(files) > 0, slices.Contains(have, "files"), "ファイルの添付"},
	} {
		if x.asked && !x.can && !slices.Contains(missing, x.name) {
			missing = append(missing, x.name)
		}
	}
	if len(missing) == 0 {
		// The gasho-daemon is new enough, and the session's agent is not one it does these for.
		for _, x := range []struct{ key, name string }{
			{"simplify", "回答を簡略化"}, {"gasshoMode", "合掌モード"}, {"plan", "Plan"}, {"goal", "ゴール"}, {"orchestration", "オーケストレーション"},
		} {
			if defined(get(cmd, x.key)) && said && !slices.Contains(ops, any(x.key)) {
				missing = append(missing, x.name)
			}
		}
		if len(missing) > 0 {
			return "このセッションのエージェントでは、" + strings.Join(missing, "、") + "を使えません。"
		}
		return ""
	}
	return old("次のものを扱えません：" + strings.Join(missing, "、") + "。gasho-daemon を更新してください。")
}

func (h *Hub) onClientClose(c *conn) {
	h.removeClient(c)
	h.appsChanged()
	h.monitorSync(c.monitorMachine)
	delete(h.presence, c)
	delete(h.watching, c)
	for id, x := range h.commands {
		if x.client == c {
			delete(h.commands, id)
		}
	}
	for id, r := range h.pending {
		if r.client == c {
			delete(h.pending, id)
		}
	}
	for id, r := range h.senjuUpdates {
		if r.client == c {
			delete(h.senjuUpdates, id)
		}
	}
	h.onPluginClientClose(c)
	h.onTerminalClientClose(c)
	h.onBrowserClientClose(c)
	h.onHTMLClientClose(c)
}

// ---- devices ----

// checkRevocations closes connections of devices revoked elsewhere (the command line), and takes their machines off
// the browsers.
func (h *Hub) checkRevocations() error {
	ids := slices.Concat(h.order, h.senjuOrder)
	for _, c := range h.clients {
		if !slices.Contains(ids, c.device) {
			ids = append(ids, c.device)
		}
	}
	revoked, err := store.RevokedSince(h.ctx, ids)
	if err != nil || len(revoked) == 0 {
		return err
	}
	return h.disconnectRevoked(revoked)
}

func (h *Hub) disconnectRevoked(ids []string) error {
	for _, id := range ids {
		h.senjuRevoked(id)
		if d := h.daemons[id]; d != nil {
			delete(h.daemons, id)
			h.monitorEnded(d)
			h.forgetScreenMachine(id)
			if h.daemonConns[d] {
				h.close(d, CloseInvalidCredentials, "registration revoked")
			}
			h.onTerminalDaemonClose(id, terminalRevoked)
			h.onBrowserDaemonClose(id, browserRevoked)
			h.onHTMLDaemonClose(id, browserRevoked)
		}
		for _, c := range slices.Clone(h.clients) {
			if c.device != id {
				continue
			}
			h.removeClient(c)
			h.appsChanged()
			h.monitorSync(c.monitorMachine)
			h.close(c, CloseUnauthorized, "registration revoked")
			delete(h.presence, c)
			delete(h.watching, c)
			h.onPluginClientClose(c)
			h.onTerminalClientClose(c)
			h.onBrowserClientClose(c)
			h.onHTMLClientClose(c)
		}
		h.onViewDeviceRevoked(id)
		delete(h.memory, id)
		h.forgetUsage(id)
		delete(h.tellTokenDays, id)
		if h.removeMachine(id) {
			const gone = "working server の登録が外されました。"
			h.failPending(func(r *pendingRequest) bool { return jsEq(r.machine, id) }, gone)
			h.failCommands(func(c *pendingCommand) bool { return jsEq(c.machine, id) }, gone)
			h.failMedia(id, gone)
			h.broadcast(map[string]any{"type": "machine.removed", "id": id})
			if err := h.onPluginDaemonClose(id); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- helpers ----

// nameWorktree names a worktree of a machine, or takes its name away, for every browser.
func (h *Hub) nameWorktree(machine string, dir, name any) (map[string]any, error) {
	if wrong := folderError(dir); wrong != "" {
		return failed(wrong), nil
	}
	given, wrong := worktreeNameOf(name)
	if wrong != "" {
		return failed(wrong), nil
	}
	if err := store.SetWorktreeName(h.ctx, machine, strOr(dir), given); err != nil {
		return nil, err
	}
	names, err := store.WorktreeNames(h.ctx, machine)
	if err != nil {
		return nil, err
	}
	if m := h.machines[machine]; m != nil {
		if names == nil {
			delete(m, "worktreeNames")
		} else {
			m["worktreeNames"] = names
		}
	}
	h.broadcastMachine(machine)
	return succeeded(), nil
}

// forgetMemory stops telling a working server's memory, to the browsers too, when it was known.
func (h *Hub) forgetMemory(id string) {
	if _, ok := h.memory[id]; ok {
		delete(h.memory, id)
		h.broadcast(map[string]any{"type": "machine.memory", "machine": id})
	}
}

func (h *Hub) failRequest(r *pendingRequest, e string) {
	var msg map[string]any
	switch {
	case r.kind == graphRequest:
		msg = obj("type", "git.graph", "machine", r.machine, "sessionId", r.sessionID, "repo", r.repo, "error", e)
	case (r.kind == dirRequest || r.kind == fileRequest) && defined(r.path):
		kind := "dir"
		if r.kind == fileRequest {
			kind = "file"
		}
		msg = obj("type", kind, "machine", r.machine, "sessionId", r.sessionID, "path", r.path, "error", e)
	default:
		msg = obj("type", "transcript.page", "machine", r.machine, "sessionId", r.sessionID,
			"entries", []any{}, "start", 0, "total", 0, "error", e)
	}
	h.send(r.client, msg)
}

func (h *Hub) failPending(match func(*pendingRequest) bool, e string) {
	var ids []string
	for id, r := range h.pending {
		if match(r) {
			ids = append(ids, id)
		}
	}
	// In the order they were made, as the TypeScript gasho-hub's Map keeps them.
	slices.SortFunc(ids, func(a, b string) int { return int(h.pending[a].seq) - int(h.pending[b].seq) })
	for _, id := range ids {
		r := h.pending[id]
		delete(h.pending, id)
		h.failRequest(r, e)
	}
}

func (h *Hub) failCommands(match func(*pendingCommand) bool, e string) {
	var ids []string
	for id, c := range h.commands {
		if match(c) {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int { return int(h.commands[a].seq) - int(h.commands[b].seq) })
	for _, id := range ids {
		c := h.commands[id]
		delete(h.commands, id)
		h.send(c.client, map[string]any{"type": "command.result", "requestId": c.clientRequestID, "machine": c.machine, "result": failed(e)})
	}
}

// joined is the path of name in the folder parent of a working server.
func joined(parent, name string) string {
	if machinepath.OnWindows(parent) {
		return machinepath.Join(parent, name)
	}
	return posixJoin(parent, name)
}

// posixJoin is path.posix.join(a, b) of Node.js.
func posixJoin(a, b string) string {
	joined := b
	switch {
	case a == "":
	case b == "":
		joined = a
	default:
		joined = a + "/" + b
	}
	absolute := strings.HasPrefix(joined, "/")
	var parts []string
	for _, p := range strings.Split(joined, "/") {
		switch p {
		case "", ".":
		case "..":
			if len(parts) > 0 && parts[len(parts)-1] != ".." {
				parts = parts[:len(parts)-1]
			} else if !absolute {
				parts = append(parts, "..")
			}
		default:
			parts = append(parts, p)
		}
	}
	body := strings.Join(parts, "/")
	trailing := ""
	if strings.HasSuffix(joined, "/") && body != "" {
		trailing = "/"
	}
	switch {
	case absolute:
		return "/" + body + trailing
	case body == "":
		return "."
	}
	return body + trailing
}
