// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// The messages of the HTML in the replies (docs/reply-html.md, 4rtofl/Gasho.Hub#427).

const (
	htmlTicket   = "k3v9x0q27mwd"
	htmlNotYours = "この HTML は、この画面で開いたものではありません。"
	htmlWrong    = "HTML への指定が正しくありません。"
	htmlWrongOne = "HTML の知らせの形が正しくありません。"
)

// htmlHub is a working server whose gasho-daemon shows the HTML of replies (and has browsers), with a session s1, and
// an app's connection to it.
func htmlHub(t *testing.T) (h *hubT, machine string, daemon, app *peer, cookie string) {
	t.Helper()
	h = start(t)
	machine, daemon, app, cookie = h.registered("1.120.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canBrowser": true, "canHtml": true})
	if m := app.next("machine")["machine"].(map[string]any); m["canHtml"] != true {
		t.Fatalf("canHtml: %v", m)
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/home/me/app", "status": "idle", "managed": true}}})
	app.next("machine")
	return h, machine, daemon, app, cookie
}

// but is m with the pairs of keys and values set; a value of leftOut takes the key away.
func but(m map[string]any, pairs ...any) map[string]any {
	m = maps.Clone(m)
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] == leftOut {
			delete(m, pairs[i].(string))
			continue
		}
		m[pairs[i].(string)] = pairs[i+1]
	}
	return m
}

const leftOut = "\x00left out"

func openHTMLMessage(machine, rid string) map[string]any {
	return map[string]any{"type": "html.open", "requestId": rid, "machine": machine, "sessionId": "s1", "ticket": htmlTicket,
		"layout": 1.0, "place": "card", "width": 700.0, "height": 400.0, "scale": 2.0, "theme": "dark",
		"range": map[string]any{"top": 0.0, "height": 400.0}}
}

// openHTML opens a view of the HTML of s1's reply from an app, through to the working server: its id.
func openHTML(t *testing.T, machine string, app, daemon *peer, rid string) string {
	t.Helper()
	app.send(openHTMLMessage(machine, rid))
	view, _ := daemon.next("html.open")["view"].(string)
	daemon.send(map[string]any{"type": "html.opened", "view": view})
	want := map[string]any{"type": "html.opened", "requestId": rid, "machine": machine, "view": view}
	if r := app.next("html.opened"); view == "" || !reflect.DeepEqual(r, want) {
		t.Fatalf("html.opened: %v", r)
	}
	return view
}

func htmlFrame(view string, seq int, letter string, size int) map[string]any {
	return map[string]any{"type": "html.frame", "view": view, "page": "p1", "layout": 1.0, "seq": float64(seq), "mime": "image/jpeg",
		"width": 1400.0, "height": 1200.0, "top": 1200.0, "cssWidth": 700.0, "cssHeight": 600.0, "data": strings.Repeat(letter, size)}
}

func htmlState(view string) map[string]any {
	return map[string]any{"type": "html.state", "view": view, "status": "ready", "path": "explainer-bundle/", "page": "p1", "pages": []any{
		map[string]any{"id": "p1", "title": "エンジニア", "file": "views/01-エンジニア.html", "height": 3000.5, "themed": true},
		map[string]any{"id": "p2", "title": "クイズ", "loading": true, "cut": true, "height": 20000.0,
			"error": map[string]any{"kind": "crashed", "text": "ページが落ちました。"}}}}
}

func htmlText(view, text string) map[string]any {
	return map[string]any{"type": "html.input", "view": view, "page": "p1", "input": map[string]any{"type": "text", "text": text}}
}

