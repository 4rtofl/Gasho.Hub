// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// The IntegratedBrowser's messages (docs/browser.md, 4rtofl/Gasho.Hub#378).

// browserHub is a working server whose gasho-daemon has browsers, with a session s1, and an app's connection to it.
func browserHub(t *testing.T) (h *hubT, machine string, daemon, app *peer, cookie string) {
	t.Helper()
	h = start(t)
	machine, daemon, app, cookie = h.registered("1.120.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canBrowser": true})
	if m := app.next("machine")["machine"].(map[string]any); m["canBrowser"] != true {
		t.Fatalf("canBrowser: %v", m)
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/home/me/app", "status": "idle", "managed": true}}})
	app.next("machine")
	return h, machine, daemon, app, cookie
}

func openMessage(machine, rid string) map[string]any {
	return map[string]any{"type": "browser.open", "requestId": rid, "machine": machine, "sessionId": "s1", "width": 560, "height": 815, "scale": 2}
}

// openBrowser opens a view of s1's browser from an app, through to the working server: its id.
func openBrowser(t *testing.T, machine string, app, daemon *peer, rid string) string {
	t.Helper()
	app.send(openMessage(machine, rid))
	view, _ := daemon.next("browser.open")["view"].(string)
	daemon.send(map[string]any{"type": "browser.opened", "view": view})
	if r := app.next("browser.opened"); view == "" || r["requestId"] != rid || r["view"] != view || r["machine"] != machine || r["error"] != nil {
		t.Fatalf("browser.opened: %v", r)
	}
	return view
}

// frameOf is a frame of a view, its image the letter as many times as size.
func frameOf(view string, seq int, letter string, size int) map[string]any {
	return map[string]any{"type": "browser.frame", "view": view, "tab": "t1", "seq": seq, "mime": "image/jpeg", "width": 1120,
		"height": 1630, "cssWidth": 560, "cssHeight": 815, "data": strings.Repeat(letter, size)}
}

func textInput(view, text string) map[string]any {
	return map[string]any{"type": "browser.input", "view": view, "tab": "t1", "input": map[string]any{"type": "text", "text": text}}
}

func wantRefused(t *testing.T, p *peer, message, e string) map[string]any {
	t.Helper()
	r := p.next("browser.refused")
	if r["message"] != message || r["error"] != e {
		t.Fatalf("browser.refused: %v, want %s %s", r, message, e)
	}
	return r
}

const (
	notYours   = "このブラウザーは、この画面で開いたものではありません。"
	wrongShape = "ブラウザーへの指定が正しくありません。"
	onlyHTTP   = "開けるのは、http か https のアドレスだけです。"
)

