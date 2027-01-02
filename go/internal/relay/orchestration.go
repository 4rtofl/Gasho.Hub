// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"fmt"
	"slices"

	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// ---- The settings of the orchestration (4rtofl/Gasho.Epic#1736, docs/orchestration.md) ----
//
// What the person changed of the orchestration (OrchestrationSettings: the agent and model that give the work, what
// each model is good at, the models of each role and their effort, the use of a plan to go by) is
// ServerInfo.orchestration, {} while no one has changed anything. A browser replaces it whole with orchestration.set
// (requestId, settings), answered with server.result once every browser (server) and every gasho-daemon
// (orchestration.settings) was told. What it leaves out is gasho-daemon's own (capabilities' orchestrationDefaults),
// and laying the one over the other is gasho-daemon's: the Gasho server checks the form only.

const (
	// orchestrationKey holds the settings as JSON; "" or absent: none.
	orchestrationKey = "orchestration_settings"

	// The models told of, the tags of one, and the characters of a tag and of the note.
	maxOrchestrationModels = 200
	maxOrchestrationTags   = 10
	maxOrchestrationTag    = 30
	maxOrchestrationNote   = 300
	// The roles, the characters of a role's name, and the candidates of a role.
	maxOrchestrationRoles      = 30
	maxOrchestrationRole       = 60
	maxOrchestrationCandidates = 30
)

// orchestrationLimits are the uses of a plan (OrchestrationLimits) from which a subtask is given to another model, and
// the session that gives the work asks to be handed over.
var orchestrationLimits = []string{"worker", "commander"}

var (
	// orchestrationLevels are OrchestrationLevel, the levels of effort.
	orchestrationLevels = []string{"none", "low", "medium", "high", "xhigh", "max"}
	// orchestrationEfforts are OrchestrationEffort: "recommended" leaves the level to the session that gives the work.
	orchestrationEfforts = append([]string{"recommended"}, orchestrationLevels...)
)

// hasOnly is whether an object has no field but these.
func hasOnly(v any, fields ...string) bool {
	m, _ := v.(map[string]any)
	for k := range m {
		if !slices.Contains(fields, k) {
			return false
		}
	}
	return true
}

// orchestrationModelError checks a model as the orchestration names it (OrchestrationModel): why it cannot be one, or
// "". One with an account may be an API connection's (Claude Code's only), whose name is of any form (AgentAccount.api).
func orchestrationModelError(v any) string {
	if e := orchestrationAgentError(v); e != "" {
		return e
	}
	agent, model := get(v, "agent"), get(v, "model")
	valid := isModel(model)
	if isOtherAgent(agent) {
		valid = isAgentModel(model)
	} else if defined(get(v, "account")) {
		_, valid = idOf(model, maxAPIModel)
	}
	if !valid {
		return "モデルの指定が正しくありません。"
	}
	return ""
}

func orchestrationAgentError(v any) string {
	if !oneOf(get(v, "agent"), agentKinds) {
		return "エージェントの指定が正しくありません。"
	}
	return sessionAccountError(v)
}

// orchestrationCommanderError checks who gives the work: an agent, with its default model when none is named.
func orchestrationCommanderError(v any) string {
	if defined(get(v, "model")) {
		return orchestrationModelError(v)
	}
	return orchestrationAgentError(v)
}

// orchestrationTextError checks a text of one line (what: its name, for people), which may be empty.
func orchestrationTextError(v any, what string, most int) string {
	s, ok := str(v)
	switch {
	case !ok:
		return what + "の指定が正しくありません。"
	case hasControl(s):
		return what + "に改行や制御文字は使えません。"
	case jsLen(s) > most:
		return fmt.Sprintf("%sは%d文字までです。", what, most)
	}
	return ""
}

// orchestrationProfileError checks what a model is good at (OrchestrationProfile): its tags and its note.
func orchestrationProfileError(v any) string {
	if e := orchestrationModelError(v); e != "" {
		return e
	}
	tags, ok := array(get(v, "tags"))
	if !ok {
		return "特徴のタグの指定が正しくありません。"
	}
	if len(tags) > maxOrchestrationTags {
		return fmt.Sprintf("特徴のタグは、1 つのモデルに%d個までです。", maxOrchestrationTags)
	}
	for _, tag := range tags {
		if e := orchestrationTextError(tag, "特徴のタグ", maxOrchestrationTag); e != "" {
			return e
		}
		if jsTrim(strOr(tag)) == "" {
			return "特徴のタグが空です。"
		}
	}
	return orchestrationTextError(get(v, "note"), "特徴のメモ", maxOrchestrationNote)
}