// #427 の 1：開くと gasho-daemon に届き、返った画面と高さが、開いた接続にだけ届く。
func TestTheHTMLOfAReplyGoesOnlyToTheAppThatOpenedIt(t *testing.T) {
	h, machine, daemon, a, cookie := htmlHub(t)
	b := h.browserOf(cookie)

	a.send(but(openHTMLMessage(machine, "a1"), "page", "p1", "extra", "not in the type"))
	o := daemon.next("html.open")
	view, _ := o["view"].(string)
	if want := but(openHTMLMessage(machine, "a1"), "page", "p1", "view", view, "requestId", leftOut, "machine", leftOut); view == "" || !reflect.DeepEqual(o, want) {
		t.Fatalf("html.open: %v\nwant %v", o, want)
	}
	daemon.send(map[string]any{"type": "html.opened", "view": view})
	if r := a.next("html.opened"); r["requestId"] != "a1" || r["view"] != view || r["error"] != nil {
		t.Fatalf("opened: %v", r)
	}

	// What gasho-daemon tells of it, the height with the rest: whole, and to no other.
	rect := map[string]any{"x": 1.0, "y": 1800.5, "width": 3.0, "height": 4.0}
	for _, m := range []map[string]any{
		htmlState(view),
		htmlFrame(view, 1, "A", 4),
		{"type": "html.focus", "view": view, "page": "p1", "editable": true, "rect": rect},
		{"type": "html.focus", "view": view, "page": "p1", "editable": false},
		{"type": "html.reveal", "view": view, "page": "p1", "rect": rect},
		{"type": "html.selection", "view": view, "requestId": "s", "page": "p1", "text": "選んだ文字", "truncated": true},
		{"type": "html.select", "view": view, "page": "p1", "id": "l", "list": map[string]any{"rect": rect, "options": []any{map[string]any{"label": "z"}}, "selected": []any{0.0}}},
		{"type": "html.select", "view": view, "page": "p1", "id": "l"},
		{"type": "html.source", "view": view, "requestId": "c", "page": "p1", "offset": 0.0, "size": 9.0, "text": "<p>\x01\u202e", "next": 7.0},
		{"type": "html.refused", "view": view, "message": "html.reload", "error": "このページはありません。"},
	} {
		daemon.send(m)
		if got := a.next(m["type"].(string)); !reflect.DeepEqual(got, m) {
			t.Errorf("told: %v\nwant %v", got, m)
		}
		b.notSent(m["type"].(string))
	}

	// What the app says of it goes to gasho-daemon, the fields of the type only.
	page := map[string]any{"view": view, "page": "p1"}
	seen := map[string]any{"top": 1200.5, "height": 600.0}
	for _, m := range []map[string]any{
		{"type": "html.show", "view": view, "shown": false},
		{"type": "html.show", "view": view, "shown": true, "range": seen},
		{"type": "html.layout", "view": view, "layout": 2.0, "place": "panel", "width": 560.0, "height": 815.0, "scale": 1.5},
		{"type": "html.layout", "view": view, "layout": 3.0, "place": "card", "width": 700.0, "height": 400.0, "scale": 2.0, "range": seen},
		but(page, "type", "html.page.select"),
		but(page, "type", "html.reload"),
		{"type": "html.theme", "view": view, "theme": "light"},
		but(page, "type", "html.input", "input", map[string]any{"type": "mouse", "action": "down", "x": 1.0, "y": 1300.0, "button": "left"}),
		but(page, "type", "html.input", "input", map[string]any{"type": "wheel", "x": 1.0, "y": 2.0, "dx": 0.0, "dy": -40.5}),
		but(page, "type", "html.input", "input", map[string]any{"type": "key", "action": "down", "key": "a", "code": "KeyA", "text": "a"}),
		but(page, "type", "html.input", "input", map[string]any{"type": "compose", "text": "にほん", "selectionStart": 3.0, "selectionEnd": 3.0}),
		htmlText(view, "日本"),
		{"type": "html.frame.ack", "view": view, "seq": 1.0},
		but(page, "type", "html.selection.get", "requestId", "s"),
		but(page, "type", "html.select.choose", "id", "l", "selected", []any{0.0}),
		but(page, "type", "html.select.choose", "id", "l"),
		but(page, "type", "html.source.get", "requestId", "c", "offset", 7.0),
	} {
		a.send(but(m, "extra", 1))
		if got := daemon.next("html.refused", m["type"].(string)); !reflect.DeepEqual(got, m) {
			t.Errorf("relayed: %v\nwant %v", got, m)
		}
	}
	a.notSent("html.refused")

	// It is over: nothing more of it comes.
	daemon.send(map[string]any{"type": "html.closed", "view": view, "reason": "idle", "error": "しばらく見えなかったので終えました。"})
	if x := a.next("html.closed"); x["view"] != view || x["reason"] != "idle" || x["error"] != "しばらく見えなかったので終えました。" {
		t.Fatalf("closed: %v", x)
	}
	other := openHTML(t, machine, a, daemon, "a2")
	daemon.send(htmlFrame(view, 2, "x", 4))
	daemon.send(htmlFrame(other, 1, "y", 4))
	if f := a.next("html.frame"); f["view"] != other {
		t.Fatalf("a frame after the end: %v", f)
	}
}

