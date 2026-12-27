// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// ---- What the use of a plan does to an orchestration (4rtofl/Gasho.Epic#1737, docs/orchestration.md) ----
//
// A subtask is given to the next model of its role when the plan of the one before is near its end or used up: its
// session tells which ones were passed over and why (SessionInfo.rerouted). The session that gives the work is never
// moved by itself: it asks (SessionInfo.handoff), and the person answers with session.handoff, relayed to its
// gasho-daemon as the other commands are. When, and to which model, is gasho-daemon's to say.

const (
	maxHandoffID = 100
	// maxLimitName is the longest name of a plan's limit: a model's, or a group's of models.
	maxLimitName = 100
)

// limitKinds are how a limit was met (OrchestrationLimit.kind): the use is at what the settings say (limits), or an
// agent stopped at it.
var limitKinds = []string{"near", "reached"}

// orchestrationOf is a session with what it tells of the orchestration kept to what the protocol names. What is not as
// expected is left out alone.
func orchestrationOf(s any) any {
	rerouted, handoff := get(s, "rerouted"), get(s, "handoff")
	if !defined(rerouted) && !defined(handoff) {
		return s
	}
	// Not changed in place: s may be the one of the list before, which the new list is compared with.
	session := clone(s.(map[string]any))
	set(session, "rerouted", reroutedOf(rerouted))
	set(session, "handoff", handoffOf(handoff))
	return session
}

// reroutedOf is the models passed over until the session's, without those that are not as expected; undefined for
// none.
func reroutedOf(v any) any {
	list, _ := array(v)
	kept := []any{}
	for _, r := range list {
		if from, limit := orchestrationModelOf(get(r, "from")), planLimitOf(get(r, "limit")); defined(from) && defined(limit) {
			kept = append(kept, map[string]any{"from": from, "limit": limit})
		}
	}
	if len(kept) == 0 {
		return undefined
	}
	return kept
}

// handoffOf is a session's question to be handed over. One with no model to go on with can still be declined.
func handoffOf(v any) any {
	id, ok1 := idOf(get(v, "id"), maxHandoffID)
	limit := planLimitOf(get(v, "limit"))
	list, ok2 := array(get(v, "candidates"))
	if !ok1 || !ok2 || !defined(limit) {
		return undefined
	}
	candidates := []any{}
	for _, c := range list {
		if model := orchestrationModelOf(c); defined(model) {
			candidates = append(candidates, model)
		}
	}
	return map[string]any{"id": id, "limit": limit, "candidates": candidates}
}

// planLimitOf is the limit of a plan that was met (OrchestrationLimit): undefined without whose it is, its window or
// its kind; the rest is left out when it is not as expected.
func planLimitOf(v any) any {
	window, kind := get(v, "window"), get(v, "kind")
	if orchestrationAgentError(v) != "" || !isObject(window) || !oneOf(kind, limitKinds) {
		return undefined
	}
	minutes, name, percent, resetsAt := get(window, "minutes"), undefined, get(v, "percent"), get(v, "resetsAt")
	if n, ok := safeInteger(minutes); !ok || n <= 0 {
		minutes = undefined
	}
	if s, ok := idOf(get(window, "name"), maxLimitName); ok {
		name = s
	}
	if n, ok := finite(percent); !ok || n < 0 {
		percent = undefined
	}
	if _, ok := safeInteger(resetsAt); !ok {
		resetsAt = undefined
	}
	return obj("agent", get(v, "agent"), "account", get(v, "account"), "window", obj("minutes", minutes, "name", name),
		"kind", kind, "percent", percent, "resetsAt", resetsAt)
}

// handoffError checks an answer to a handoff (session.handoff): to is the model to go on with, absent to stay.
func handoffError(cmd any) string {
	if !defined(get(cmd, "sessionId")) {
		return "セッションの指定が正しくありません。"
	}
	if _, ok := idOf(get(cmd, "handoff"), maxHandoffID); !ok {
		return "引き継ぎの確認の指定が正しくありません。"
	}
	if to := get(cmd, "to"); defined(to) {
		return orchestrationModelError(to)
	}
	return ""
}

// handoffLate is what the browser is told of a handoff to another model not answered in time by the working server
// name: gasho-daemon may be at it still, which the Gasho server cannot tell.
func handoffLate(name string) string {
	return name + " からまだ応答がありません。引き継ぎが終わると、新しい司令塔がセッションの一覧に出ます。"
}