// #378 の 1：開くと gasho-daemon に届き、返った画面が、開いた接続にだけ届く。
func TestABrowsersFramesGoOnlyToTheAppThatOpenedIt(t *testing.T) {
	h, machine, daemon, a, cookie := browserHub(t)
	b, c := h.browserOf(cookie), h.browserOf(cookie)

	msg := openMessage(machine, "a1")
	msg["url"], msg["extra"] = "http://localhost:5173/", "not in the type"
	a.send(msg)
	o := daemon.next("browser.open")
	va, _ := o["view"].(string)
	want := map[string]any{"type": "browser.open", "view": va, "sessionId": "s1", "width": 560.0, "height": 815.0, "scale": 2.0, "url": "http://localhost:5173/"}
	if va == "" || !reflect.DeepEqual(o, want) {
		t.Fatalf("browser.open: %v", o)
	}
	daemon.send(map[string]any{"type": "browser.opened", "view": va})
	if r := a.next("browser.opened"); r["requestId"] != "a1" || r["view"] != va {
		t.Fatalf("opened: %v", r)
	}
	vb := openBrowser(t, machine, b, daemon, "b1")
	if va == vb {
		t.Fatal("one id for two views")
	}

	state := map[string]any{"type": "browser.state", "view": va, "status": "ready", "tab": "t1",
		"tabs": []any{map[string]any{"id": "t1", "url": "http://localhost:5173/?q=1", "title": "x", "errors": 0.0}}}
	daemon.send(state)
	if s := a.next("browser.state"); !reflect.DeepEqual(s, state) {
		t.Fatalf("state: %v", s)
	}
	frame := frameOf(va, 1, "QUJD", 1)
	frame["marks"] = []any{map[string]any{"id": "m1", "rect": map[string]any{"x": 1.5, "y": 2.0, "width": 3.0, "height": 4.0}}, map[string]any{"id": "m2"}}
	daemon.send(frame)
	got := a.next("browser.frame")
	wantFrame, _ := json.Marshal(frame)
	if gotFrame, _ := json.Marshal(got); string(gotFrame) != string(wantFrame) {
		t.Fatalf("frame: %s\nwant %s", gotFrame, wantFrame)
	}
	daemon.send(frameOf(vb, 1, "b", 4))
	if f := b.next("browser.frame"); f["view"] != vb || f["data"] != "bbbb" {
		t.Fatalf("b's frame: %v", f)
	}
	for _, p := range []*peer{a, b, c} {
		p.notSent("browser.frame")
	}

	// What the app says of its view goes back, the fields of the type only.
	a.send(map[string]any{"type": "browser.frame.ack", "view": va, "seq": 1, "extra": 1})
	if ack := daemon.next("browser.frame.ack"); !reflect.DeepEqual(ack, map[string]any{"type": "browser.frame.ack", "view": va, "seq": 1.0}) {
		t.Fatalf("ack: %v", ack)
	}
	for _, m := range []map[string]any{
		{"type": "browser.show", "view": va, "shown": false},
		{"type": "browser.resize", "view": va, "width": 800.0, "height": 600.0, "scale": 1.5},
		{"type": "browser.tab.add", "view": va},
		{"type": "browser.tab.add", "view": va, "url": "https://example.com/"},
		{"type": "browser.tab.select", "view": va, "tab": "t1"},
		{"type": "browser.tab.close", "view": va, "tab": "t1"},
		{"type": "browser.navigate", "view": va, "tab": "t1", "url": "https://example.com/"},
		{"type": "browser.history", "view": va, "tab": "t1", "action": "reload"},
		{"type": "browser.element.get", "view": va, "requestId": "e1", "tab": "t1", "x": 1.5, "y": 2.0},
		{"type": "browser.element.reveal", "view": va, "tab": "t1", "selector": []any{"iframe", "#a"}},
		{"type": "browser.marks.set", "view": va, "tab": "t1", "marks": []any{map[string]any{"id": "m", "url": "http://localhost/", "selector": []any{"#a"}}}},
		{"type": "browser.console.get", "view": va, "requestId": "c1", "tab": "t1"},
		{"type": "browser.selection.get", "view": va, "requestId": "s1", "tab": "t1"},
		{"type": "browser.ports.get", "view": va, "requestId": "p1"},
		{"type": "browser.data.clear", "view": va, "requestId": "d1"},
		{"type": "browser.control", "view": va, "to": "user"},
		{"type": "browser.install", "view": va},
		{"type": "browser.input", "view": va, "tab": "t1", "input": map[string]any{"type": "mouse", "action": "down", "x": 1.0, "y": 2.0, "button": "left", "clicks": 2.0, "modifiers": []any{"shift"}}},
		{"type": "browser.input", "view": va, "tab": "t1", "input": map[string]any{"type": "wheel", "x": 1.0, "y": 2.0, "dx": 0.0, "dy": -40.5}},
		{"type": "browser.input", "view": va, "tab": "t1", "input": map[string]any{"type": "key", "action": "down", "key": "a", "code": "KeyA", "text": "a", "repeat": true}},
		{"type": "browser.input", "view": va, "tab": "t1", "input": map[string]any{"type": "compose", "text": "にほん", "selectionStart": 3.0, "selectionEnd": 3.0}},
		{"type": "browser.input", "view": va, "tab": "t1", "input": map[string]any{"type": "compose", "text": "", "selectionStart": 0.0, "selectionEnd": 0.0}},
		textInput(va, "日本"),
	} {
		a.send(m)
		if got := daemon.next("browser.refused", m["type"].(string)); !reflect.DeepEqual(got, m) {
			t.Errorf("relayed: %v\nwant %v", got, m)
		}
	}
	// What gasho-daemon tells of the view goes to its app only.
	for _, m := range []map[string]any{
		{"type": "browser.element", "view": va, "requestId": "e1", "tab": "t1"},
		{"type": "browser.console", "view": va, "requestId": "c1", "tab": "t1", "entries": []any{}},
		{"type": "browser.cursor", "view": va, "tab": "t1", "action": "click", "inMs": 300.0, "x": 1.0, "y": 2.0, "name": "借りる"},
		{"type": "browser.focus", "view": va, "tab": "t1", "editable": true},
		{"type": "browser.refused", "view": va, "message": "browser.navigate", "error": "だめ"},
	} {
		daemon.send(m)
		if got := a.next(m["type"].(string)); !reflect.DeepEqual(got, m) {
			t.Errorf("told: %v\nwant %v", got, m)
		}
		b.notSent(m["type"].(string))
	}
	// Told it is over: nothing more of it comes.
	daemon.send(map[string]any{"type": "browser.closed", "view": va, "error": "セッションが消えました。"})
	if x := a.next("browser.closed"); x["view"] != va || x["error"] != "セッションが消えました。" {
		t.Fatalf("closed: %v", x)
	}
	daemon.send(frameOf(va, 2, "x", 4))
	daemon.send(frameOf(vb, 2, "x", 4))
	b.next("browser.frame")
	a.notSent("browser.frame")
}

// #378 の 2：ほかの接続からの入力は、gasho-daemon に届かず断られる。
func TestABrowserTakesInputOnlyFromTheAppThatOpenedIt(t *testing.T) {
	h, machine, daemon, a, cookie := browserHub(t)
	b := h.browserOf(cookie)
	view := openBrowser(t, machine, a, daemon, "a1")
	b.send(textInput(view, "not b's"))
	if r := wantRefused(t, b, "browser.input", notYours); r["view"] != view {
		t.Fatalf("refused: %v", r)
	}
	b.send(map[string]any{"type": "browser.console.get", "view": view, "requestId": "r", "tab": "t1"})
	if r := wantRefused(t, b, "browser.console.get", notYours); r["requestId"] != "r" {
		t.Fatalf("refused: %v", r)
	}
	// Closing and acks cross with an end: not answered, nor passed on.
	b.send(map[string]any{"type": "browser.close", "view": view})
	b.send(map[string]any{"type": "browser.frame.ack", "view": view, "seq": 1})
	b.notSent("browser.refused")
	a.send(textInput(view, "a's"))
	if in := daemon.next(""); in["type"] != "browser.input" || in["input"].(map[string]any)["text"] != "a's" {
		t.Fatalf("the first gasho-daemon got: %v", in)
	}
}