func orchestrationRoleNameError(v any) string {
	if e := orchestrationTextError(v, "役割の名前", maxOrchestrationRole); e != "" {
		return e
	}
	switch name := strOr(v); {
	case jsTrim(name) == "":
		return "役割の名前が空です。"
	case jsTrim(name) != name:
		return "役割の名前の前後に空白は使えません。"
	}
	return ""
}

// orchestrationModelOf is a model as the protocol names it; undefined for what cannot be one.
func orchestrationModelOf(v any) any {
	if orchestrationModelError(v) != "" {
		return undefined
	}
	return obj("agent", get(v, "agent"), "account", get(v, "account"), "model", get(v, "model"))
}

// isUsePercent is an integer from 1 to 100.
func isUsePercent(v any) bool {
	n, ok := safeInteger(v)
	return ok && n >= 1 && n <= 100
}

// orchestrationModelKey is which model an entry is of.
func orchestrationModelKey(v any) [3]string {
	return [3]string{strOr(get(v, "agent")), strOr(get(v, "account")), strOr(get(v, "model"))}
}

// orchestrationSettingsError checks the settings a browser sets: why they cannot be kept, or "". A field this Gasho
// server does not know is refused rather than left out: left out, the browser would be told that it was kept, and
// settings of nothing else would take away those kept.
func orchestrationSettingsError(v any) string {
	const unknown = "オーケストレーションの設定に、この Gasho サーバーの知らない項目があります。gasho-hub を更新してください。"
	if !isObject(v) {
		return "オーケストレーションの設定の指定が正しくありません。"
	}
	if !hasOnly(v, "commander", "models", "roles", "limits") {
		return unknown
	}
	if c := get(v, "commander"); defined(c) {
		if !hasOnly(c, "agent", "account", "model") {
			return unknown
		}
		if e := orchestrationCommanderError(c); e != "" {
			return e
		}
	}
	if l := get(v, "limits"); defined(l) {
		if !isObject(l) {
			return "残枠の閾値の指定が正しくありません。"
		}
		if !hasOnly(l, orchestrationLimits...) {
			return unknown
		}
		for _, k := range orchestrationLimits {
			if n := get(l, k); defined(n) && !isUsePercent(n) {
				return "残枠の閾値は、1〜100 の整数にしてください。"
			}
		}
	}
	if m := get(v, "models"); defined(m) {
		list, ok := array(m)
		if !ok {
			return "モデルの特徴の指定が正しくありません。"
		}
		if len(list) > maxOrchestrationModels {
			return fmt.Sprintf("モデルの特徴は%d個までです。", maxOrchestrationModels)
		}
		seen := map[[3]string]bool{}
		for _, x := range list {
			if !hasOnly(x, "agent", "account", "model", "tags", "note") {
				return unknown
			}
			if e := orchestrationProfileError(x); e != "" {
				return e
			}
			key := orchestrationModelKey(x)
			if seen[key] {
				return "同じモデルの特徴が 2 つあります：" + key[2]
			}
			seen[key] = true
		}
	}
	if r := get(v, "roles"); defined(r) {
		list, ok := array(r)
		if !ok {
			return "役割の指定が正しくありません。"
		}
		if len(list) > maxOrchestrationRoles {
			return fmt.Sprintf("役割は%d個までです。", maxOrchestrationRoles)
		}
		seen := map[string]bool{}
		for _, x := range list {
			if !hasOnly(x, "name", "effort", "candidates") {
				return unknown
			}
			if e := orchestrationRoleNameError(get(x, "name")); e != "" {
				return e
			}
			name := strOr(get(x, "name"))
			if seen[name] {
				return "同じ名前の役割が 2 つあります：" + name
			}
			seen[name] = true
			if e := orchestrationEffortError(x); e != "" {
				return e
			}
			c := get(x, "candidates")
			if !defined(c) {
				continue
			}
			candidates, ok := array(c)
			if !ok {
				return "役割の候補の指定が正しくありません。"
			}
			if len(candidates) > maxOrchestrationCandidates {
				return fmt.Sprintf("役割の候補は、1 つの役割に%d個までです。", maxOrchestrationCandidates)
			}
			for _, y := range candidates {
				if !hasOnly(y, "agent", "account", "model", "effort") {
					return unknown
				}
				if e := orchestrationModelError(y); e != "" {
					return e
				}
				if e := orchestrationEffortError(y); e != "" {
					return e
				}
			}
		}
	}
	return ""
}

// orchestrationEffortError checks the effort of a role or of one of its candidates, which may have none.
func orchestrationEffortError(v any) string {
	if e := get(v, "effort"); defined(e) && !oneOf(e, orchestrationEfforts) {
		return "Effort の指定が正しくありません。"
	}
	return ""
}

