// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/plugins"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// headingsOf is ServerInfo.headings of a snapshot or a server message.
func headingsOf(t *testing.T, m map[string]any) []any {
	t.Helper()
	list, ok := m["server"].(map[string]any)["headings"].([]any)
	if !ok {
		t.Fatalf("no headings: %v", m["server"])
	}
	return list
}

// placedOf is MachineInfo.worktreeHeadings of a machine message (nil when it has none).
func placedOf(m map[string]any) map[string]any {
	placed, _ := m["machine"].(map[string]any)["worktreeHeadings"].(map[string]any)
	return placed
}

// machineIn is the working server machine of a snapshot.
func machineIn(t *testing.T, snapshot map[string]any, machine string) map[string]any {
	t.Helper()
	for _, m := range snapshot["machines"].([]any) {
		if m.(map[string]any)["id"] == machine {
			return map[string]any{"machine": m}
		}
	}
	t.Fatalf("no machine %s: %v", machine, snapshot["machines"])
	return nil
}

func heading(id, title string) any { return map[string]any{"id": id, "title": title} }

// resultOf is the result of the server.result with this requestId.
func resultOf(t *testing.T, p *peer, requestID string) map[string]any {
	t.Helper()
	r := p.next("server.result")
	if r["requestId"] != requestID {
		t.Fatalf("server.result: %v", r)
	}
	return r["result"].(map[string]any)
}

// The headings of 「手で決めた状態」 and the heading each worktree was put in are the Gasho server's: told to every
// browser when one changes them, and kept over a restart (4rtofl/Gasho.Hub#99).
func TestTheHeadingsOfTheWorktreesAreToldToEveryBrowserAndKept(t *testing.T) {
	h := start(t)
	machine, _, pc, cookie := h.registered("1.24.0")
	phone := h.browserOf(cookie)
	defaults := []any{heading("in-progress", "進行中"), heading("in-review", "レビュー待ち")}
	connect := func() map[string]any {
		t.Helper()
		p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
		if err != nil {
			t.Fatal(err)
		}
		return p.next("snapshot")
	}
	if got := headingsOf(t, connect()); !reflect.DeepEqual(got, defaults) {
		t.Fatalf("at first: %v", got)
	}

	// A heading added comes last, with an id of its own.
	pc.send(map[string]any{"type": "heading.add", "requestId": "a", "title": "  完了  "})
	var added string
	for _, p := range []*peer{pc, phone} {
		got := headingsOf(t, p.next("server"))
		if len(got) != 3 || got[2].(map[string]any)["title"] != "完了" {
			t.Fatalf("added: %v", got)
		}
		added = got[2].(map[string]any)["id"].(string)
	}
	if r := resultOf(t, pc, "a"); r["ok"] != true || r["headingId"] != added {
		t.Fatalf("add: %v (%s)", r, added)
	}

	// Renamed, the heading keeps its id; moved up, it changes places with the one before it.
	pc.send(map[string]any{"type": "heading.rename", "requestId": "b", "id": "in-review", "title": "レビュー中"})
	pc.send(map[string]any{"type": "heading.move", "requestId": "c", "id": added, "delta": -1})
	want := []any{heading("in-progress", "進行中"), heading(added, "完了"), heading("in-review", "レビュー中")}
	phone.next("server")
	if got := headingsOf(t, phone.next("server")); !reflect.DeepEqual(got, want) {
		t.Fatalf("renamed and moved: %v", got)
	}
	// Moved past the end, nothing changes.
	pc.send(map[string]any{"type": "heading.move", "requestId": "d", "id": "in-progress", "delta": -1})
	for _, rid := range []string{"b", "c", "d"} {
		if r := resultOf(t, pc, rid); r["ok"] != true {
			t.Fatalf("%s: %v", rid, r)
		}
	}

	// A worktree put in a heading is told with its working server, to every browser.
	pc.send(map[string]any{"type": "worktree.place", "requestId": "e", "machine": machine, "path": "/w/a", "heading": added})
	pc.send(map[string]any{"type": "worktree.place", "requestId": "f", "machine": machine, "path": "/w/b", "heading": "in-progress"})
	phone.next("machine")
	if got := placedOf(phone.next("machine")); !reflect.DeepEqual(got, map[string]any{"/w/a": added, "/w/b": "in-progress"}) {
		t.Fatalf("placed: %v", got)
	}
	for _, rid := range []string{"e", "f"} {
		if r := resultOf(t, pc, rid); r["ok"] != true {
			t.Fatalf("%s: %v", rid, r)
		}
	}

	// What cannot be done changes nothing, and says why.
	for rid, msg := range map[string]map[string]any{
		"g": {"type": "heading.add", "title": " "},
		"h": {"type": "heading.add", "title": "改\n行"},
		"i": {"type": "heading.rename", "id": "none", "title": "x"},
		"j": {"type": "heading.move", "id": added, "delta": 2},
		"k": {"type": "heading.remove", "id": "none"},
		"l": {"type": "worktree.place", "machine": machine, "path": "/w/a", "heading": "none"},
		"m": {"type": "worktree.place", "machine": "none", "path": "/w/a", "heading": added},
		"n": {"type": "worktree.place", "machine": machine, "path": "w/a", "heading": added},
	} {
		msg["requestId"] = rid
		pc.send(msg)
		if r := resultOf(t, pc, rid); r["ok"] != false || r["error"] == "" {
			t.Fatalf("%s: %v", rid, r)
		}
	}

	h.restart()
	snapshot := connect()
	if got := headingsOf(t, snapshot); !reflect.DeepEqual(got, want) {
		t.Fatalf("headings after a restart: %v", got)
	}
	if got := placedOf(machineIn(t, snapshot, machine)); !reflect.DeepEqual(got, map[string]any{"/w/a": added, "/w/b": "in-progress"}) {
		t.Fatalf("placed after a restart: %v", got)
	}
}

