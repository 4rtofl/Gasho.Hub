// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The plan usage of the working servers' accounts (usage.get → machine.usage), kept in memory, also while a working
// server is offline. Without agent and account it is that of Claude Code's default account, as before the accounts
// (4rtofl/Gasho.Epic#500): the snapshot has those only, and every browser is told them. Those of the other accounts go
// to the browsers that asked for one (conn.accountUsage), since an older one would take them for the default's.

import "math"

const accountUsageTooOld = "この working server では、アカウントごとの使用量を読めません。gasho-daemon を更新してください。"

const antigravityUsageTooOld = "この working server では、Antigravity の使用量を読めません。"

// usageKey is whose usage: an account of an agent of a working server; account "" is the agent's default account.
type usageKey struct{ machine, agent, account string }

// usageKeyOf is the usage that usage.get, or gasho-daemon's answer, names; ok is false when agent or account is not
// as expected.
func usageKeyOf(machine string, agent, account any) (usageKey, bool) {
	k := usageKey{machine: machine, agent: "claude"}
	if defined(agent) {
		if !oneOf(agent, usageAgents) {
			return k, false
		}
		k.agent = agent.(string)
	}
	if defined(account) {
		id, ok := idOf(account, maxAccountID)
		if !ok {
			return k, false
		}
		k.account = id
	}
	return k, true
}

func (k usageKey) isDefault() bool { return k.agent == "claude" && k.account == "" }

// fields are what usage.get and machine.usage say of whose usage it is: nothing for the default account of Claude Code.
func (k usageKey) fields(m map[string]any) map[string]any {
	if !k.isDefault() {
		m["agent"] = k.agent
		if k.account != "" {
			m["account"] = k.account
		}
	}
	return m
}

// defaultUsage is the usage of the working servers' default accounts of Claude Code, by machine (snapshot).
func (h *Hub) defaultUsage() map[string]any {
	out := map[string]any{}
	for k, u := range h.usage {
		if k.isDefault() {
			out[k.machine] = u
		}
	}
	return out
}

// readUsage asks a working server to read the usage of an account again, unless what is known is younger than
// maxAgeMs or a read is under way. A browser that asks for an account other than the default is told what is known of
// it when no read starts, and why it cannot be read on a gasho-daemon that cannot.
func (h *Hub) readUsage(asker *conn, k usageKey, maxAgeMs float64) {
	known, has := h.usage[k]
	told := func() {
		if has && !k.isDefault() {
			h.send(asker, k.fields(map[string]any{"type": "machine.usage", "machine": k.machine, "usage": known}))
		}
	}
	daemon := h.daemons[k.machine]
	if daemon == nil {
		told()
		return
	}
	m := h.machines[k.machine]
	if !k.isDefault() && !truthy(get(m, "canReadAccountUsage")) {
		h.send(asker, k.fields(map[string]any{"type": "machine.usage", "machine": k.machine, "usage": obj("error", accountUsageTooOld)}))
		return
	}
	// An older gasho-daemon, or one whose Beta feature antigravity-usage is disabled.
	if k.agent == "antigravity" && !truthy(get(m, "canReadAntigravityUsage")) {
		h.send(asker, k.fields(map[string]any{"type": "machine.usage", "machine": k.machine, "usage": obj("error", antigravityUsageTooOld)}))
		return
	}
	if _, reading := h.usageReads[k]; reading || !truthy(get(m, "canReadUsage")) {
		told()
		return
	}
	maxAge := maxAgeMs
	if has && truthy(get(known, "error")) {
		maxAge = math.Min(maxAgeMs, 60_000)
	}
	if answered, ok := h.usageAnswered[k]; ok && float64(now()-answered) < math.Max(maxAge, 0) {
		told()
		return
	}
	h.timers++
	generation := h.timers
	h.after(UsageWait, func() { h.usageTimedOut(k, generation) })
	h.usageReads[k] = generation
	reading := map[string]any{}
	if u, ok := known.(map[string]any); ok {
		reading = clone(u)
	}
	reading["reading"] = true
	h.usage[k] = reading
	h.broadcastUsage(k, reading)
	h.send(daemon, k.fields(map[string]any{"type": "usage.get"}))
}

func (h *Hub) usageTimedOut(k usageKey, generation uint64) {
	if g, ok := h.usageReads[k]; !ok || g != generation {
		return
	}
	delete(h.usageReads, k)
	h.usageAnswered[k] = now()
	h.setUsage(k, obj(usageField(k), h.lastRead(k), "error", "使用量の上限を、時間内に読めませんでした。"))
}