// #427 の 2：1 つの接続で HTML を 2 つ開くと、それぞれの画面と入力が混ざらずに届く。IntegratedBrowser とも混ざらない。
func TestTheHTMLsOfOneConnectionAreKeptApart(t *testing.T) {
	_, machine, daemon, app, _ := htmlHub(t)
	// The same ticket twice: two views.
	one, two := openHTML(t, machine, app, daemon, "1"), openHTML(t, machine, app, daemon, "2")
	browser := openBrowser(t, machine, app, daemon, "b")
	if one == two {
		t.Fatal("one id for two views")
	}
	for i := range 3 {
		for view, letter := range map[string]string{one: "a", two: "b"} {
			daemon.send(but(htmlFrame(view, i+1, letter, 4), "top", float64(i)))
			if f := app.next("html.frame"); f["view"] != view || f["data"] != strings.Repeat(letter, 4) || f["seq"] != float64(i+1) {
				t.Fatalf("%s: %v", letter, f)
			}
			app.send(htmlText(view, letter))
			if in := daemon.next("html.input"); in["view"] != view || in["input"].(map[string]any)["text"] != letter {
				t.Fatalf("%s: %v", letter, in)
			}
		}
	}
	// A view of one path is none of the other's.
	app.send(textInput(one, "x"))
	wantRefused(t, app, "browser.input", notYours)
	app.send(htmlText(browser, "x"))
	wantHTMLRefused(t, app, "html.input", htmlNotYours)
	daemon.send(frameOf(one, 9, "x", 4))
	daemon.send(htmlFrame(browser, 9, "x", 4))
	daemon.send(map[string]any{"type": "browser.closed", "view": one, "error": "x"})
	daemon.send(map[string]any{"type": "html.closed", "view": browser, "reason": "failed", "error": "x"})
	// One ends, the other goes on.
	app.send(map[string]any{"type": "html.close", "view": one})
	if c := daemon.next("html.close"); c["view"] != one {
		t.Fatalf("close: %v", c)
	}
	daemon.send(htmlFrame(two, 4, "b", 4))
	if m := app.next("browser.frame", "browser.closed", "html.closed", "html.frame"); m["view"] != two || m["type"] != "html.frame" {
		t.Fatalf("told: %v", m)
	}
	daemon.send(frameOf(browser, 1, "z", 4))
	if f := app.next("browser.frame"); f["view"] != browser {
		t.Fatalf("the browser's: %v", f)
	}
}

func wantHTMLRefused(t *testing.T, p *peer, message, e string) map[string]any {
	t.Helper()
	r := p.next("html.refused")
	if r["message"] != message || r["error"] != e {
		t.Fatalf("html.refused: %v, want %s %s", r, message, e)
	}
	return r
}

// #427 の 3：ほかの接続からの入力は、gasho-daemon に届かず断られる。
func TestTheHTMLOfAReplyTakesInputOnlyFromTheAppThatOpenedIt(t *testing.T) {
	h, machine, daemon, a, cookie := htmlHub(t)
	b := h.browserOf(cookie)
	view := openHTML(t, machine, a, daemon, "a1")
	b.send(htmlText(view, "not b's"))
	if r := wantHTMLRefused(t, b, "html.input", htmlNotYours); r["view"] != view {
		t.Fatalf("refused: %v", r)
	}
	b.send(map[string]any{"type": "html.source.get", "view": view, "requestId": "r", "page": "p1", "offset": 0})
	if r := wantHTMLRefused(t, b, "html.source.get", htmlNotYours); r["requestId"] != "r" {
		t.Fatalf("refused: %v", r)
	}
	// Closing and acks cross with an end: not answered, nor passed on.
	b.send(map[string]any{"type": "html.close", "view": view})
	b.send(map[string]any{"type": "html.frame.ack", "view": view, "seq": 1})
	b.notSent("html.refused")
	a.send(htmlText(view, "a's"))
	if in := daemon.next(""); in["type"] != "html.input" || in["input"].(map[string]any)["text"] != "a's" {
		t.Fatalf("the first gasho-daemon got: %v", in)
	}
}

