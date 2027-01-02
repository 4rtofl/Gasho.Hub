// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

// The replies in G2RUSL and the simplified answers (4rtofl/Gasho.Epic#1460, 4rtofl/Gasho.Hub#366, docs/g2rusl.md).

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A gasho-daemon that takes the g2rusl of a session.launch says canLaunchG2rusl, which the screens are told in its
// machine; a session.launch's g2rusl, a boolean, is relayed as it is, and one that is not is refused.
func TestTheG2ruslOfALaunchIsRelayedAndCanLaunchG2ruslIsTold(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.130.0")

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchG2rusl": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canLaunchG2rusl"] != true {
		t.Fatalf("machine: %v", m)
	}
	for id, asked := range map[string]bool{"on": true, "off": false} {
		browser.send(map[string]any{"type": "session.launch", "requestId": id, "machine": machine, "cwd": "/home/rg", "tables": true, "g2rusl": asked})
		if launch := daemon.next("session.launch"); launch["g2rusl"] != asked || launch["tables"] != true || launch["cwd"] != "/home/rg" {
			t.Fatalf("launch: %v", launch)
		}
	}

	browser.send(map[string]any{"type": "session.launch", "requestId": "b", "machine": machine, "cwd": "/home/rg", "g2rusl": "yes"})
	r := browser.next("command.result")
	if r["requestId"] != "b" || r["result"].(map[string]any)["ok"] != false || r["result"].(map[string]any)["error"] != "G2RUSL の指定が正しくありません。" {
		t.Fatalf("refused: %v", r)
	}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchG2rusl": "yes"})
	if m := browser.next("machine")["machine"].(map[string]any); m["canLaunchG2rusl"] != nil {
		t.Fatalf("not a boolean: %v", m)
	}
}

// A working server that can simplify the answers is told so in its features and its agents' operations, a session's
// simplify reaches the screens, and an input with simplify, on or off, is sent only for a session that can.
func TestSimplifyIsToldRelayedAndRecordedOnlyForASessionThatCan(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.130.0")
	claude := map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model", "simplify"}}
	codex := map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model"}}
	daemon.send(map[string]any{"type": "capabilities", "features": []any{"model", "simplify"}, "agents": map[string]any{"claude": claude, "codex": codex}})
	m := browser.next("machine")["machine"].(map[string]any)
	if got := asJSON(m["features"]); got != `["model","simplify"]` {
		t.Fatalf("features: %s", got)
	}
	if got := asJSON(m["agents"].(map[string]any)["claude"].(map[string]any)["operations"]); got != `["model","simplify"]` {
		t.Fatalf("operations: %s", got)
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "c1", "cwd": "/home/rg", "status": "idle", "managed": true, "simplify": true},
		map[string]any{"sessionId": "x1", "cwd": "/home/rg", "status": "idle", "managed": true, "agent": "codex"},
	}})
	sessions := browser.next("machine")["machine"].(map[string]any)["sessions"].([]any)
	if on, off := sessions[0].(map[string]any), sessions[1].(map[string]any); on["simplify"] != true || off["simplify"] != nil {
		t.Fatalf("sessions: %v", sessions)
	}

	input := func(id, session string, simplify any) map[string]any {
		return map[string]any{"type": "session.input", "requestId": id, "machine": machine, "sessionId": session, "text": "直して", "simplify": simplify}
	}
	for _, c := range []struct {
		asked bool
		tag   string
	}{{true, "on"}, {false, "off"}} {
		browser.send(input(c.tag, "c1", c.asked))
		if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "直して [simplify: "+c.tag+"] (by ") {
			t.Fatalf("audit: %v", e)
		}
		if got := daemon.next("session.input"); got["simplify"] != c.asked || got["text"] != "直して" || got["sessionId"] != "c1" {
			t.Fatalf("relayed: %v", got)
		}
	}

	refused := func(id string, want string) {
		t.Helper()
		if r := browser.next("command.result"); r["requestId"] != id || r["result"].(map[string]any)["ok"] != false || r["result"].(map[string]any)["error"] != want {
			t.Fatalf("refused: %v", r)
		}
	}
	browser.send(input("wrong", "c1", "on"))
	refused("wrong", "回答を簡略化の指定が正しくありません。")
	// The gasho-daemon can, and the session's agent cannot.
	browser.send(input("agent", "x1", true))
	refused("agent", "このセッションのエージェントでは、回答を簡略化を使えません。")
	// An older gasho-daemon.
	daemon.send(map[string]any{"type": "capabilities", "features": []any{"model"}, "agents": map[string]any{"claude": codex, "codex": codex}})
	browser.next("machine")
	browser.send(input("old", "c1", true))
	refused("old", "この working server の gasho-daemon は古いため、次のものを扱えません：回答を簡略化。gasho-daemon を更新してください。")
	// Had one of those been relayed, it would come before this one.
	last := input("last", "c1", nil)
	delete(last, "simplify")
	last["text"] = "次"
	browser.send(last)
	if got := daemon.next("session.input"); got["text"] != "次" {
		t.Fatalf("relayed though refused: %v", got)
	}
}