// usageRead takes a working server's answer to usage.get: the usage limits of the account it names, or why they could
// not be read. Claude Code's are in usage (PlanUsage), Codex's in codex (CodexLimits), Antigravity's in antigravity
// (AntigravityUsage).
func (h *Hub) usageRead(id string, msg map[string]any) {
	k, ok := usageKeyOf(id, get(msg, "agent"), get(msg, "account"))
	if !ok {
		return
	}
	h.usageAnswered[k] = now()
	field := usageField(k)
	read := get(msg, field)
	if (field == "codex" && isCodexLimits(read)) || (field == "usage" && isPlanUsage(read)) ||
		(field == "antigravity" && isAntigravityUsage(read)) {
		h.setUsage(k, map[string]any{field: read})
		return
	}
	message := "使用量の上限を読めませんでした。"
	if e, ok := str(get(msg, "error")); ok {
		message = jsSlice(e, 300)
	}
	h.setUsage(k, obj(field, h.lastRead(k), "error", message))
}

// usageField is the field of MachineUsage that holds the agent's limits.
func usageField(k usageKey) string {
	switch k.agent {
	case "codex", "antigravity":
		return k.agent
	}
	return "usage"
}

// lastRead is the limits last read of the account, or undefined.
func (h *Hub) lastRead(k usageKey) any {
	if u := get(h.usage[k], usageField(k)); truthy(u) {
		return u
	}
	return undefined
}

// setUsage tells the browsers what is known of the usage of an account; a read under way is over.
func (h *Hub) setUsage(k usageKey, usage map[string]any) {
	delete(h.usageReads, k)
	delete(usage, "reading")
	h.usage[k] = usage
	h.broadcastUsage(k, usage)
}

func (h *Hub) broadcastUsage(k usageKey, usage any) {
	msg := k.fields(map[string]any{"type": "machine.usage", "machine": k.machine, "usage": usage})
	if k.isDefault() {
		h.broadcast(msg)
		return
	}
	text := encode(msg)
	for _, c := range h.clients {
		if c.accountUsage {
			h.sendBytes(c, text)
		}
	}
}

// forgetUsage forgets the usage of a working server's accounts (it was removed).
func (h *Hub) forgetUsage(id string) {
	for k := range h.usage {
		if k.machine == id {
			delete(h.usage, k)
		}
	}
	for k := range h.usageReads {
		if k.machine == id {
			delete(h.usageReads, k)
		}
	}
	for k := range h.usageAnswered {
		if k.machine == id {
			delete(h.usageAnswered, k)
		}
	}
}

// isAntigravityUsage is whether Antigravity's usage limits (AntigravityUsage) have what the browsers read of them: the
// groups of models as agy names them, each with its 5-hour and weekly limits.
func isAntigravityUsage(v any) bool {
	if !isObject(v) {
		return false
	}
	if _, ok := number(get(v, "at")); !ok {
		return false
	}
	groups, ok := array(get(v, "groups"))
	if !ok || len(groups) > 20 {
		return false
	}
	for _, g := range groups {
		if !isObject(g) {
			return false
		}
		if n, ok := str(get(g, "name")); !ok || jsLen(n) < 1 || jsLen(n) > 80 {
			return false
		}
		models, ok := array(get(g, "models"))
		if !ok || len(models) > 50 {
			return false
		}
		for _, m := range models {
			if n, ok := str(m); !ok || jsLen(n) < 1 || jsLen(n) > 80 {
				return false
			}
		}
		for _, k := range []string{"fiveHour", "weekly"} {
			if w := get(g, k); defined(w) && !isWindow(w) {
				return false
			}
		}
	}
	return true
}

// isCodexLimits is whether Codex's usage limits (CodexLimits) have what the browsers read of them.
func isCodexLimits(v any) bool {
	if !isObject(v) {
		return false
	}
	if _, ok := number(get(v, "at")); !ok {
		return false
	}
	for _, k := range []string{"primary", "secondary"} {
		w := get(v, k)
		if !defined(w) {
			continue
		}
		if !isWindow(w) {
			return false
		}
		if m := get(w, "minutes"); defined(m) {
			if _, ok := finite(m); !ok {
				return false
			}
		}
	}
	if p := get(v, "plan"); defined(p) {
		if _, ok := idOf(p, 40); !ok {
			return false
		}
	}
	return true
}
