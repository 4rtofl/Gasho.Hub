package relay

import (
	"bytes"

	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// A gasho-daemon sends its whole list of sessions whenever one of them changed: while Claude works, mostly the tokens
// a session used. Browsers that said they take it (features: "machine.sessions") are told only the sessions that
// changed; the rest (an older screen, the apps) get the whole machine as before. Each list taken bumps the machine's
// sessionsSeq, which machine and machine.sessions carry: a browser that finds one missing asks for the machine again
// (machine.get). docs/sessions.md.

// takeSessions keeps a working server's list and tells the browsers what changed. A list that changed only in the
// tokens is not written to hub.db: the copy there is what is shown while the working server is offline, and the next
// write (another change, or the gasho-daemon going away) brings it up to date.
func (h *Hub) takeSessions(id string, m map[string]any, list []any) error {
	before, _ := array(m["sessions"])
	changed, ids, same, tokensOnly := sessionChanges(before, list)
	if same {
		return nil
	}
	m["sessions"] = list
	m["sessionsSeq"] = sessionsSeq(m) + 1
	if !tokensOnly {
		if err := store.SaveMachine(h.ctx, m); err != nil {
			return err
		}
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