// The cards of a reply, its G2RUSL and its words, reach the screens whole: with what is appended, and with a page, of
// as much as gasho-daemon sends of them (32 KB for each text, 4 to a block, 4 MB to a page) beside the rest of it.
func TestTheCardsOfAReplyReachTheScreensWhole(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.130.0")

	// Characters JSON escapes, and those an encoder for HTML would too, up to the 32 KB and 4,000 letters of a card.
	line := "<Card title=\"見積もり & 比べ\">\n\t<Slider bind={prs} max={20} /> {prs > 3 && 'a\\b'}\u2028</Card>\n"
	source := strings.Repeat(line, (32<<10)/len(line))
	source += strings.Repeat("x", 32<<10-len(source))
	words := strings.Repeat("字", 4000) + "… (+12 chars)"
	block := func(n int) map[string]any {
		text, cards := "結論です。", []any{}
		for i := range 4 {
			ticket := fmt.Sprintf("%05d%d", n, i)
			text += "\n\n[g2:" + ticket + "]"
			cards = append(cards, map[string]any{"ticket": ticket, "source": source, "words": words})
		}
		return map[string]any{"type": "text", "text": text, "cards": cards}
	}
	entry := func(n int) map[string]any {
		return map[string]any{"uuid": fmt.Sprintf("u%d", n), "role": "assistant", "blocks": []any{block(n)}}
	}

	appended := []any{entry(0)}
	daemon.send(map[string]any{"type": "transcript.append", "sessionId": "s1", "entries": appended})
	if m := browser.next("transcript.append"); m["machine"] != machine || !reflect.DeepEqual(m["entries"], appended) {
		t.Fatalf("transcript.append: the entries are not as they were sent (%d bytes)", len(asJSON(m["entries"])))
	}

	// A page whose cards are 4 MB, after 8 MB of the rest.
	entries := []any{map[string]any{"uuid": "big", "role": "user", "blocks": []any{map[string]any{"type": "text", "text": strings.Repeat("a", 8<<20)}}}}
	for n, size := 1, 0; size < 4<<20; n++ {
		entries = append(entries, entry(n))
		size += 4 * (len(source) + len(words))
	}
	browser.send(map[string]any{"type": "transcript.get", "machine": machine, "sessionId": "s1", "limit": 500})
	get := daemon.next("transcript.get")
	daemon.send(map[string]any{"type": "transcript.page", "requestId": get["requestId"], "sessionId": "s1", "entries": entries, "start": 0, "total": len(entries)})
	// As long as the page of 15 MB of the other test, with -race.
	if page := browser.nextWithin(20*time.Second, "transcript.page"); page["machine"] != machine || !reflect.DeepEqual(page["entries"], entries) {
		t.Fatalf("transcript.page: the entries are not as they were sent (%d bytes)", len(asJSON(page["entries"])))
	}
}