// orchestrationDefaultsOf is what a gasho-daemon says the orchestration goes by without settings
// (OrchestrationDefaults), kept to what the protocol names: an entry that is not as expected is left out, as one of an
// agent this Gasho server does not know, and a model or a role is kept once.
func orchestrationDefaultsOf(v any) any {
	models, ok1 := array(get(v, "models"))
	roles, ok2 := array(get(v, "roles"))
	if !ok1 || !ok2 {
		return undefined
	}
	keptModels, seenModels := []any{}, map[[3]string]bool{}
	for _, m := range models {
		key := orchestrationModelKey(m)
		if len(keptModels) == maxOrchestrationModels || orchestrationProfileError(m) != "" || seenModels[key] {
			continue
		}
		seenModels[key] = true
		keptModels = append(keptModels, obj("agent", get(m, "agent"), "account", get(m, "account"), "model", get(m, "model"),
			"tags", get(m, "tags"), "note", get(m, "note")))
	}
	keptRoles, seenRoles := []any{}, map[string]bool{}
	for _, r := range roles {
		name := strOr(get(r, "name"))
		list, ok := array(get(r, "candidates"))
		if len(keptRoles) == maxOrchestrationRoles || orchestrationRoleNameError(get(r, "name")) != "" || !ok || seenRoles[name] {
			continue
		}
		seenRoles[name] = true
		candidates := []any{}
		for _, c := range list {
			candidate, ok := orchestrationModelOf(c).(map[string]any)
			if len(candidates) == maxOrchestrationCandidates || !ok {
				continue
			}
			if orchestrationEffortError(c) == "" {
				set(candidate, "effort", get(c, "effort"))
			}
			candidates = append(candidates, candidate)
		}
		keptRoles = append(keptRoles, obj("name", name, "recommended", recommendedEffortOf(get(r, "recommended")), "candidates", candidates))
	}
	commander := undefined
	if c := get(v, "commander"); orchestrationCommanderError(c) == "" {
		commander = obj("agent", get(c, "agent"), "account", get(c, "account"), "model", get(c, "model"))
	}
	limits := undefined
	if l := get(v, "limits"); isUsePercent(get(l, "worker")) && isUsePercent(get(l, "commander")) {
		limits = map[string]any{"worker": get(l, "worker"), "commander": get(l, "commander")}
	}
	return obj("commander", commander, "models", keptModels, "roles", keptRoles, "limits", limits)
}

// recommendedEffortOf is the effort a gasho-daemon recommends for a role: its level and, when it says one, the level
// for hard work; undefined for what has no level.
func recommendedEffortOf(v any) any {
	effort, hard := get(v, "effort"), get(v, "hard")
	if !oneOf(effort, orchestrationLevels) {
		return undefined
	}
	if !oneOf(hard, orchestrationLevels) {
		hard = undefined
	}
	return obj("effort", effort, "hard", hard)
}

// orchestrationSettings is the settings kept, {} for none. Those another version of the Gasho server kept, which this
// one does not take, are none; they stay in hub.db.
func (h *Hub) orchestrationSettings() (map[string]any, error) {
	kept, _, err := store.GetMeta(h.ctx, orchestrationKey)
	if err != nil || kept == "" {
		return map[string]any{}, err
	}
	settings, ok := decode([]byte(kept)).(map[string]any)
	if !ok || orchestrationSettingsError(settings) != "" {
		return map[string]any{}, nil
	}
	return settings, nil
}

func orchestrationMessage(settings map[string]any) map[string]any {
	return map[string]any{"type": "orchestration.settings", "settings": settings}
}

// orchestrationSet is a browser's orchestration.set, answered with server.result once every page and every
// gasho-daemon was told. A gasho-daemon that does not know orchestration.settings passes it by.
func (h *Hub) orchestrationSet(c *conn, rid any, msg map[string]any) error {
	v := get(msg, "settings")
	if e := orchestrationSettingsError(v); e != "" {
		h.serverResult(c, rid, failed(e))
		return nil
	}
	settings := v.(map[string]any)
	kept := ""
	if len(settings) > 0 {
		kept = string(encode(settings))
	}
	if err := store.SetMeta(h.ctx, orchestrationKey, kept); err != nil {
		h.serverResult(c, rid, notSaved("オーケストレーションの設定", err))
		return err
	}
	if err := h.broadcastServer(); err != nil {
		return err
	}
	for _, d := range h.daemonList() {
		h.send(d, orchestrationMessage(settings))
	}
	h.serverResult(c, rid, succeeded())
	return nil
}