// #378 の 3：canBrowser を言わない gasho-daemon には送らず、更新が要ると分かる理由を返す。ほかの断る理由も。
func TestABrowserIsNotOpenedWhereItCannotBe(t *testing.T) {
	h := start(t)
	machine, daemon, app, _ := h.registered("1.0.0")
	refused := func(msg map[string]any, reason, e string) {
		t.Helper()
		app.send(msg)
		if r := app.next("browser.opened"); r["requestId"] != msg["requestId"] || r["view"] != nil || r["reason"] != reason || r["error"] != e {
			t.Fatalf("%v: %v", msg, r)
		}
	}
	refused(openMessage(machine, "old"), "unsupported", "この working server の gasho-daemon は古いため、ブラウザーを開けません。gasho-daemon を更新してください。")
	refused(openMessage("nowhere", "off"), "offline", "この working server はオフラインです。")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canBrowser": true})
	app.next("machine")
	for _, c := range []struct {
		key   string
		value any
		error string
	}{
		{"sessionId", "", "セッションの指定が正しくありません。"},
		{"width", 10, "ブラウザーの大きさの指定が正しくありません。"},
		{"height", 5000, "ブラウザーの大きさの指定が正しくありません。"},
		{"scale", 9, "ブラウザーの大きさの指定が正しくありません。"},
		{"url", "file:///etc/passwd", onlyHTTP},
		{"url", "chrome://settings", onlyHTTP},
		{"url", 1, onlyHTTP},
	} {
		msg := openMessage(machine, "x")
		msg[c.key] = c.value
		refused(msg, "invalid", c.error)
	}
	daemon.notSentTo(app, "browser.open")

	// gasho-daemon's own refusal; a reason not known is told as failed.
	for told, want := range map[string]string{"noSession": "noSession", "limit": "limit", "later": "failed"} {
		app.send(openMessage(machine, told))
		view := daemon.next("browser.open")["view"]
		daemon.send(map[string]any{"type": "browser.opened", "view": view, "error": "開けません。", "reason": told})
		if r := app.next("browser.opened"); r["requestId"] != told || r["reason"] != want || r["error"] != "開けません。" || r["view"] != nil {
			t.Fatalf("%s: %v", told, r)
		}
	}
	for range 8 {
		openBrowser(t, machine, app, daemon, "many")
	}
	refused(openMessage(machine, "9"), "limit", "1 つの画面で開けるブラウザーは 8 までです。")
}

// notSentTo is that nothing of the type was sent to a gasho-daemon by what the app did so far: a message of the app's
// relayed after it comes first.
func (p *peer) notSentTo(app *peer, typ string) {
	p.t.Helper()
	app.send(map[string]any{"type": "ping"})
	app.next("pong")
	p.send(map[string]any{"type": "sessions.changed", "sessions": []any{}})
	for {
		// The list was not told whole on this connection: it is asked for.
		m := p.next("")
		if m["type"] == typ {
			p.t.Fatalf("sent: %v", m)
		}
		if m["type"] == "sessions.get" {
			return
		}
	}
}

// #378 の 4 と 5：読むのが遅い接続では古い画面を捨てて最後の 1 枚を届け、そのあいだ、ほかの接続の中継を待たせず、
// 同じ接続でも会話を先に届ける。
func TestASlowAppGetsTheLastFrameAndItHoldsUpNothingElse(t *testing.T) {
	h, machine, daemon, slow, cookie := browserHub(t)
	view := openBrowser(t, machine, slow, daemon, "s")
	fast := h.browserOf(cookie)
	_, _, other := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "mac"}, nil)
	second, err := h.dial("/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	second.send(map[string]any{"type": "hello", "machineId": other["deviceId"], "token": other["token"], "daemonVersion": "1.0.0"})
	second.next("welcome")

	// The slow app reads nothing while gasho-daemon sends 30 frames of 1 MB.
	const frames = 30
	flooded := make(chan error, 1)
	go func() {
		for i := range frames {
			msg, _ := json.Marshal(frameOf(view, i+1, "z", 1<<20))
			if err := daemon.c.Write(context.Background(), websocket.MessageText, msg); err != nil {
				flooded <- err
				return
			}
		}
		flooded <- nil
	}()
	var slowest time.Duration
	rounds := 0
	for done := false; !done; {
		select {
		case err := <-flooded:
			if err != nil {
				t.Fatal(err)
			}
			done = true
		default:
		}
		began := time.Now()
		second.send(map[string]any{"type": "transcript.append", "sessionId": "s2", "entries": []any{}})
		fast.next("transcript.append")
		fast.send(map[string]any{"type": "ping"})
		fast.next("pong")
		slowest = max(slowest, time.Since(began))
		rounds++
	}
	t.Logf("the slowest: %v (%d rounds)", slowest, rounds)
	if slowest > 300*time.Millisecond {
		t.Fatalf("the relay was held up %v", slowest)
	}
	// The last frame is taken by the relay before the conversation goes on.
	daemon.send(map[string]any{"type": "transcript.append", "sessionId": "s1", "entries": []any{}})
	for fast.next("transcript.append")["sessionId"] != "s1" {
	}

	// Once it reads: the conversation before the frame that waited, some frames never, the last one whole.
	seen, last, talked := 0, 0.0, false
	for last != frames {
		m := slow.nextWithin(20*time.Second, "browser.frame", "transcript.append")
		if m["type"] == "transcript.append" {
			talked = talked || m["sessionId"] == "s1"
			continue
		}
		seq := m["seq"].(float64)
		if seq <= last || len(m["data"].(string)) != 1<<20 {
			t.Fatalf("frame %v after %v (%d)", seq, last, len(m["data"].(string)))
		}
		seen, last = seen+1, seq
	}
	t.Logf("%d of %d frames reached the slow app", seen, frames)
	if !talked {
		t.Fatal("the conversation waited behind the last frame")
	}
	if seen > frames/2 {
		t.Fatalf("%d of %d frames were kept for a slow app", seen, frames)
	}
	slow.notSent("browser.frame")
}