// What the live cards read of a PR, its CI with the rest, goes back as gasho-daemon answered it; an Issue, and a PR
// with no CI, have no checks.
func TestTheChecksOfAPRReachTheScreen(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.130.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadGitHubRefs": true})
	browser.next("machine")

	refs, answer := []any{}, []any{}
	for i, item := range []map[string]any{
		{"kind": "pull", "title": "中継する", "state": "open", "comments": float64(2), "additions": float64(120), "deletions": float64(4), "changedFiles": float64(6),
			"checks": map[string]any{"state": "pending", "done": float64(7), "total": float64(11)}},
		{"kind": "pull", "title": "CI が無い", "state": "open", "comments": float64(0), "additions": float64(1), "deletions": float64(0), "changedFiles": float64(1)},
		{"kind": "issue", "title": "親", "state": "open", "comments": float64(0)},
	} {
		ref := map[string]any{"owner": "4rtofl", "repo": "Gasho.Hub", "number": float64(366 + i)}
		refs = append(refs, ref)
		answer = append(answer, map[string]any{"owner": ref["owner"], "repo": ref["repo"], "number": ref["number"], "item": item})
	}
	browser.send(map[string]any{"type": "github.refs", "requestId": "a", "machine": machine, "refs": refs})
	relayed := daemon.next("github.refs")
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": true, "githubRefs": answer}})
	if r := browser.next("command.result"); r["requestId"] != "a" || !reflect.DeepEqual(r["result"].(map[string]any)["githubRefs"], answer) {
		t.Fatalf("result: %v", r)
	}
}

// With a gasho-daemon and an app that know none of it, nothing of it is added to what they are sent.
func TestNothingOfG2ruslIsAddedForAnOlderGashoDaemonOrApp(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.103.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchTables": true, "features": []any{"model", "fast"},
		"agents": map[string]any{"claude": map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model", "fast"}}}})
	m := browser.next("machine")["machine"].(map[string]any)
	if _, has := m["canLaunchG2rusl"]; has || m["canLaunchTables"] != true || asJSON(m["features"]) != `["model","fast"]` ||
		asJSON(m["agents"].(map[string]any)["claude"].(map[string]any)["operations"]) != `["model","fast"]` {
		t.Fatalf("machine: %v", m)
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "c1", "cwd": "/home/rg", "status": "idle", "managed": true}}})
	if s := browser.next("machine")["machine"].(map[string]any)["sessions"].([]any)[0].(map[string]any); s["simplify"] != nil {
		t.Fatalf("session: %v", s)
	}

	// The keys of a command as gasho-daemon is sent it: those the app sent, without the machine.
	sent := func(cmd map[string]any) {
		t.Helper()
		cmd["requestId"], cmd["machine"] = "a", machine
		browser.send(cmd)
		got := daemon.next(cmd["type"].(string))
		if got["requestId"] == "a" || got["requestId"] == nil {
			t.Fatalf("relayed: %v", got)
		}
		delete(got, "requestId")
		delete(cmd, "requestId")
		delete(cmd, "machine")
		if !reflect.DeepEqual(got, cmd) {
			t.Fatalf("relayed: %v, want %v", got, cmd)
		}
	}
	sent(map[string]any{"type": "session.launch", "cwd": "/home/rg", "agent": "claude", "model": "opus", "effort": "high", "tables": true})
	browser.next("event")
	sent(map[string]any{"type": "session.input", "sessionId": "c1", "text": "直して", "fast": true})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "直して [fast: on] (by ") {
		t.Fatalf("audit: %v", e)
	}

	entries := []any{map[string]any{"uuid": "u", "role": "assistant", "blocks": []any{map[string]any{"type": "text", "text": "[g2:6tqf2d]"}}}}
	daemon.send(map[string]any{"type": "transcript.append", "sessionId": "c1", "entries": entries})
	if got := browser.next("transcript.append")["entries"]; !reflect.DeepEqual(got, entries) {
		t.Fatalf("transcript.append: %v", got)
	}
}
