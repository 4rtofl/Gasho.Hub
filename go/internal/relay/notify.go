// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// Which hook events become notifications, and which notifications only repeat what the user knows (notify.ts of the
// TypeScript gasho-hub, 4rtofl/Gasho.Legacy 3cbef57; src/notify.rs of the Rust one).

import "strings"

// sessionLabel is what a session is called in a notification: its title, its name, its folder's last part, or its
// id's start.
func sessionLabel(s any, sessionID string) string {
	if t := get(s, "title"); truthy(t) {
		return jsString(t)
	}
	if n := get(s, "name"); truthy(n) {
		return jsString(n)
	}
	if cwd, ok := str(get(s, "cwd")); ok && cwd != "" {
		parts := strings.Split(cwd, "/")
		for i := len(parts) - 1; i >= 0; i-- {
			if parts[i] != "" {
				return parts[i]
			}
		}
		return cwd
	}
	return jsSlice(sessionID, 8)
}

const (
	maxTitle    = 120
	maxBody     = 300
	maxPluginID = 32
)

// pluginNotification is what a plugin says of a Stop (plugin API 1.15), when it can be shown.
func pluginNotification(ev any) map[string]any {
	n := get(ev, "notification")
	plugin, ok1 := str(get(n, "plugin"))
	title, ok2 := str(get(n, "title"))
	if !ok1 || !ok2 || jsTrim(title) == "" {
		return nil
	}
	out := map[string]any{"plugin": jsSlice(plugin, maxPluginID), "title": jsSlice(jsTrim(title), maxTitle)}
	if body, ok := str(get(n, "body")); ok && jsTrim(body) != "" {
		out["body"] = jsSlice(jsTrim(body), maxBody)
	}
	return out
}

// boundedHook is a hook event as kept and shown: what a plugin says of a Stop cut to what a notification holds, or left
// out. The latest events go to each browser that connects in one message, which long ones would make too long.
func boundedHook(ev map[string]any) map[string]any {
	out := clone(ev)
	if _, ok := ev["notification"]; !ok {
		return out
	}
	delete(out, "notification")
	if n := pluginNotification(ev); n != nil {
		out["notification"] = n
	}
	return out
}

// orUndefined is ev.summary || undefined.
func orUndefined(v any) any {
	if truthy(v) {
		return v
	}
	return undefined
}

// notificationFor is the notification a hook event deserves, or nil.
func notificationFor(machine string, ev, session any, id string) map[string]any {
	sessionID := strOr(get(ev, "sessionId"))
	label := sessionLabel(session, sessionID)
	n := map[string]any{"id": id, "machine": machine, "sessionId": sessionID, "at": orNull(get(ev, "at")), "read": false}
	done := func(kind, title string, body any) map[string]any {
		n["kind"] = kind
		n["title"] = title
		set(n, "body", body)
		return n
	}
	event := strOr(get(ev, "event"))
	notificationType := strOr(get(ev, "notificationType"))
	switch {
	case event == "Stop":
		if said := pluginNotification(ev); said != nil {
			n["plugin"] = said["plugin"]
			body, ok := said["body"]
			if !ok {
				body = undefined
			}
			return done("done", said["title"].(string), body)
		}
		return done("done", label+" の応答が終わりました", orUndefined(get(ev, "summary")))
	case event == "StopFailure":
		return done("error", label+" がエラーで止まりました", orUndefined(get(ev, "summary")))
	case event == "Notification" && notificationType == "permission_prompt":
		// Claude Code says "needs your permission" for a question or a plan too; the request it is about says which.
		r := undefined
		if requests, ok := array(get(session, "permissionRequests")); ok && len(requests) > 0 {
			r = requests[len(requests)-1]
		}
		switch strOr(get(r, "toolName")) {
		case "AskUserQuestion":
			body := undefined
			if truthy(get(r, "questions")) {
				body = orUndefined(get(r, "summary"))
			}
			return done("permission", label+" が質問しています", body)
		case "ExitPlanMode":
			body := undefined
			if defined(get(r, "plan")) {
				body = orUndefined(get(r, "summary"))
			}
			return done("permission", label+" が計画の承認を待っています", body)
		}
		return done("permission", label+" が権限の確認を待っています", orUndefined(get(ev, "summary")))
	case event == "Notification" && notificationType == "idle_prompt":
		return done("idle", label+" が入力を待っています", orUndefined(get(ev, "summary")))
	}
	return nil
}

type gateState struct {
	// told: the session has been reported waiting for input (a Stop, StopFailure or idle_prompt) since it last did
	// anything.
	told bool
	// automatic: the turn going on began with a prompt Claude Code submitted by itself (HookEvent.automatic).
	automatic bool
	// last is the id of the last notification of the session.
	last string
}

// notificationGate keeps notifications that only repeat what the user knows from reaching them (#91), per session:
//
//   - idle_prompt comes 60 s after the session last did anything, also when that was a reply that a Stop already
//     reported. It is dropped when the session has been reported waiting since its last hook of any other kind.
//   - A turn that Claude Code began by itself ends in a Stop with no input from the user. Its notification is dropped
//     while the session's last one is still unread.
//
// Kept in memory only.
type notificationGate struct {
	sessions map[string]*gateState
}

func newNotificationGate() *notificationGate {
	return &notificationGate{sessions: map[string]*gateState{}}
}

// lastOf is the id of the last notification sent for a session ("" for none), to know beforehand whether it is still
// unread.
func (g *notificationGate) lastOf(machine, sessionID string) string {
	if s := g.sessions[machine+"/"+sessionID]; s != nil {
		return s.last
	}
	return ""
}

// pass says whether to send n (made of ev, nil for none); unread says whether a notification is still unread.
func (g *notificationGate) pass(machine string, ev any, n map[string]any, unread func(id string) bool) bool {
	key := machine + "/" + strOr(get(ev, "sessionId"))
	event := strOr(get(ev, "event"))
	if event == "SessionEnd" {
		delete(g.sessions, key)
		return n != nil
	}
	s := g.sessions[key]
	if s == nil {
		s = &gateState{}
		g.sessions[key] = s
	}
	send := n != nil
	switch {
	case event == "UserPromptSubmit":
		s.told = false
		s.automatic = isTrue(get(ev, "automatic"))
	case event == "Stop" || event == "StopFailure":
		// A failure is notified even in a turn of its own: it may need the user. So is what a plugin says of this
		// turn: it is news, whoever began the turn.
		_, plugin := n["plugin"]
		if event == "Stop" && !plugin && s.automatic && s.last != "" && unread(s.last) {
			send = false
		}
		s.automatic = false
		s.told = true
	case event == "Notification" && strOr(get(ev, "notificationType")) == "idle_prompt":
		if s.told {
			send = false
		}
		s.told = true
	default:
		s.told = false
	}
	if send && n != nil {
		if id, ok := n["id"].(string); ok {
			s.last = id
		}
	}
	return send
}