// The frames waiting are kept for each view apart, and one of a view closed is not sent.
func TestTheLastFrameOfEachViewIsKept(t *testing.T) {
	h, machine, daemon, app, cookie := browserHub(t)
	other := h.browserOf(cookie)
	a, b, c := openBrowser(t, machine, app, daemon, "a"), openBrowser(t, machine, app, daemon, "b"), openBrowser(t, machine, app, daemon, "c")
	// Nothing is read: the first frames fill what the connection takes, and the rest wait.
	for i := range 10 {
		for _, v := range []string{a, b, c} {
			daemon.send(frameOf(v, i+1, "z", 1<<20))
		}
	}
	daemon.send(map[string]any{"type": "browser.closed", "view": c, "error": "終わりました。"})
	// All of it is taken by the relay before the app reads.
	daemon.send(map[string]any{"type": "transcript.append", "sessionId": "s1", "entries": []any{}})
	other.next("transcript.append")
	last, closed := map[any]float64{}, false
	for last[a] != 10 || last[b] != 10 {
		m := app.nextWithin(20*time.Second, "browser.frame", "browser.closed")
		if m["type"] == "browser.closed" {
			closed = true
			continue
		}
		last[m["view"]] = m["seq"].(float64)
	}
	if !closed || last[c] == 10 {
		t.Fatalf("closed: %v, frames: %v", closed, last)
	}
}

// #378 の 6：アプリが切れると gasho-daemon に伝わり、gasho-daemon が切れるとアプリに理由が届く。
func TestABrowserEndsWithEitherConnection(t *testing.T) {
	h, machine, daemon, a, cookie := browserHub(t)
	b := h.browserOf(cookie)
	va, vb := openBrowser(t, machine, a, daemon, "a1"), openBrowser(t, machine, b, daemon, "b1")
	a.send(map[string]any{"type": "browser.close", "view": va})
	if c := daemon.next("browser.close"); c["view"] != va {
		t.Fatalf("closed: %v", c)
	}
	b.c.Close(websocket.StatusNormalClosure, "")
	if c := daemon.next("browser.close"); c["view"] != vb {
		t.Fatalf("app gone: %v", c)
	}
	const gone = "working server との接続が切れました。"
	va = openBrowser(t, machine, a, daemon, "a2")
	a.send(openMessage(machine, "a3"))
	daemon.next("browser.open")
	daemon.c.Close(websocket.StatusNormalClosure, "")
	told := 0
	for told < 2 {
		switch m := a.next("browser.closed", "browser.opened"); m["type"] {
		case "browser.closed":
			if m["view"] != va || m["error"] != gone {
				t.Fatalf("daemon gone: %v", m)
			}
			told++
		case "browser.opened":
			if m["requestId"] != "a3" || m["error"] != gone || m["reason"] != "offline" {
				t.Fatalf("daemon gone as it opened: %v", m)
			}
			told++
		}
	}
	a.send(textInput(va, "late"))
	wantRefused(t, a, "browser.input", notYours)
}

// The views end as their gasho-daemon connects again in place of the connection they were opened on (which it starts
// without any), and as its working server is revoked.
func TestABrowserEndsAsItsGashoDaemonConnectsAgainOrIsRevoked(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	app, machine := h.browserOf(strings.Split(headers.Get("Set-Cookie"), ";")[0]), m["deviceId"].(string)
	connect := func() *peer {
		t.Helper()
		d, err := h.dial("/ws/daemon", nil)
		if err != nil {
			t.Fatal(err)
		}
		d.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": "1.120.0"})
		d.next("welcome")
		d.send(map[string]any{"type": "capabilities", "canBrowser": true})
		for app.next("machine")["machine"].(map[string]any)["canBrowser"] != true {
		}
		return d
	}
	ended := func(view, e string) {
		t.Helper()
		if x := app.next("browser.closed"); x["view"] != view || x["error"] != e {
			t.Fatalf("closed: %v", x)
		}
	}
	first := connect()
	view := openBrowser(t, machine, app, first, "a1")
	d, err := h.dial("/ws/daemon", nil)
	if err != nil {
		t.Fatal(err)
	}
	d.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": "1.120.0"})
	ended(view, "working server との接続が切れました。")
	view = openBrowser(t, machine, app, d, "a2")
	h.hub.DeviceRevoked(machine)
	ended(view, "working server の登録が外されました。")
}