// Removing a heading takes the worktrees put in it out: they are told in no heading (「その他」). Taking a worktree out
// (no heading) does the same for it alone.
func TestAWorktreeOfAHeadingRemovedIsInNone(t *testing.T) {
	h := start(t)
	machine, _, pc, cookie := h.registered("1.24.0")
	phone := h.browserOf(cookie)
	for i, path := range []string{"/w/a", "/w/b", "/w/c"} {
		into := "in-progress"
		if i == 2 {
			into = "in-review"
		}
		pc.send(map[string]any{"type": "worktree.place", "requestId": path, "machine": machine, "path": path, "heading": into})
		phone.next("machine")
	}
	pc.send(map[string]any{"type": "worktree.place", "requestId": "out", "machine": machine, "path": "/w/b", "heading": nil})
	if got := placedOf(phone.next("machine")); !reflect.DeepEqual(got, map[string]any{"/w/a": "in-progress", "/w/c": "in-review"}) {
		t.Fatalf("taken out: %v", got)
	}

	pc.send(map[string]any{"type": "heading.remove", "requestId": "r", "id": "in-progress"})
	if got := headingsOf(t, phone.next("server")); !reflect.DeepEqual(got, []any{heading("in-review", "レビュー待ち")}) {
		t.Fatalf("removed: %v", got)
	}
	if got := placedOf(phone.next("machine")); !reflect.DeepEqual(got, map[string]any{"/w/c": "in-review"}) {
		t.Fatalf("its worktrees: %v", got)
	}
	pc.send(map[string]any{"type": "heading.remove", "requestId": "s", "id": "in-review"})
	phone.next("server")
	if got := placedOf(phone.next("machine")); got != nil {
		t.Fatalf("none put in any: %v", got)
	}

	// None is kept as none, not taken for never changed.
	h.restart()
	p, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if got := headingsOf(t, p.next("snapshot")); len(got) != 0 {
		t.Fatalf("after a restart: %v", got)
	}
}

