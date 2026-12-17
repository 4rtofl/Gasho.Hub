// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// dialOffering is a page of cookie that offers permessage-deflate as mode says, and the extensions it was answered
// with.
func (h *hubT) dialOffering(cookie string, mode websocket.CompressionMode) (*peer, string) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.url, "http")+"/ws/client", &websocket.DialOptions{
		HTTPHeader:      http.Header{"Cookie": {cookie}},
		CompressionMode: mode,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	c.SetReadLimit(64 << 20)
	h.t.Cleanup(func() { c.CloseNow() })
	return &peer{h.t, c}, res.Header.Get("Sec-WebSocket-Extensions")
}

// sessionsOf is a working server's list of n sessions, the one at changed titled again.
func sessionsOf(n, changed int) []any {
	list := make([]any, n)
	for i := range list {
		title := fmt.Sprintf("4rtofl/Gasho.Hub#%d を実装する", 200+i)
		if i == changed {
			title += "（直した）"
		}
		list[i] = map[string]any{
			"sessionId": fmt.Sprintf("s%02d", i), "cwd": fmt.Sprintf("/home/rg/repos/Gasho.Hub-worktrees/%d", 200+i),
			"title": title, "status": "idle", "managed": true, "rcMode": "server", "prLinks": []any{},
		}
	}
	return list
}

// titles are the titles of the sessions of a list, in its order.
func titles(list []any) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i], _ = s.(map[string]any)["title"].(string)
	}
	return out
}

// A page that offers permessage-deflate is answered with it, and reads what the relay sends it, compressed, as a page
// that does not offer it reads it: the snapshot, the whole machine, machine.sessions. A page that does not offer it is
// answered without it (4rtofl/Gasho.Hub#278).
func TestAPageThatOffersPermessageDeflateReadsTheSnapshotAndTheSessions(t *testing.T) {
	h := start(t)
	machine, daemon, plain, cookie := h.registered("1.92.0")
	differ, extensions := h.dialOffering(cookie, websocket.CompressionNoContextTakeover)
	if !strings.HasPrefix(extensions, "permessage-deflate") {
		t.Fatalf("Sec-WebSocket-Extensions: %q", extensions)
	}
	differ.next("snapshot")
	differ.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	differ.send(map[string]any{"type": "ping"})
	differ.next("pong")
	whole, extensions := h.dialOffering(cookie, websocket.CompressionNoContextTakeover)
	if !strings.HasPrefix(extensions, "permessage-deflate") {
		t.Fatalf("Sec-WebSocket-Extensions: %q", extensions)
	}
	whole.next("snapshot")
	if _, extensions := h.dialOffering(cookie, websocket.CompressionDisabled); extensions != "" {
		t.Fatalf("not offered: Sec-WebSocket-Extensions %q", extensions)
	}

	// A list well over the 1 KB from which a message is compressed.
	list := sessionsOf(58, -1)
	daemon.send(map[string]any{"type": "sessions", "sessions": list})
	want := titles(list)
	for name, p := range map[string]*peer{"plain": plain, "whole": whole} {
		m := p.next("machine")["machine"].(map[string]any)
		if got := titles(m["sessions"].([]any)); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s: machine: %v", name, got)
		}
	}
	first := differ.next("machine.sessions")
	if got := titles(first["sessions"].([]any)); fmt.Sprint(got) != fmt.Sprint(want) || len(first["ids"].([]any)) != 58 {
		t.Fatalf("machine.sessions: %v", first)
	}

	// One session changed: only it, to the page that takes what changed.
	daemon.send(map[string]any{"type": "sessions", "sessions": sessionsOf(58, 7)})
	changed := differ.next("machine.sessions")
	if got := titles(changed["sessions"].([]any)); len(got) != 1 || got[0] != "4rtofl/Gasho.Hub#207 を実装する（直した）" ||
		changed["seq"] != first["seq"].(float64)+1 || len(changed["ids"].([]any)) != 58 {
		t.Fatalf("machine.sessions: %v", changed)
	}
	whole.next("machine")

	// A page that connects now is sent the snapshot with them, compressed.
	late, _ := h.dialOffering(cookie, websocket.CompressionNoContextTakeover)
	m := machineIn(t, late.next("snapshot"), machine)["machine"].(map[string]any)
	if got := titles(m["sessions"].([]any)); len(got) != 58 || got[7] != "4rtofl/Gasho.Hub#207 を実装する（直した）" {
		t.Fatalf("snapshot: %v", got)
	}
}