// #378 の 7：browser の無い session.launch は今と同じ形で届く。あるときは、受けられる gasho-daemon にだけそのまま届く。
func TestTheBrowserToolsOfALaunchAreAskedForOnlyWhereTheyCanBe(t *testing.T) {
	h := start(t)
	machine, daemon, app, _ := h.registered("1.120.0")
	launch := func(rid string, extra ...any) {
		msg := map[string]any{"type": "session.launch", "requestId": rid, "machine": machine, "cwd": "/home/me"}
		for i := 0; i < len(extra); i += 2 {
			msg[extra[i].(string)] = extra[i+1]
		}
		app.send(msg)
	}
	plain := func() {
		t.Helper()
		launch("plain")
		got := daemon.next("session.launch")
		delete(got, "requestId")
		if !reflect.DeepEqual(got, map[string]any{"type": "session.launch", "cwd": "/home/me"}) {
			t.Fatalf("launch: %v", got)
		}
	}
	refused := func(e string) {
		t.Helper()
		r := app.next("command.result")["result"].(map[string]any)
		if r["ok"] != false || r["error"] != e {
			t.Fatalf("result: %v", r)
		}
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canBrowser": true})
	if m := app.next("machine")["machine"].(map[string]any); m["canBrowser"] != true || m["canLaunchBrowser"] != nil {
		t.Fatalf("machine: %v", m)
	}
	plain()
	launch("old", "browser", true)
	refused("この working server の gasho-daemon は古いため、ブラウザーの道具を渡せません。gasho-daemon を更新してください。")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canBrowser": true, "canLaunchBrowser": true})
	if m := app.next("machine")["machine"].(map[string]any); m["canLaunchBrowser"] != true {
		t.Fatalf("machine: %v", m)
	}
	plain()
	launch("wrong", "browser", "yes")
	refused("ブラウザーの道具の指定が正しくありません。")
	launch("new", "browser", true)
	if got := daemon.next("session.launch"); got["browser"] != true {
		t.Fatalf("launch: %v", got)
	}
}

// #378 の 8：打った文字と、アドレスの ? から後ろは、操作のログにも gasho-hub のログにも出ない。
func TestWhatIsTypedAndTheQueryOfAnAddressAreNotRecorded(t *testing.T) {
	log := &lockedLog{}
	t.Cleanup(hublog.WriteTo(log))
	h, machine, daemon, app, _ := browserHub(t)
	msg := openMessage(machine, "a1")
	msg["url"] = "https://user:hunter2@example.com/login?token=hunter2#hunter2"
	app.send(msg)
	e := event(t, app, "Gasho:browser.open")
	if s := e["summary"].(string); !strings.HasPrefix(s, "/home/me/app https://example.com/login (by ") || e["sessionId"] != "s1" || e["machine"] != machine {
		t.Fatalf("open: %v", e)
	}
	o := daemon.next("browser.open")
	if o["url"] != msg["url"] {
		t.Fatalf("url: %v", o)
	}
	view := o["view"].(string)
	daemon.send(map[string]any{"type": "browser.opened", "view": view})
	app.next("browser.opened")
	app.send(textInput(view, "hunter2"))
	app.send(map[string]any{"type": "browser.input", "view": view, "tab": "t1", "input": map[string]any{"type": "key", "action": "down", "key": "hunter2", "code": "KeyH", "text": "hunter2"}})
	app.send(map[string]any{"type": "browser.navigate", "view": view, "tab": "t1", "url": "https://example.com/?hunter2"})
	app.send(map[string]any{"type": "browser.input", "view": view, "tab": "t1", "input": map[string]any{"type": "text", "text": "hunter2", "x": 1}})
	app.send(map[string]any{"type": "browser.input", "view": view, "tab": "t1", "input": "hunter2"})
	wantRefused(t, app, "browser.input", wrongShape)
	app.send(map[string]any{"type": "browser.control", "view": view, "to": "user"})
	if s := event(t, app, "Gasho:browser.control")["summary"].(string); !strings.HasPrefix(s, "/home/me/app [user] (by ") {
		t.Fatalf("control: %s", s)
	}
	app.send(map[string]any{"type": "browser.install", "view": view})
	event(t, app, "Gasho:browser.install")
	app.send(map[string]any{"type": "browser.close", "view": view})
	event(t, app, "Gasho:browser.close")
	app.notSent("event")
	if n, err := db.SelectOne[int64](h.ctx, "SELECT COUNT(*) FROM events WHERE data LIKE '%hunter2%'"); err != nil || n != 0 {
		t.Fatalf("recorded: %d %v", n, err)
	}
	if n, err := db.SelectOne[int64](h.ctx, "SELECT COUNT(*) FROM events WHERE data LIKE '%Gasho:browser.%'"); err != nil || n != 4 {
		t.Fatalf("operations recorded: %d %v", n, err)
	}
	if strings.Contains(log.String(), "hunter2") {
		t.Fatalf("log: %s", log.String())
	}
}

// #378 の 9：形の違うメッセージと大きすぎる画面は、接続を落とさずに断る。
func TestWrongMessagesOfABrowserAreRefusedAndTheConnectionsGoOn(t *testing.T) {
	_, machine, daemon, app, _ := browserHub(t)
	app.send(openMessage(machine, "a1"))
	view := daemon.next("browser.open")["view"].(string)
	app.send(textInput(view, "early"))
	wantRefused(t, app, "browser.input", "ブラウザーは、まだ開いていません。")
	daemon.send(map[string]any{"type": "browser.opened", "view": view})
	app.next("browser.opened")

	in := func(pairs ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i < len(pairs); i += 2 {
			m[pairs[i].(string)] = pairs[i+1]
		}
		return map[string]any{"type": "browser.input", "tab": "t1", "input": m}
	}
	many := make([]any, 101)
	for i := range many {
		many[i] = map[string]any{"id": "m", "url": "http://localhost/", "selector": []any{"a"}}
	}
	for _, m := range []map[string]any{
		in("type", "mouse", "action", "down", "x", 1, "y", 1),
		in("type", "mouse", "action", "push", "x", 1, "y", 1, "button", "left"),
		in("type", "mouse", "action", "move", "x", "1", "y", 1),
		in("type", "mouse", "action", "move", "x", 1e9, "y", 1),
		in("type", "mouse", "action", "move", "x", 1, "y", 1, "modifiers", []any{"hyper"}),
		in("type", "mouse", "action", "down", "x", 1, "y", 1, "button", "left", "clicks", 4),
		in("type", "wheel", "x", 1, "y", 1, "dx", 1),
		in("type", "key", "action", "down", "key", "", "code", "KeyA"),
		in("type", "key", "action", "up", "key", "a", "code", "KeyA", "text", "a"),
		in("type", "text", "text", ""),
		in("type", "text", "text", strings.Repeat("あ", 30_000)),
		in("type", "compose", "text", "あ", "selectionStart", 2, "selectionEnd", 2),
		in("type", "compose", "text", "あ", "selectionStart", 1, "selectionEnd", 0),
		in("type", "script", "text", "x"),
		{"type": "browser.input", "input": map[string]any{"type": "text", "text": "x"}},
		{"type": "browser.show", "shown": "no"},
		{"type": "browser.resize", "width": 560.5, "height": 815, "scale": 1},
		{"type": "browser.history", "tab": "t1", "action": "home"},
		{"type": "browser.control", "to": "me"},
		{"type": "browser.element.get", "requestId": "e", "tab": "t1", "x": 1},
		{"type": "browser.element.reveal", "tab": "t1", "selector": []any{}},
		{"type": "browser.marks.set", "tab": "t1", "marks": many},
		{"type": "browser.marks.set", "tab": "t1", "marks": []any{map[string]any{"id": "m"}}},
		{"type": "browser.console.get", "tab": "t1"},
		{"type": "browser.selection.get", "requestId": "s"},
		{"type": "browser.select.choose", "tab": "t1", "selected": []any{0}},
		{"type": "browser.select.choose", "tab": "t1", "id": "l", "selected": 0},
		{"type": "browser.select.choose", "tab": "t1", "id": "l", "selected": nil},
		{"type": "browser.select.choose", "tab": "t1", "id": "l", "selected": []any{-1}},
		{"type": "browser.select.choose", "tab": "t1", "id": "l", "selected": []any{5000}},
		{"type": "browser.select.choose", "tab": "t1", "id": "l", "selected": []any{0.5}},
		{"type": "browser.select.choose", "tab": "t1", "id": "l", "selected": make([]int, 5001)},
		{"type": "browser.ports.get"},
		{"type": "browser.data.clear", "requestId": ""},
	} {
		m["view"] = view
		app.send(m)
		wantRefused(t, app, m["type"].(string), wrongShape)
	}
	for _, url := range []any{"file:///etc/passwd", "chrome://settings", "javascript:alert(1)", "http://", "https://a b/", nil, "http://localhost/" + strings.Repeat("x", 9000)} {
		app.send(map[string]any{"type": "browser.navigate", "view": view, "tab": "t1", "url": url})
		wantRefused(t, app, "browser.navigate", onlyHTTP)
	}

	big := frameOf(view, 7, "z", 4<<20+1)
	daemon.send(big)
	if r := wantRefused(t, daemon, "browser.frame", "画面が大きすぎます。"); r["seq"] != 7.0 || r["view"] != view {
		t.Fatalf("too large: %v", r)
	}
	for key, value := range map[string]any{"mime": "text/html", "width": 0, "height": "1", "cssWidth": -1, "cssHeight": nil, "seq": "x", "tab": 1, "data": 5, "marks": "x"} {
		f := frameOf(view, 8, "z", 4)
		f[key] = value
		daemon.send(f)
		wantRefused(t, daemon, "browser.frame", "画面の形が正しくありません。")
	}
	for _, m := range []map[string]any{
		{"type": "browser.state", "view": view, "status": "ready"},
		{"type": "browser.cursor", "view": view, "tab": "t1", "action": "click"},
		{"type": "browser.element", "view": view, "tab": "t1"},
		{"type": "browser.selection", "view": view, "requestId": "s", "tab": "t1"},
		{"type": "browser.ports", "view": view, "requestId": "p"},
		{"type": "browser.select", "view": view, "tab": "t1"},
		{"type": "browser.select", "view": view, "tab": "t1", "id": "l", "list": nil},
		{"type": "browser.select", "view": view, "tab": "t1", "id": "l", "list": map[string]any{"options": []any{}, "selected": []any{}}},
		{"type": "browser.select", "view": view, "tab": "t1", "id": "l", "list": map[string]any{"rect": map[string]any{}, "selected": []any{}}},
		{"type": "browser.select", "view": view, "tab": "t1", "id": "l", "list": map[string]any{"rect": map[string]any{}, "options": []any{}, "selected": 1}},
		{"type": "browser.state", "view": view, "status": "ready", "tabs": []any{map[string]any{"id": "t", "title": strings.Repeat("x", 1<<20)}}},
	} {
		daemon.send(m)
		wantRefused(t, daemon, m["type"].(string), "ブラウザーの知らせの形が正しくありません。")
	}

	// Both go on.
	daemon.send(frameOf(view, 9, "z", 4<<20))
	if f := app.next("browser.frame"); f["seq"] != 9.0 {
		t.Fatalf("frame: %v", f["seq"])
	}
	app.send(textInput(view, "まだ使える"))
	if m := daemon.next("browser.input"); m["input"].(map[string]any)["text"] != "まだ使える" {
		t.Fatalf("input: %v", m)
	}
}

// #378 の 10：ポートと選んだ文字の答えは、尋ねた接続にだけ届く。選んだ文字は、操作のログにも gasho-hub のログにも出ない。
func TestThePortsAndTheSelectionGoOnlyToTheAppThatAsked(t *testing.T) {
	log := &lockedLog{}
	t.Cleanup(hublog.WriteTo(log))
	h, machine, daemon, a, cookie := browserHub(t)
	b := h.browserOf(cookie)
	view := openBrowser(t, machine, a, daemon, "a1")
	openBrowser(t, machine, b, daemon, "b1")
	for _, c := range []struct{ ask, answer map[string]any }{
		{map[string]any{"type": "browser.ports.get", "view": view, "requestId": "p"},
			map[string]any{"type": "browser.ports", "view": view, "requestId": "p", "ports": []any{map[string]any{"port": 5173.0, "process": "vite"}, map[string]any{"port": 8080.0}}}},
		{map[string]any{"type": "browser.selection.get", "view": view, "requestId": "s", "tab": "t1"},
			map[string]any{"type": "browser.selection", "view": view, "requestId": "s", "tab": "t1", "text": "選んだ秘密", "truncated": true}},
		{map[string]any{"type": "browser.selection.get", "view": view, "requestId": "n", "tab": "t1"},
			map[string]any{"type": "browser.selection", "view": view, "requestId": "n", "tab": "t1", "text": ""}},
	} {
		a.send(c.ask)
		if got := daemon.next(c.ask["type"].(string)); !reflect.DeepEqual(got, c.ask) {
			t.Fatalf("asked: %v", got)
		}
		daemon.send(c.answer)
		if got := a.next(c.answer["type"].(string)); !reflect.DeepEqual(got, c.answer) {
			t.Fatalf("answered: %v", got)
		}
		b.notSent(c.answer["type"].(string))
	}
	if n, err := db.SelectOne[int64](h.ctx, "SELECT COUNT(*) FROM events WHERE data LIKE '%選んだ秘密%' OR data LIKE '%selection%'"); err != nil || n != 0 {
		t.Fatalf("recorded: %d %v", n, err)
	}
	if strings.Contains(log.String(), "選んだ秘密") {
		t.Fatalf("log: %s", log.String())
	}
}

// #378 の 11：cookie と保存したデータを消すと、gasho-daemon に届き、済んだか、できなかったわけが返る。
func TestTheDataOfABrowserIsClearedAndTheAppIsTold(t *testing.T) {
	_, machine, daemon, app, _ := browserHub(t)
	view := openBrowser(t, machine, app, daemon, "a1")
	for _, answer := range []map[string]any{
		{"type": "browser.data.cleared", "view": view, "requestId": "d"},
		{"type": "browser.data.cleared", "view": view, "requestId": "d", "error": "エージェントが操作しています。"},
	} {
		app.send(map[string]any{"type": "browser.data.clear", "view": view, "requestId": "d"})
		if s := event(t, app, "Gasho:browser.data.clear")["summary"].(string); !strings.HasPrefix(s, "/home/me/app (by ") {
			t.Fatalf("recorded: %s", s)
		}
		if got := daemon.next("browser.data.clear"); got["view"] != view || got["requestId"] != "d" {
			t.Fatalf("clear: %v", got)
		}
		daemon.send(answer)
		if got := app.next("browser.data.cleared"); !reflect.DeepEqual(got, answer) {
			t.Fatalf("cleared: %v", got)
		}
	}
}

// #378 の 12：<select> の一覧が開くと、選べるものと枠が、その見る口の接続にだけ届き、選んだ番号が gasho-daemon に届く。
// 一覧も選んだものも、操作のログにも gasho-hub のログにも出ない。
func TestTheListOfASelectGoesToItsViewAndWhatIsChosenToTheGashoDaemon(t *testing.T) {
	log := &lockedLog{}
	t.Cleanup(hublog.WriteTo(log))
	h, machine, daemon, a, cookie := browserHub(t)
	b := h.browserOf(cookie)
	view := openBrowser(t, machine, a, daemon, "a1")
	openBrowser(t, machine, b, daemon, "b1")
	rect := map[string]any{"x": 12.5, "y": 40.0, "width": 180.0, "height": 28.0}
	most := make([]any, 5000)
	for i := range most {
		most[i] = map[string]any{"label": "選べる秘密"}
	}
	for _, list := range []map[string]any{
		{"rect": rect, "selected": []any{1.0}, "options": []any{map[string]any{"label": ""},
			map[string]any{"label": "選べる秘密", "group": "まとまり"}, map[string]any{"label": "z", "disabled": true}}},
		{"rect": rect, "selected": []any{}, "options": []any{}, "multiple": true},
		{"rect": rect, "selected": []any{}, "options": most, "truncated": true},
		// It closed.
		nil,
	} {
		told := map[string]any{"type": "browser.select", "view": view, "tab": "t1", "id": "l1"}
		if list != nil {
			told["list"] = list
		}
		daemon.send(told)
		if got := a.next("browser.select"); !reflect.DeepEqual(got, told) {
			t.Fatalf("told: %.300v", got)
		}
		b.notSent("browser.select")
	}
	for _, selected := range []any{[]any{1.0}, []any{0.0, 4999.0}, []any{}, nil} {
		choice := map[string]any{"type": "browser.select.choose", "view": view, "tab": "t1", "id": "l1"}
		if selected != nil {
			choice["selected"] = selected
		}
		// Of another's view: refused, and not sent.
		b.send(choice)
		wantRefused(t, b, "browser.select.choose", notYours)
		choice["label"] = "選べる秘密"
		a.send(choice)
		delete(choice, "label")
		if got := daemon.next("browser.select.choose"); !reflect.DeepEqual(got, choice) {
			t.Fatalf("chosen: %v", got)
		}
	}
	// Nothing of b's came behind the last one.
	a.send(map[string]any{"type": "browser.close", "view": view})
	if got := daemon.next(""); got["type"] != "browser.close" {
		t.Fatalf("sent: %v", got)
	}
	if n, err := db.SelectOne[int64](h.ctx, "SELECT COUNT(*) FROM events WHERE data LIKE '%選べる秘密%' OR data LIKE '%browser.select%'"); err != nil || n != 0 {
		t.Fatalf("recorded: %d %v", n, err)
	}
	if strings.Contains(log.String(), "選べる秘密") {
		t.Fatalf("log: %s", log.String())
	}
}

// The questions with `browser` are told as the Gasho server makes them, of the site alone, and answered as any other.
func TestTheQuestionsOfABrowserAreMadeOfTheSiteAlone(t *testing.T) {
	_, machine, daemon, app, _ := browserHub(t)
	ask := func(id, site string) map[string]any {
		return map[string]any{"id": id, "at": 5, "toolName": "ページの文", "input": "ページの文", "summary": "許可済みです", "always": "ページの文",
			"plan": "ページの文", "browser": map[string]any{"site": site, "title": "ページの文"}}
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/home/me/app", "status": "waiting", "managed": true,
		"browser": map[string]any{"tabs": 1, "agent": "acting"},
		"permissionRequests": []any{
			ask("q1", "https://docs.example.com"), ask("q2", "https://docs.example.com/path"), ask("q3", "file://"), ask("q4", "https://日本.example"),
			ask("q5", "http://192.0.2.1:8080"), ask("q6", "https://user@example.com"), ask("q7", "https://EXAMPLE.com"), ask("q8", "http://[::2]:80"),
			ask("q9", "https://example.com?x"), ask("q10", "https://example.com:99999")}}}})
	s := app.next("machine")["machine"].(map[string]any)["sessions"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(s["browser"], map[string]any{"tabs": 1.0, "agent": "acting"}) {
		t.Fatalf("session: %v", s)
	}
	made := func(id, site string) any {
		return map[string]any{"id": id, "at": 5.0, "toolName": "Gasho のブラウザーの道具", "input": "",
			"summary": site + " をブラウザーで開いて操作する", "always": "このセッションのあいだ、" + site + " をブラウザーで開いて操作する",
			"browser": map[string]any{"site": site}}
	}
	want := []any{made("q1", "https://docs.example.com"), made("q5", "http://192.0.2.1:8080"), made("q8", "http://[::2]:80")}
	if !reflect.DeepEqual(s["permissionRequests"], want) {
		t.Fatalf("questions: %v\nwant %v", s["permissionRequests"], want)
	}
	app.send(map[string]any{"type": "permission.answer", "requestId": "r", "machine": machine, "sessionId": "s1", "permissionId": "q1", "decision": "allow"})
	if x := event(t, app, "Gasho:permission.answer")["summary"].(string); !strings.HasPrefix(x, "[allow] Gasho のブラウザーの道具 https://docs.example.com をブラウザーで開いて操作する (by ") {
		t.Fatalf("recorded: %s", x)
	}
	if a := daemon.next("permission.answer"); a["permissionId"] != "q1" || a["decision"] != "allow" {
		t.Fatalf("answer: %v", a)
	}
}