// Every worktree keeps its heading, however many there are: none is forgotten for being old (the plugin forgot those
// past 300).
func TestNoWorktreeIsForgottenPast300(t *testing.T) {
	h := start(t)
	machine, _, pc, cookie := h.registered("1.24.0")
	const n = 320
	for i := range n {
		rid := fmt.Sprint(i)
		pc.send(map[string]any{"type": "worktree.place", "requestId": rid, "machine": machine, "path": fmt.Sprintf("/w/%03d", i), "heading": "in-progress"})
		if r := resultOf(t, pc, rid); r["ok"] != true {
			t.Fatalf("%d: %v", i, r)
		}
	}
	h.restart()
	p, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if got := placedOf(machineIn(t, p.next("snapshot"), machine)); len(got) != n || got["/w/000"] != "in-progress" {
		t.Fatalf("%d placed", len(got))
	}
}

// A change of the headings that hub.db cannot keep is answered with why, not left unanswered (the screen told of a
// time-out; 4rtofl/Gasho.Epic#1481): nothing of it is kept, whichever of its writes fails, and no one is told of a
// change.
func TestAHeadingThatHubDbCannotKeepIsAnsweredWithWhy(t *testing.T) {
	for _, tables := range [][]string{{"headings", "worktree_headings"}, {"meta"}} {
		t.Run(tables[0], func(t *testing.T) {
			h := start(t)
			machine, _, browser, cookie := h.registered("1.24.0")
			changes := []struct {
				what string
				msg  map[string]any
			}{
				{"見出し", map[string]any{"type": "heading.add", "title": "完了"}},
				{"見出し", map[string]any{"type": "heading.rename", "id": "in-review", "title": "レビュー中"}},
				{"見出し", map[string]any{"type": "heading.move", "id": "in-review", "delta": -1}},
				{"worktree を入れた見出し", map[string]any{"type": "worktree.place", "machine": machine, "path": "/w/a", "heading": "in-review"}},
				{"見出し", map[string]any{"type": "heading.remove", "id": "in-progress"}},
			}
			h.failWritesOf(true, tables...)
			for _, c := range changes {
				rid := c.msg["type"].(string)
				c.msg["requestId"] = rid
				browser.send(c.msg)
				r := browser.next("server.result", "server", "machine")
				if r["type"] != "server.result" || r["requestId"] != rid {
					t.Fatalf("%s: %v", rid, r)
				}
				if got := r["result"].(map[string]any); got["ok"] != false || !isNotSaved(got["error"], c.what) {
					t.Fatalf("%s: %v", rid, got)
				}
			}
			snapshot := h.browserOfSnapshot(cookie)
			if got := headingsOf(t, snapshot); !reflect.DeepEqual(got, []any{heading("in-progress", "進行中"), heading("in-review", "レビュー待ち")}) {
				t.Fatalf("headings: %v", got)
			}
			if got := placedOf(machineIn(t, snapshot, machine)); got != nil {
				t.Fatalf("placed: %v", got)
			}

			// Once hub.db is written again, the same changes are kept, each once.
			h.failWritesOf(false, tables...)
			for _, c := range changes {
				browser.send(c.msg)
				if r := resultOf(t, browser, c.msg["requestId"].(string)); r["ok"] != true || r["error"] != nil {
					t.Fatalf("%v again: %v", c.msg, r)
				}
			}
			snapshot = h.browserOfSnapshot(cookie)
			got := headingsOf(t, snapshot)
			if len(got) != 2 || !reflect.DeepEqual(got[0], heading("in-review", "レビュー中")) || got[1].(map[string]any)["title"] != "完了" {
				t.Fatalf("headings, again: %v", got)
			}
			if got := placedOf(machineIn(t, snapshot, machine)); !reflect.DeepEqual(got, map[string]any{"/w/a": "in-review"}) {
				t.Fatalf("placed, again: %v", got)
			}
		})
	}
}

