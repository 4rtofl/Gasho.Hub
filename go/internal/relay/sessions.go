// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"bytes"

	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// A gasho-daemon sends its whole list of sessions whenever one of them changed: while Claude works, mostly the tokens
// a session used. Browsers that said they take it (features: "machine.sessions") are told only the sessions that
// changed; the rest (an older screen, the apps) get the whole machine as before. Each list taken bumps the machine's
// sessionsSeq, which machine and machine.sessions carry: a browser that finds one missing asks for the machine again
// (machine.get). A gasho-daemon told it may (hub.features) tells only the sessions that changed (sessions.changed),
// applied to the list before to make the whole list. docs/sessions.md.

// takeSessions keeps a working server's list and tells the browsers what changed. A list that changed only in the
// tokens is not written to hub.db: the copy there is what is shown while the working server is offline, and the next
// write (another change, or the gasho-daemon going away) brings it up to date.
func (h *Hub) takeSessions(id string, m map[string]any, list []any) error {
	before, _ := array(m["sessions"])
	withWork(before, list, now())
	changed, ids, same, tokensOnly := sessionChanges(before, list)
	if same {
		return nil
	}
	m["sessions"] = list
	m["sessionsSeq"] = sessionsSeq(m) + 1
	if !tokensOnly {
		h.kept("machines", store.SaveMachine(h.ctx, m))
	}
	var whole, diff []byte
	for _, c := range h.clients {
		if !c.sessionDiffs {
			if whole == nil {
				whole = encode(map[string]any{"type": "machine", "machine": m})
			}
			h.sendBytes(c, whole)
			continue
		}
		if diff == nil {
			diff = encode(map[string]any{"type": "machine.sessions", "machine": id, "seq": m["sessionsSeq"], "ids": ids, "sessions": changed})
		}
		h.sendBytes(c, diff)
	}
	return nil
}

// changedSessions is the whole list a sessions.changed makes of the list before: the sessions it tells (added or
// changed) in place of those before, in the order and of the set of its ids when it has them, of the ids before when
// it does not. ids are every session's id as the gasho-daemon told them, those of the sessions left out with them; a
// session told without the fields a session must have is left out, as sessionsOf leaves it out of the whole list, and
// leftOut are the ids of the sessions so left out, those before (leftOutBefore) with them. ok is false when the list
// cannot be made of it: what it tells is not a list, a session it tells has no id, its ids are not a list of ids, or a
// session of the ids is neither told nor known (without ids: a session it tells is not among the ids before). The
// gasho-daemon is then asked for the whole list.
func changedSessions(before []any, idsBefore []string, leftOutBefore map[string]bool, msg map[string]any) (list []any, ids []string, leftOut map[string]bool, ok bool) {
	told, isList := array(msg["sessions"])
	if !isList {
		return nil, nil, nil, false
	}
	ids = idsBefore
	if v := get(msg, "ids"); defined(v) {
		given, isList := array(v)
		if !isList {
			return nil, nil, nil, false
		}
		ids = make([]string, 0, len(given))
		for _, id := range given {
			sid, ok := str(id)
			if !ok {
				return nil, nil, nil, false
			}
			ids = append(ids, sid)
		}
	}
	among := make(map[string]bool, len(ids))
	for _, sid := range ids {
		among[sid] = true
	}
	bodies := make(map[string]any, len(told))
	invalid := map[string]bool{}
	for _, s := range told {
		sid, ok := str(get(s, "sessionId"))
		if !ok || !among[sid] {
			return nil, nil, nil, false
		}
		if isSession(s) {
			bodies[sid] = s
			delete(invalid, sid)
		} else {
			delete(bodies, sid)
			invalid[sid] = true
		}
	}
	known := make(map[string]any, len(before))
	for _, s := range before {
		known[strOr(get(s, "sessionId"))] = s
	}
	list = make([]any, 0, len(ids))
	leftOut = map[string]bool{}
	for _, sid := range ids {
		if s, ok := bodies[sid]; ok {
			list = append(list, s)
			continue
		}
		if invalid[sid] || leftOutBefore[sid] {
			leftOut[sid] = true
			continue
		}
		s, ok := known[sid]
		if !ok {
			return nil, nil, nil, false
		}
		list = append(list, s)
	}
	return list, ids, leftOut, true
}

// sessionIDsOf are the ids of a list of sessions as told, and the ids of those sessionsOf leaves out of it.
func sessionIDsOf(v any) (ids []string, leftOut map[string]bool) {
	list, _ := array(v)
	ids, leftOut = make([]string, 0, len(list)), map[string]bool{}
	for _, s := range list {
		sid, ok := str(get(s, "sessionId"))
		if !ok {
			continue
		}
		ids = append(ids, sid)
		if !isSession(s) {
			leftOut[sid] = true
		}
	}
	return ids, leftOut
}

func sessionsSeq(m map[string]any) int64 {
	n, _ := m["sessionsSeq"].(int64)
	return n
}

// sessionChanges compares a list of sessions with the one before: the sessions added or changed, every session's id in
// the list's order, whether nothing changed, and whether only tokens and tokenHours did.
func sessionChanges(before, after []any) (changed, ids []any, same, tokensOnly bool) {
	old := make(map[string]any, len(before))
	for _, s := range before {
		old[strOr(get(s, "sessionId"))] = s
	}
	changed, ids = []any{}, make([]any, 0, len(after))
	sameIDs := len(before) == len(after)
	tokensOnly = true
	for i, s := range after {
		sid := strOr(get(s, "sessionId"))
		ids = append(ids, sid)
		if sameIDs && strOr(get(before[i], "sessionId")) != sid {
			sameIDs = false
		}
		prev, ok := old[sid]
		if ok && bytes.Equal(encode(prev), encode(s)) {
			continue
		}
		changed = append(changed, s)
		if !ok || !bytes.Equal(encode(withoutTokens(prev)), encode(withoutTokens(s))) {
			tokensOnly = false
		}
	}
	same = sameIDs && len(changed) == 0
	return changed, ids, same, sameIDs && tokensOnly
}

func withoutTokens(s any) any {
	m, ok := s.(map[string]any)
	if !ok {
		return s
	}
	m = clone(m)
	delete(m, "tokens")
	delete(m, "tokenHours")
	return m
}

// withWork marks each session of a list that is at work (busy, or waiting for an answer: the same work goes on) with
// when its work started and the tokens it had written then (work: startedAt, outputTokens), as the list before had it,
// or from now for a session that was not at work. Every browser is so told the same start, whenever it connects, and
// through a restart of gasho-hub (the list kept in hub.db). A session without tokens is told none: Claude Code's are
// not counted yet, and the count from then would take in the earlier work's; Codex's are what its thread gained since
// gasho-daemon follows it, none until it reports some. docs/sessions.md.
func withWork(before, after []any, at int64) {
	old := make(map[string]any, len(before))
	for _, s := range before {
		old[strOr(get(s, "sessionId"))] = s
	}
	for _, s := range after {
		m, ok := s.(map[string]any)
		if !ok {
			continue
		}
		if status := strOr(m["status"]); status != "busy" && status != "waiting" {
			delete(m, "work")
			continue
		}
		if w := get(old[strOr(m["sessionId"])], "work"); isObject(w) {
			m["work"] = w
			continue
		}
		work := map[string]any{"startedAt": at}
		if output, ok := safeInteger(get(get(m, "tokens"), "output")); ok {
			work["outputTokens"] = output
		} else if m["agent"] == "codex" {
			work["outputTokens"] = int64(0)
		}
		m["work"] = work
	}
}