// #427 の 4：canHtml を言わない gasho-daemon には送らず、更新が要ると分かる理由を返す。ほかの開けない理由も。
func TestTheHTMLOfAReplyIsNotOpenedWhereItCannotBe(t *testing.T) {
	h := start(t)
	machine, daemon, app, _ := h.registered("1.0.0")
	refused := func(msg map[string]any, reason, e string) {
		t.Helper()
		app.send(msg)
		want := map[string]any{"type": "html.opened", "requestId": msg["requestId"], "machine": msg["machine"], "reason": reason, "error": e}
		if r := app.next("html.opened"); !reflect.DeepEqual(r, want) {
			t.Fatalf("%v:\n%v", msg, r)
		}
	}
	// One with browsers is not one with this.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canBrowser": true, "canHtml": "yes"})
	if m := app.next("machine")["machine"].(map[string]any); m["canHtml"] != nil {
		t.Fatalf("not a boolean: %v", m)
	}
	refused(openHTMLMessage(machine, "old"), "unsupported", "この working server の gasho-daemon は古いため、返答の HTML を開けません。gasho-daemon を更新してください。")
	refused(openHTMLMessage("nowhere", "off"), "offline", "この working server はオフラインです。")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canHtml": true})
	app.next("machine")
	const size = "HTML の大きさの指定が正しくありません。"
	for _, c := range []struct {
		key   string
		value any
		error string
	}{
		{"sessionId", "", "セッションの指定が正しくありません。"},
		{"ticket", leftOut, "HTML の札の指定が正しくありません。"},
		{"ticket", "k3v9x0q27mw", "HTML の札の指定が正しくありません。"},
		{"ticket", "K3v9x0q27mwd", "HTML の札の指定が正しくありません。"},
		{"ticket", "../../../etc", "HTML の札の指定が正しくありません。"},
		{"width", 99, size},
		{"height", 4097, size},
		{"scale", 0.5, size},
		{"range", map[string]any{"top": -1, "height": 10}, size},
		{"range", map[string]any{"top": 0, "height": 5000}, size},
		{"layout", 0, htmlWrong},
		{"place", "window", htmlWrong},
		{"theme", leftOut, htmlWrong},
		{"page", 1, htmlWrong},
	} {
		refused(but(openHTMLMessage(machine, "x"), c.key, c.value), "invalid", c.error)
	}
	daemon.notSentTo(app, "html.open")

	// gasho-daemon's own; one that is not its to give, or not known, is told as failed.
	for told, want := range map[string]string{"noSession": "noSession", "noTicket": "noTicket", "gone": "gone", "tooLarge": "tooLarge",
		"missing": "missing", "limit": "limit", "failed": "failed", "unsupported": "failed", "later": "failed"} {
		app.send(openHTMLMessage(machine, told))
		view := daemon.next("html.open")["view"]
		daemon.send(map[string]any{"type": "html.opened", "view": view, "error": "開け\nません。", "reason": told})
		if r := app.next("html.opened"); r["requestId"] != told || r["reason"] != want || r["error"] != "開け ません。" || r["view"] != nil {
			t.Fatalf("%s: %v", told, r)
		}
		view = openHTML(t, machine, app, daemon, told)
		daemon.send(map[string]any{"type": "html.closed", "view": view, "reason": told})
		if x := app.next("html.closed"); x["view"] != view || x["reason"] != want || x["error"] != "HTML の表示が終わりました。" {
			t.Fatalf("%s: %v", told, x)
		}
	}
	for range 16 {
		openHTML(t, machine, app, daemon, "many")
	}
	refused(openHTMLMessage(machine, "17"), "limit", "1 つの画面で開いておける HTML は 16 までです。")
}