// withManifests starts the relay with plugins of these manifests installed, by their ids: of the old make too, as those with a
// web.js alone are.
func withManifests(t *testing.T, manifests map[string]string) *hubT {
	t.Helper()
	dir := t.TempDir()
	for id, manifest := range manifests {
		folder := filepath.Join(dir, "plugins", id)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string]string{"gasho-plugin.json": manifest, "web.js": "export default {}"} {
			if err := os.WriteFile(filepath.Join(folder, name), []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	registry := plugins.NewRegistry(filepath.Join(dir, "plugins"), filepath.Join(dir, "cache"))
	registry.Scan()
	for id := range manifests {
		if e, ok := registry.Get(id); !ok || e.Manifest() == nil {
			t.Fatalf("plugin %s: %+v", id, e)
		}
	}
	return startWith(t, relay.Sources{Plugins: registry})
}

// worktreeStatus is the manifest of the plugin Worktree Status, as its 1.0.0 is (web part only).
const worktreeStatus = `{"id":"worktree-status","name":"Worktree Status","version":"1.0.0","api":"1.9","web":{"js":"web.js"}}`

// A screen that still runs the plugin Worktree Status (loaded before the Gasho server ran no web.js) keeps its shared values as before, and what it
// writes is moved to the headings, until a browser changes them there: from then on, the plugin's values are its own.
func TestWhatThePluginWritesIsMovedUntilTheHeadingsAreChanged(t *testing.T) {
	h := withManifests(t, map[string]string{"worktree-status": worktreeStatus})
	machine, _, pc, cookie := h.registered("1.24.0")
	phone := h.browserOf(cookie)
	shared := func(rid, key string, value any) {
		t.Helper()
		pc.send(map[string]any{"type": "plugin.shared", "requestId": rid, "plugin": "worktree-status", "key": key, "value": value})
		r := pc.next("plugin.result")
		if r["requestId"] != rid || r["result"].(map[string]any)["ok"] != true {
			t.Fatalf("plugin.shared: %v", r)
		}
	}
	key := machine + "\u001f/w/a"
	shared("a", "headings", []any{heading("in-progress", "進行中"), heading("h-x", "完了")})
	if got := headingsOf(t, phone.next("server")); !reflect.DeepEqual(got, []any{heading("in-progress", "進行中"), heading("h-x", "完了")}) {
		t.Fatalf("headings moved: %v", got)
	}
	shared("b", "placed", map[string]any{key: "h-x"})
	if got := placedOf(phone.next("machine")); !reflect.DeepEqual(got, map[string]any{"/w/a": "h-x"}) {
		t.Fatalf("placed moved: %v", got)
	}
	// The plugin reads its own values back, as before.
	p, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	for _, info := range p.next("snapshot")["plugins"].([]any) {
		got := info.(map[string]any)["shared"]
		if !reflect.DeepEqual(got, map[string]any{"headings": []any{heading("in-progress", "進行中"), heading("h-x", "完了")}, "placed": map[string]any{key: "h-x"}}) {
			t.Fatalf("the plugin's values: %v", got)
		}
	}

	pc.send(map[string]any{"type": "heading.rename", "requestId": "c", "id": "h-x", "title": "済み"})
	phone.next("server")
	shared("d", "placed", map[string]any{})
	shared("e", "headings", []any{})
	phone.notSent("server")
	snapshot := h.browserOfSnapshot(cookie)
	if got := headingsOf(t, snapshot); !reflect.DeepEqual(got, []any{heading("in-progress", "進行中"), heading("h-x", "済み")}) {
		t.Fatalf("headings, once changed here: %v", got)
	}
	if got := placedOf(machineIn(t, snapshot, machine)); !reflect.DeepEqual(got, map[string]any{"/w/a": "h-x"}) {
		t.Fatalf("placed, once changed here: %v", got)
	}
}

// browserOfSnapshot is the snapshot another page of a registered browser gets.
func (h *hubT) browserOfSnapshot(cookie string) map[string]any {
	h.t.Helper()
	p, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		h.t.Fatal(err)
	}
	return p.next("snapshot")
}
