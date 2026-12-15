// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// What a browser's page says it shows of the conversations (transcript.watch), and the transcript.append of a working
// server sent to the pages that show its conversation only (docs/transcripts.md).

// maxWatched is how many conversations one page may say it shows; a longer list is not taken.
const maxWatched = 100

func watchKey(machine, sessionID string) string { return machine + "\x00" + sessionID }

// transcriptWatch takes the conversations a page shows now, in place of what it said before. A list that is not one is
// not taken: the page keeps what it said.
func (h *Hub) transcriptWatch(c *conn, msg map[string]any) {
	list, ok := array(get(msg, "sessions"))
	if !ok || len(list) > maxWatched {
		return
	}
	shown := make(map[string]bool, len(list))
	for _, s := range list {
		machine, ok1 := str(get(s, "machine"))
		sessionID, ok2 := str(get(s, "sessionId"))
		if !ok1 || !ok2 || machine == "" || sessionID == "" {
			return
		}
		shown[watchKey(machine, sessionID)] = true
	}
	h.watching[c] = shown
}

// transcriptAppend sends what a working server added to a conversation to the pages that show it, and to every page
// that never said what it shows (an older screen).
func (h *Hub) transcriptAppend(machine string, msg map[string]any) {
	sessionID := get(msg, "sessionId")
	h.toWatchers(machine, strOr(sessionID), func() []byte {
		return encode(obj("type", "transcript.append", "machine", machine, "sessionId", sessionID, "entries", get(msg, "entries")))
	})
}

// transcriptTurn sends a turn of a conversation that began or changed (its title made: the
// paged session screen, docs/session-paging.md) to the pages that show the conversation, as transcriptAppend does. A page that
// opens the conversation later reads the turns with its page (transcript.get's turns).
func (h *Hub) transcriptTurn(machine string, msg map[string]any) {
	sessionID := get(msg, "sessionId")
	h.toWatchers(machine, strOr(sessionID), func() []byte {
		return encode(obj("type", "transcript.turn", "machine", machine, "sessionId", sessionID, "turn", get(msg, "turn")))
	})
}

// toWatchers sends a message of a conversation (made once, when a page is to have it) to the pages that show it, and
// to every page that never said what it shows.
func (h *Hub) toWatchers(machine, sessionID string, message func() []byte) {
	key := watchKey(machine, sessionID)
	var text []byte
	for _, c := range h.clients {
		if shown, told := h.watching[c]; told && !shown[key] {
			continue
		}
		if text == nil {
			text = message()
		}
		h.sendBytes(c, text)
	}
}