// #427 の 5：通信を止めたと知らせると、件数と宛先が届く。上限を超えた分は、件数だけが届く。ページが決める文字は、
// 1 行で見せられる形に直る。
func TestWhatThePageWasKeptFromIsToldUpToItsLimits(t *testing.T) {
	h, machine, daemon, a, cookie := htmlHub(t)
	b := h.browserOf(cookie)
	view := openHTML(t, machine, a, daemon, "a1")
	told := func(count int, targets ...any) map[string]any {
		return map[string]any{"type": "html.blocked", "view": view, "page": "p1", "count": float64(count), "targets": append([]any{}, targets...)}
	}
	target := func(kind, url string) any { return map[string]any{"kind": kind, "url": url} }

	few := told(2, target("load", "https://cdn.example.com/chart.js?v=1"), target("connect", "stun:example.com:3478"))
	daemon.send(few)
	if got := a.next("html.blocked"); !reflect.DeepEqual(got, few) {
		t.Fatalf("told: %v", got)
	}
	b.notSent("html.blocked")

	many := make([]any, 60)
	for i := range many {
		many[i] = target("load", fmt.Sprintf("https://example.com/%d", i))
	}
	daemon.send(told(1234, many...))
	if got := a.next("html.blocked"); !reflect.DeepEqual(got, told(1234, many[:50]...)) {
		t.Fatalf("over the limit: %v", got)
	}

	// An address a page made: on one line, in its own order, and not too long.
	daemon.send(told(3, target("load", "https://example.com/\u202egpj.exe\u2066\n\x00\u2028\u0085x"), target("later", "https://example.com/"+strings.Repeat("😀", 600)),
		map[string]any{"kind": "form", "url": "https://example.com/", "extra": 1}))
	got := a.next("html.blocked")["targets"].([]any)
	if !reflect.DeepEqual(got[0], target("load", "https://example.com/gpj.exe    x")) || !reflect.DeepEqual(got[2], target("form", "https://example.com/")) {
		t.Fatalf("made plain: %q", got)
	}
	// 999 characters at most before the mark: the one that would be cut in two is left out.
	if long := got[1].(map[string]any); long["kind"] != "later" || long["url"] != "https://example.com/"+strings.Repeat("😀", 489)+"…" {
		t.Fatalf("cut: %v", long)
	}

	// Read again: none.
	daemon.send(told(0))
	if got := a.next("html.blocked"); !reflect.DeepEqual(got, told(0)) {
		t.Fatalf("none: %v", got)
	}

	// The names in the state are a page's too.
	state := htmlState(view)
	state["path"] = "docs/\u202elmth.html"
	first := state["pages"].([]any)[0].(map[string]any)
	first["title"], first["file"], first["extra"] = strings.Repeat("題", 400), "a\tb.html", 1
	daemon.send(state)
	got2 := a.next("html.state")
	first = got2["pages"].([]any)[0].(map[string]any)
	if got2["path"] != "docs/lmth.html" || first["title"] != strings.Repeat("題", 299)+"…" || first["file"] != "a b.html" || first["extra"] != nil {
		t.Fatalf("state: %v", got2)
	}
}

// #427 の 6：画面が書き残っているあいだも、会話が画面を待たずに届き、古い画面は捨てられて、見る口ごとに最後の 1 枚が届く。
func TestTheFramesOfHTMLHoldUpNoConversationAndTheLastIsKept(t *testing.T) {
	h, machine, daemon, slow, cookie := htmlHub(t)
	views := []string{openHTML(t, machine, slow, daemon, "1"), openHTML(t, machine, slow, daemon, "2")}
	ended := openHTML(t, machine, slow, daemon, "3")
	fast := h.browserOf(cookie)
	// The slow app reads nothing while its frames come.
	const frames = 15
	var slowest time.Duration
	for i := range frames {
		for _, view := range append(views, ended) {
			daemon.send(htmlFrame(view, i+1, "z", 1<<20))
		}
		began := time.Now()
		daemon.send(map[string]any{"type": "transcript.append", "sessionId": "s1", "entries": []any{}})
		fast.next("transcript.append")
		slowest = max(slowest, time.Since(began))
	}
	t.Logf("the slowest: %v", slowest)
	// writeWait for each message would take over a second each round.
	if slowest > time.Second {
		t.Fatalf("the relay was held up %v", slowest)
	}
	daemon.send(map[string]any{"type": "html.closed", "view": ended, "reason": "failed", "error": "終わりました。"})
	daemon.send(map[string]any{"type": "transcript.append", "sessionId": "last", "entries": []any{}})
	fast.next("transcript.append")

	// Once it reads: the whole conversation before the frames that waited, and the last frame of each view.
	last, seen, talked := map[any]float64{}, 0, false
	for last[views[0]] != frames || last[views[1]] != frames {
		m := slow.nextWithin(20*time.Second, "html.frame", "transcript.append")
		if m["type"] == "transcript.append" {
			talked = talked || m["sessionId"] == "last"
			continue
		}
		seq := m["seq"].(float64)
		if seq <= last[m["view"]] || len(m["data"].(string)) != 1<<20 || seq == frames && !talked {
			t.Fatalf("frame %v after %v (the conversation came: %v)", seq, last[m["view"]], talked)
		}
		last[m["view"]], seen = seq, seen+1
	}
	t.Logf("%d of %d frames reached the slow app", seen, 3*frames)
	if last[ended] == frames || seen > 3*frames/2 {
		t.Fatalf("%d frames, %v", seen, last)
	}
	slow.notSent("html.frame")
}

