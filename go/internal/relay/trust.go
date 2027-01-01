// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import "slices"

// ---- Whether to trust the folder of a subtask (4rtofl/Gasho.Epic#2185, docs/orchestration.md) ----
//
// A subtask of Claude Code given in a folder the person has not trusted waits: the session that gave it asks
// (SessionInfo.trustRequests), and the person answers with session.trustFolder, relayed to its gasho-daemon as the
// other commands are. gasho-daemon asks only while an app that shows it is connected, which it is told by app.features.

const maxTrustRequestID = 100

// appFeatures are what an app can say it takes (AppFeature), in the order the gasho-daemons are told them.
var appFeatures = []string{"machine.sessions", "session.trustFolder"}

// appFeaturesOf is each of appFeatures in what an app said (features).
func appFeaturesOf(v any) []string {
	list, _ := array(v)
	said := []string{}
	for _, f := range appFeatures {
		if slices.Contains(list, any(f)) {
			said = append(said, f)
		}
	}
	return said
}

// appFeaturesTaken is each of appFeatures that any of the apps connected takes.
func (h *Hub) appFeaturesTaken() []string {
	taken := []string{}
	for _, f := range appFeatures {
		if slices.ContainsFunc(h.clients, func(c *conn) bool { return slices.Contains(c.features, f) }) {
			taken = append(taken, f)
		}
	}
	return taken
}

func appFeaturesMessage(taken []string) map[string]any {
	return map[string]any{"type": "app.features", "features": taken}
}

// appsChanged tells the gasho-daemons what the apps take, when it is not what they were told: an app said it, or left.
func (h *Hub) appsChanged() {
	taken := h.appFeaturesTaken()
	if slices.Equal(taken, h.appFeaturesTold) {
		return
	}
	h.appFeaturesTold = taken
	for _, d := range h.daemonList() {
		h.send(d, appFeaturesMessage(taken))
	}
}

// trustFolderError checks an answer to a trust request (session.trustFolder).
func trustFolderError(cmd any) string {
	if !defined(get(cmd, "sessionId")) {
		return "セッションの指定が正しくありません。"
	}
	if _, ok := idOf(get(cmd, "trustRequest"), maxTrustRequestID); !ok {
		return "フォルダーを信頼するかの確認の指定が正しくありません。"
	}
	if !isBool(get(cmd, "trust")) {
		return "信頼の指定が正しくありません。"
	}
	return ""
}

// trustRequests is what a session asks: none from a gasho-daemon that does not know session.trustFolder.
func (h *Hub) trustRequests(machine string, sessionID any) []any {
	list, _ := array(get(h.session(machine, sessionID), "trustRequests"))
	return list
}

// trustLate is what the browser is told of a subtask not started in time by the working server name: gasho-daemon may
// be at it still, which the Gasho server cannot tell.
func trustLate(name string) string {
	return name + " からまだ応答がありません。起動が終わると、任せた作業のセッションが一覧に出ます。"
}