// #427 の 7：アプリの接続が切れると、見る口ごとに gasho-daemon に伝わる。gasho-daemon が切れると、アプリに理由が届く。
func TestTheHTMLOfAReplyEndsWithEitherConnection(t *testing.T) {
	h, machine, daemon, a, cookie := htmlHub(t)
	b := h.browserOf(cookie)
	mine := openHTML(t, machine, a, daemon, "a1")
	theirs := map[any]bool{openHTML(t, machine, b, daemon, "b1"): true, openHTML(t, machine, b, daemon, "b2"): true}
	b.c.Close(websocket.StatusNormalClosure, "")
	for len(theirs) > 0 {
		c := daemon.next("html.close")
		if !theirs[c["view"]] {
			t.Fatalf("closed: %v", c)
		}
		delete(theirs, c["view"])
	}
	const gone = "working server との接続が切れました。"
	a.send(openHTMLMessage(machine, "a2"))
	daemon.next("html.open")
	daemon.c.Close(websocket.StatusNormalClosure, "")
	want := map[string]map[string]any{
		"html.closed": {"type": "html.closed", "view": mine, "reason": "offline", "error": gone},
		"html.opened": {"type": "html.opened", "requestId": "a2", "machine": machine, "reason": "offline", "error": gone},
	}
	for range 2 {
		m := a.next("html.closed", "html.opened")
		if !reflect.DeepEqual(m, want[m["type"].(string)]) {
			t.Fatalf("gone: %v", m)
		}
		delete(want, m["type"].(string))
	}
	a.send(htmlText(mine, "late"))
	wantHTMLRefused(t, a, "html.input", htmlNotYours)
}

// The views end as their gasho-daemon connects again in place of its connection, and as the working server is revoked.
func TestTheHTMLOfAReplyEndsAsItsGashoDaemonConnectsAgainOrIsRevoked(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "Mac"}, nil)
	app, machine := h.browserOf(strings.Split(headers.Get("Set-Cookie"), ";")[0]), m["deviceId"].(string)
	connect := func() *peer {
		t.Helper()
		d, err := h.dial("/ws/daemon", nil)
		if err != nil {
			t.Fatal(err)
		}
		d.send(map[string]any{"type": "hello", "machineId": machine, "token": m["token"], "daemonVersion": "1.120.0"})
		d.next("welcome")
		d.send(map[string]any{"type": "capabilities", "canHtml": true})
		app.send(map[string]any{"type": "ping"})
		app.next("pong")
		return d
	}
	ended := func(view, e string) {
		t.Helper()
		if x := app.next("html.closed"); x["view"] != view || x["reason"] != "offline" || x["error"] != e {
			t.Fatalf("closed: %v", x)
		}
	}
	first := connect()
	for app.next("machine")["machine"].(map[string]any)["canHtml"] != true {
	}
	view := openHTML(t, machine, app, first, "a1")
	second := connect()
	ended(view, "working server との接続が切れました。")
	view = openHTML(t, machine, app, second, "a2")
	h.hub.DeviceRevoked(machine)
	ended(view, "working server の登録が外されました。")
}

// #427 の 8：html の無い session.launch は今と同じ形で届く。あるときは、受けられる gasho-daemon にだけそのまま届く。
func TestTheHTMLToolsOfALaunchAreAskedForOnlyWhereTheyCanBe(t *testing.T) {
	h := start(t)
	machine, daemon, app, _ := h.registered("1.120.0")
	launch := func(rid string, extra ...any) {
		app.send(but(map[string]any{"type": "session.launch", "requestId": rid, "machine": machine, "cwd": "/home/me"}, extra...))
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
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canHtml": true})
	if m := app.next("machine")["machine"].(map[string]any); m["canHtml"] != true || m["canLaunchHtml"] != nil {
		t.Fatalf("machine: %v", m)
	}
	plain()
	launch("old", "html", true)
	refused("この working server の gasho-daemon は古いため、返答の HTML の道具を渡せません。gasho-daemon を更新してください。")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canHtml": true, "canLaunchHtml": true})
	if m := app.next("machine")["machine"].(map[string]any); m["canLaunchHtml"] != true {
		t.Fatalf("machine: %v", m)
	}
	plain()
	launch("wrong", "html", "yes")
	refused("返答の HTML の道具の指定が正しくありません。")
	launch("new", "html", true)
	if got := daemon.next("session.launch"); got["html"] != true {
		t.Fatalf("launch: %v", got)
	}
}

// #427 の 9：打った文字・ソース・止めた宛先の ? から後ろは、操作のログにも gasho-hub のログにも出ない。
func TestNothingOfTheHTMLOfAReplyIsRecorded(t *testing.T) {
	log := &lockedLog{}
	t.Cleanup(hublog.WriteTo(log))
	h, machine, daemon, app, _ := htmlHub(t)
	view := openHTML(t, machine, app, daemon, "a1")
	page := map[string]any{"view": view, "page": "p1"}
	app.send(htmlText(view, "hunter2"))
	app.send(but(page, "type", "html.input", "input", map[string]any{"type": "key", "action": "down", "key": "hunter2", "code": "KeyH", "text": "hunter2"}))
	app.send(but(page, "type", "html.input", "input", "hunter2"))
	wantHTMLRefused(t, app, "html.input", htmlWrong)
	app.send(but(page, "type", "html.source.get", "requestId", "c", "offset", 0))
	for _, m := range []map[string]any{
		but(page, "type", "html.source", "requestId", "c", "offset", 0, "size", 7, "text", "hunter2"),
		but(page, "type", "html.source", "requestId", "c", "offset", "hunter2", "size", 7, "text", "hunter2"),
		but(page, "type", "html.selection", "requestId", "s", "text", "hunter2"),
		but(page, "type", "html.blocked", "count", 1, "targets", []any{map[string]any{"kind": "connect", "url": "https://example.com/?token=hunter2"}}),
		but(page, "type", "html.blocked", "count", 1, "targets", "https://example.com/?token=hunter2"),
		but(htmlState(view), "path", "hunter2"),
		but(page, "type", "html.closed", "reason", "failed", "error", "hunter2"),
	} {
		daemon.send(m)
	}
	app.next("html.closed")
	view = openHTML(t, machine, app, daemon, "a2")
	app.send(map[string]any{"type": "html.close", "view": view})
	daemon.next("html.close")
	app.notSent("event")
	if n, err := db.SelectOne[int64](h.ctx, "SELECT COUNT(*) FROM events WHERE data LIKE '%hunter2%' OR data LIKE '%html.%'"); err != nil || n != 0 {
		t.Fatalf("recorded: %d %v", n, err)
	}
	if strings.Contains(log.String(), "hunter2") {
		t.Fatalf("log: %s", log.String())
	}
}

// #427 の 10：大きすぎるメッセージ・形の違うメッセージは、接続を落とさずに断る。
func TestWrongMessagesOfTheHTMLOfAReplyAreRefusedAndTheConnectionsGoOn(t *testing.T) {
	_, machine, daemon, app, _ := htmlHub(t)
	app.send(openHTMLMessage(machine, "a1"))
	view := daemon.next("html.open")["view"].(string)
	app.send(htmlText(view, "early"))
	wantHTMLRefused(t, app, "html.input", "HTML は、まだ開いていません。")
	daemon.send(map[string]any{"type": "html.opened", "view": view})
	app.next("html.opened")

	layout := map[string]any{"type": "html.layout", "layout": 2, "place": "card", "width": 700, "height": 400, "scale": 1}
	page := map[string]any{"page": "p1"}
	for _, m := range []map[string]any{
		but(page, "type", "html.input"),
		but(page, "type", "html.input", "input", map[string]any{"type": "script", "text": "x"}),
		but(page, "type", "html.input", "input", map[string]any{"type": "mouse", "action": "down", "x": 1, "y": 1}),
		but(page, "type", "html.input", "input", map[string]any{"type": "mouse", "action": "move", "x": 1, "y": 1e9}),
		but(page, "type", "html.input", "input", map[string]any{"type": "text", "text": strings.Repeat("あ", 30_000)}),
		{"type": "html.input", "input": map[string]any{"type": "text", "text": "x"}},
		{"type": "html.show"},
		{"type": "html.show", "shown": true, "range": map[string]any{"top": 0}},
		{"type": "html.show", "shown": true, "range": map[string]any{"top": 0, "height": 0}},
		{"type": "html.show", "shown": true, "range": map[string]any{"top": 100_001, "height": 10}},
		{"type": "html.show", "shown": true, "range": 400},
		but(layout, "layout", leftOut),
		but(layout, "layout", 1.5),
		but(layout, "place", "tab"),
		but(layout, "width", 700.5),
		but(layout, "height", 9000),
		but(layout, "scale", 5),
		{"type": "html.page.select"},
		{"type": "html.reload", "page": strings.Repeat("p", 101)},
		{"type": "html.theme", "theme": "sepia"},
		but(page, "type", "html.selection.get"),
		but(page, "type", "html.select.choose", "id", "l", "selected", []any{5000}),
		but(page, "type", "html.source.get", "requestId", "c"),
		but(page, "type", "html.source.get", "requestId", "c", "offset", -1),
	} {
		app.send(but(m, "view", view))
		wantHTMLRefused(t, app, m["type"].(string), htmlWrong)
	}
	// Without a requestId, there is nothing to answer.
	app.send(but(openHTMLMessage(machine, "x"), "requestId", leftOut))
	app.notSent("html.opened")

	daemon.send(htmlFrame(view, 7, "z", 4<<20+1))
	if r := wantHTMLRefused(t, daemon, "html.frame", "画面が大きすぎます。"); r["seq"] != 7.0 || r["view"] != view {
		t.Fatalf("too large: %v", r)
	}
	for key, value := range map[string]any{"mime": "text/html", "page": 1, "layout": 0, "width": 0, "height": "1", "top": -1, "cssWidth": 0,
		"cssHeight": nil, "seq": "x", "data": 5} {
		daemon.send(but(htmlFrame(view, 8, "z", 4), key, value))
		wantHTMLRefused(t, daemon, "html.frame", "画面の形が正しくありません。")
	}
	state := htmlState(view)
	source := but(page, "type", "html.source", "requestId", "c", "offset", 0, "size", 300_000, "text", "x")
	one := func(pairs ...any) []any { return []any{but(map[string]any{"id": "p1", "title": "x"}, pairs...)} }
	for _, m := range []map[string]any{
		but(state, "status", "missing"),
		but(state, "path", leftOut),
		but(state, "page", leftOut),
		but(state, "pages", []any{}),
		but(state, "pages", make([]int, 51)),
		but(state, "pages", one("id", leftOut)),
		but(state, "pages", one("title", 1)),
		but(state, "pages", one("height", 20_001)),
		but(state, "pages", one("error", "x")),
		but(page, "type", "html.blocked", "count", -1, "targets", []any{}),
		but(page, "type", "html.blocked", "count", 10_001, "targets", []any{}),
		but(page, "type", "html.blocked", "count", 1),
		but(page, "type", "html.blocked", "count", 1, "targets", []any{map[string]any{"kind": "load"}}),
		but(page, "type", "html.focus"),
		but(page, "type", "html.reveal"),
		but(page, "type", "html.selection", "requestId", "s"),
		but(page, "type", "html.select", "id", "l", "list", map[string]any{"options": []any{}}),
		but(source, "text", strings.Repeat("x", 256<<10+1)),
		but(source, "size", leftOut),
		but(source, "next", "x"),
		but(page, "type", "html.selection", "requestId", "s", "text", strings.Repeat("x", 2<<20)),
	} {
		daemon.send(but(m, "view", view))
		wantHTMLRefused(t, daemon, m["type"].(string), htmlWrongOne)
	}

	// Both go on, to the limits.
	daemon.send(htmlFrame(view, 9, "z", 4<<20))
	if f := app.next("html.frame"); f["seq"] != 9.0 {
		t.Fatalf("frame: %v", f["seq"])
	}
	whole := but(source, "view", view, "text", strings.Repeat("\x01", 256<<10))
	daemon.send(whole)
	want, _ := json.Marshal(whole)
	if got, _ := json.Marshal(app.next("html.source")); string(got) != string(want) {
		t.Fatalf("source: %d bytes, want %d", len(got), len(want))
	}
	app.send(htmlText(view, "まだ使える"))
	if m := daemon.next("html.input"); m["input"].(map[string]any)["text"] != "まだ使える" {
		t.Fatalf("input: %v", m)
	}
}
