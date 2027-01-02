// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The IntegratedBrowser (4rtofl/Gasho.Epic#1554, Gasho.Hub#378): gasho-daemon runs a headless Chromium for a session,
// and an app opens a view of it; the relay passes what the app does to gasho-daemon, and the frames and the state of
// the browser to the app that opened the view, and to no other. The messages are in docs/browser.md.
//
// Each open is a view of its own, with an id of the relay's. A frame is relayed as it came, its image never decoded,
// and is neither waited for as it is written (flush) nor queued behind another: a connection holds the last frame of
// each view only, and writes it once it has nothing else to write (conn.pushFrame).
//
// What is typed, selected or shown is kept nowhere, and an address only without its user, query and fragment.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	// maxBrowsersPerPage is the views one app's connection may have open.
	maxBrowsersPerPage = 8
	// maxFrameData is the image of a frame, in characters of base64; maxFrameMarks its marks, in bytes of JSON.
	maxFrameData  = 4 << 20
	maxFrameMarks = 64 << 10
	maxFrameSide  = 16384
	// maxBrowserMessage is any other message of a gasho-daemon's about a view, in bytes.
	maxBrowserMessage = 1 << 20
	maxBrowserURL     = 8192
	maxBrowserText    = 64 << 10
	maxMarks          = 100
	// maxSelectOptions is the options of a <select>'s list; one is told by its place among them.
	maxSelectOptions = 5000
	// The size of a view, in CSS px, and its scale.
	minViewSide, maxViewSide   = 100, 4096
	minViewScale, maxViewScale = 1, 4
	// maxCoordinate is how far from the viewport's corner a coordinate may be, in CSS px.
	maxCoordinate = 100_000

	browserTooOld      = "この working server の gasho-daemon は古いため、ブラウザーを開けません。gasho-daemon を更新してください。"
	browserGone        = "working server との接続が切れました。"
	browserRevoked     = "working server の登録が外されました。"
	browserNotYours    = "このブラウザーは、この画面で開いたものではありません。"
	browserNotOpen     = "ブラウザーは、まだ開いていません。"
	browserWrong       = "ブラウザーへの指定が正しくありません。"
	browserWrongURL    = "開けるのは、http か https のアドレスだけです。"
	browserWrongSize   = "ブラウザーの大きさの指定が正しくありません。"
	browserWrongEvent  = "ブラウザーの知らせの形が正しくありません。"
	browserWrongFrame  = "画面の形が正しくありません。"
	browserLargeFrame  = "画面が大きすぎます。"
	browserOpenFailed  = "ブラウザーを開けませんでした。"
	browserEnded       = "ブラウザーが終わりました。"
	browserToolsTooOld = "ブラウザーの道具を渡せません。gasho-daemon を更新してください。"

	// browserTool is the tool's name in the questions with `browser`.
	browserTool = "Gasho のブラウザーの道具"
)

// browserView is a view of a session's browser an app opened.
type browserView struct {
	id        string
	client    *conn
	requestID string
	machine   string
	sessionID string
	// opened: gasho-daemon said it is open (browser.opened), and the app was told.
	opened bool
}

// ---- the shape of the messages ----

// browserField is a field of a message: read gives it as it is passed on (the parts it knows), or false when it is
// not right.
type browserField struct {
	name     string
	optional bool
	read     func(v any) (any, bool)
}

// is makes a read of what a value must be, passed on as it is.
func is(right func(v any) bool) func(any) (any, bool) {
	return func(v any) (any, bool) { return v, right(v) }
}

func need(name string, read func(any) (any, bool)) browserField {
	return browserField{name, false, read}
}
func may(name string, read func(any) (any, bool)) browserField { return browserField{name, true, read} }

// browserFieldsOf is the fields of msg, those not in the list left out; the first that is not right is told instead.
func browserFieldsOf(msg any, fields []browserField) (map[string]any, string) {
	out := make(map[string]any, len(fields)+1)
	for _, f := range fields {
		v := get(msg, f.name)
		if !defined(v) && f.optional {
			continue
		}
		v, ok := f.read(v)
		if !ok {
			return nil, f.name
		}
		out[f.name] = v
	}
	return out, ""
}

// text is a string of min to max characters.
func text(min, max int) func(any) (any, bool) {
	return is(func(v any) bool {
		s, ok := str(v)
		return ok && len(s) >= min && jsLen(s) <= max
	})
}

// whole is an integer from min to max.
func whole(min, max int64) func(any) (any, bool) {
	return is(func(v any) bool {
		n, ok := safeInteger(v)
		return ok && n >= min && n <= max
	})
}

// between is a number from min to max.
func between(min, max float64) func(any) (any, bool) {
	return is(func(v any) bool {
		n, ok := finite(v)
		return ok && n >= min && n <= max
	})
}

func among(list ...string) func(any) (any, bool) {
	return is(func(v any) bool { return oneOf(v, list) })
}

// listOf is an array of min to max values that are each right.
func listOf(min, max int, read func(any) (any, bool)) func(any) (any, bool) {
	return func(v any) (any, bool) {
		list, ok := array(v)
		if !ok || len(list) < min || len(list) > max {
			return nil, false
		}
		out := make([]any, len(list))
		for i, x := range list {
			if out[i], ok = read(x); !ok {
				return nil, false
			}
		}
		return out, true
	}
}

var (
	browserID       = text(1, 100)
	browserFlag     = is(isBool)
	browserURL      = is(isBrowserURL)
	coordinate      = between(-maxCoordinate, maxCoordinate)
	viewSide        = whole(minViewSide, maxViewSide)
	viewScale       = between(minViewScale, maxViewScale)
	browserSelector = listOf(1, 8, text(1, 1000))
	anyArray        = is(func(v any) bool { _, ok := array(v); return ok })
	anyObject       = is(isObject)
	anyText         = is(func(v any) bool { _, ok := str(v); return ok })
	anyNumber       = is(func(v any) bool { _, ok := finite(v); return ok })

	modifiers = listOf(0, 4, among("alt", "ctrl", "meta", "shift"))

	browserMark = func(v any) (any, bool) {
		out, wrong := browserFieldsOf(v, []browserField{need("id", browserID), need("url", browserURL), need("selector", browserSelector)})
		return out, wrong == ""
	}
)

// browserSelectList is the list of a <select>, which the app draws; its options are not looked into.
func browserSelectList(v any) (any, bool) {
	out, wrong := browserFieldsOf(v, []browserField{need("rect", anyObject), need("options", anyArray), need("selected", anyArray),
		may("multiple", browserFlag), may("truncated", browserFlag)})
	return out, wrong == ""
}

// browserCommands are the messages of an app about a view it opened, with their fields besides the view.
var browserCommands = map[string][]browserField{
	"browser.close":          {},
	"browser.show":           {need("shown", browserFlag)},
	"browser.resize":         {need("width", viewSide), need("height", viewSide), need("scale", viewScale)},
	"browser.tab.add":        {may("url", browserURL)},
	"browser.tab.close":      {need("tab", browserID)},
	"browser.tab.select":     {need("tab", browserID)},
	"browser.navigate":       {need("tab", browserID), need("url", browserURL)},
	"browser.history":        {need("tab", browserID), need("action", among("back", "forward", "reload", "stop"))},
	"browser.input":          {need("tab", browserID), need("input", browserInput)},
	"browser.frame.ack":      {need("seq", whole(0, 1<<53-1))},
	"browser.element.get":    {need("requestId", browserID), need("tab", browserID), need("x", coordinate), need("y", coordinate)},
	"browser.element.reveal": {need("tab", browserID), need("selector", browserSelector)},
	"browser.marks.set":      {need("tab", browserID), need("marks", listOf(0, maxMarks, browserMark))},
	"browser.console.get":    {need("requestId", browserID), need("tab", browserID)},
	"browser.selection.get":  {need("requestId", browserID), need("tab", browserID)},
	"browser.select.choose":  {need("tab", browserID), need("id", browserID), may("selected", listOf(0, maxSelectOptions, whole(0, maxSelectOptions-1)))},
	"browser.ports.get":      {need("requestId", browserID)},
	"browser.data.clear":     {need("requestId", browserID)},
	"browser.control":        {need("to", among("user", "agent"))},
	"browser.install":        {},
}

// browserInputs are the inputs (browser.input's `input`), with their fields besides the type.
var browserInputs = map[string][]browserField{
	"mouse": {need("action", among("move", "down", "up", "leave")), need("x", coordinate), need("y", coordinate),
		may("button", among(mouseButtons...)), may("clicks", whole(1, 3)), may("modifiers", modifiers)},
	"wheel": {need("x", coordinate), need("y", coordinate), need("dx", coordinate), need("dy", coordinate), may("modifiers", modifiers)},
	"key": {need("action", among("down", "up")), need("key", text(1, 50)), need("code", text(1, 50)), may("text", text(1, 20)),
		may("repeat", browserFlag), may("modifiers", modifiers)},
	"text":    {need("text", is(func(v any) bool { s, ok := str(v); return ok && s != "" && len(s) <= maxBrowserText }))},
	"compose": {need("text", is(func(v any) bool { s, ok := str(v); return ok && len(s) <= maxBrowserText })), need("selectionStart", whole(0, maxBrowserText)), need("selectionEnd", whole(0, maxBrowserText))},
}

func browserInput(v any) (any, bool) {
	kind := strOr(get(v, "type"))
	fields, known := browserInputs[kind]
	if !known {
		return nil, false
	}
	out, wrong := browserFieldsOf(v, fields)
	if wrong != "" {
		return nil, false
	}
	switch kind {
	case "mouse":
		if pressed := out["action"] == "down" || out["action"] == "up"; pressed && out["button"] == nil {
			return nil, false
		}
	case "key":
		if out["action"] == "up" && out["text"] != nil {
			return nil, false
		}
	case "compose":
		from, _ := safeInteger(out["selectionStart"])
		to, _ := safeInteger(out["selectionEnd"])
		if from > to || to > int64(jsLen(strOr(out["text"]))) {
			return nil, false
		}
	}
	out["type"] = kind
	return out, true
}

// browserEvents are what a gasho-daemon tells of a view, besides its frames (browserFrame), its opening and its end,
// with their fields besides the view. What is in them is not looked into: only the app reads it.
var browserEvents = map[string][]browserField{
	"browser.state": {need("status", among("starting", "ready", "missing", "installing", "failed")), need("tabs", anyArray),
		may("tab", browserID), may("agent", anyObject), may("install", anyObject), may("error", anyText)},
	"browser.element":      {need("requestId", browserID), need("tab", browserID), may("element", anyObject), may("error", anyText)},
	"browser.console":      {need("requestId", browserID), need("tab", browserID), need("entries", anyArray), may("error", anyText)},
	"browser.selection":    {need("requestId", browserID), need("tab", browserID), need("text", anyText), may("truncated", browserFlag), may("error", anyText)},
	"browser.ports":        {need("requestId", browserID), need("ports", anyArray), may("error", anyText)},
	"browser.data.cleared": {need("requestId", browserID), may("error", anyText)},
	"browser.cursor": {need("tab", browserID), need("action", text(1, 50)), need("inMs", anyNumber), may("x", anyNumber),
		may("y", anyNumber), may("name", anyText)},
	"browser.select":  {need("tab", browserID), need("id", browserID), may("list", browserSelectList)},
	"browser.focus":   {need("tab", browserID), need("editable", browserFlag), may("rect", anyObject)},
	"browser.refused": {need("message", text(1, 100)), may("requestId", browserID), may("seq", anyNumber), need("error", anyText)},
}

// browserAuthority is the authority of an address (what is between "//" and its path) and where it ends; false when
// it is not of http or https.
func browserAuthority(url string) (string, int, bool) {
	at := 0
	for _, scheme := range []string{"https://", "http://"} {
		if len(url) >= len(scheme) && strings.EqualFold(url[:len(scheme)], scheme) {
			at = len(scheme)
		}
	}
	if at == 0 {
		return "", 0, false
	}
	end := len(url)
	if i := strings.IndexAny(url[at:], `/?#\`); i >= 0 {
		end = at + i
	}
	return url[at:end], end, true
}

// isBrowserURL is an address the browser may be asked to open: http or https, with a host. gasho-daemon checks where
// it leads.
func isBrowserURL(v any) bool {
	s, ok := str(v)
	if !ok || jsLen(s) > maxBrowserURL || hasSpace(s) || hasControl(s) {
		return false
	}
	authority, _, ok := browserAuthority(s)
	host := authority[strings.LastIndexByte(authority, '@')+1:]
	return ok && host != "" && host[0] != ':'
}

// addressOf is an address for the operations log: without its user and password, its query and its fragment.
func addressOf(url string) string {
	authority, end, ok := browserAuthority(url)
	if !ok {
		return ""
	}
	path := url[end:]
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	scheme, _, _ := strings.Cut(url, "://")
	return jsSlice(strings.ToLower(scheme)+"://"+authority[strings.LastIndexByte(authority, '@')+1:]+path, 300)
}

// ---- apps ----

// onBrowserClientMessage is a browser.* message of an app.
func (h *Hub) onBrowserClientMessage(c *conn, t string, msg map[string]any) error {
	if t == "browser.open" {
		h.browserOpen(c, msg)
		return nil
	}
	fields, known := browserCommands[t]
	if !known {
		return nil
	}
	refuse := func(e string) error {
		h.refuseBrowser(c, msg, t, e)
		return nil
	}
	id, _ := str(get(msg, "view"))
	view := h.views[id]
	// Closing a view and saying its frames came may cross with its end: nothing to tell then.
	quiet := t == "browser.close" || t == "browser.frame.ack"
	if view == nil || view.client != c {
		if quiet {
			return nil
		}
		return refuse(browserNotYours)
	}
	if !view.opened && t != "browser.close" {
		if quiet {
			return nil
		}
		return refuse(browserNotOpen)
	}
	out, wrong := browserFieldsOf(msg, fields)
	switch wrong {
	case "":
	case "url":
		return refuse(browserWrongURL)
	default:
		return refuse(browserWrong)
	}
	out["type"], out["view"] = t, id
	switch t {
	case "browser.close":
		h.forgetView(view)
		h.browserAudit(view, t, "")
	case "browser.control":
		h.browserAudit(view, t, "["+strOr(out["to"])+"]")
	case "browser.install", "browser.data.clear":
		h.browserAudit(view, t, "")
	}
	h.send(h.daemons[view.machine], out)
	return nil
}

// refuseBrowser tells a connection that its message (of type t) about a view was refused; the view goes on.
func (h *Hub) refuseBrowser(c *conn, msg any, t, e string) {
	h.send(c, refusedMessage(msg, "browser.refused", t, e))
}

// refusedMessage is a message of the type kind that says msg (of type t) was refused.
func refusedMessage(msg any, kind, t, e string) map[string]any {
	said := func(key string) any {
		if v, ok := browserID(get(msg, key)); ok {
			return v
		}
		return undefined
	}
	return obj("type", kind, "view", said("view"), "message", t, "requestId", said("requestId"), "error", e)
}

func (h *Hub) browserOpen(c *conn, msg map[string]any) {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return
	}
	machine, _ := str(get(msg, "machine"))
	refuse := func(reason, e string) { h.browserNotOpened(c, rid, machine, reason, e) }
	out, wrong := browserFieldsOf(msg, []browserField{need("sessionId", browserID), need("width", viewSide), need("height", viewSide),
		need("scale", viewScale), may("url", browserURL)})
	switch wrong {
	case "":
	case "sessionId":
		refuse("invalid", "セッションの指定が正しくありません。")
		return
	case "url":
		refuse("invalid", browserWrongURL)
		return
	default:
		refuse("invalid", browserWrongSize)
		return
	}
	daemon := h.daemons[machine]
	if daemon == nil {
		refuse("offline", "この working server はオフラインです。")
		return
	}
	if !isTrue(get(h.machines[machine], "canBrowser")) {
		refuse("unsupported", browserTooOld)
		return
	}
	if c.views >= maxBrowsersPerPage {
		refuse("limit", fmt.Sprintf("1 つの画面で開けるブラウザーは %d までです。", maxBrowsersPerPage))
		return
	}
	view := &browserView{id: newID(), client: c, requestID: rid, machine: machine, sessionID: strOr(out["sessionId"])}
	h.views[view.id] = view
	c.views++
	h.browserAudit(view, "browser.open", addressOf(strOr(out["url"])))
	h.after(requestTimeout, func() {
		if h.views[view.id] == view && !view.opened {
			h.forgetView(view)
			refuse("timeout", noAnswer)
			h.send(h.daemons[machine], map[string]any{"type": "browser.close", "view": view.id})
		}
	})
	out["type"], out["view"] = "browser.open", view.id
	h.send(daemon, out)
}

// browserNotOpened answers a browser.open that opened nothing.
func (h *Hub) browserNotOpened(c *conn, rid, machine, reason, e string) {
	h.send(c, map[string]any{"type": "browser.opened", "requestId": rid, "machine": machine, "reason": reason, "error": e})
}

// browserAudit records what a person did with a view in the operations log: never what is typed, selected or shown.
func (h *Hub) browserAudit(view *browserView, t, what string) {
	where := view.sessionID
	if cwd, ok := str(get(h.session(view.machine, view.sessionID), "cwd")); ok && cwd != "" {
		where = jsSlice(cwd, 300)
	}
	if what != "" {
		where += " " + what
	}
	h.audit(map[string]any{"machine": view.machine, "sessionId": view.sessionID, "event": "Gasho:" + t, "at": now(),
		"summary": where + " (by " + view.client.device + ")"})
}

// forgetView ends a view: a frame of it that waits is not sent.
func (h *Hub) forgetView(view *browserView) {
	delete(h.views, view.id)
	view.client.views--
	view.client.dropFrame(view.id)
}

// onBrowserClientClose: an app's connection is gone; its views are closed (not in the operations log: it closed
// nothing itself). When it connects again, it opens them again.
func (h *Hub) onBrowserClientClose(c *conn) {
	for _, view := range viewsSorted(h.views, func(v *browserView) bool { return v.client == c }) {
		h.forgetView(view)
		h.send(h.daemons[view.machine], map[string]any{"type": "browser.close", "view": view.id})
	}
}

// ---- gasho-daemons ----

// onBrowserDaemonMessage is a browser.* message of a gasho-daemon. One of a view not known (closed meanwhile) is
// passed by.
func (h *Hub) onBrowserDaemonMessage(d *conn, machine, t string, msg map[string]any, raw map[string]json.RawMessage) {
	if t == "browser.frame" {
		h.relayFrame(d, machine, h.views, "browser", browserFrameFields, raw)
		return
	}
	id, _ := str(get(msg, "view"))
	view := h.views[id]
	if view == nil || view.machine != machine {
		return
	}
	e := func(otherwise string) string {
		if s, ok := str(get(msg, "error")); ok && s != "" {
			return jsSlice(s, 2000)
		}
		return otherwise
	}
	switch {
	case t == "browser.opened" && view.opened:
	case t == "browser.opened" && !defined(get(msg, "error")):
		view.opened = true
		h.send(view.client, map[string]any{"type": t, "requestId": view.requestID, "machine": machine, "view": id})
	case t == "browser.opened" || t == "browser.closed" && !view.opened:
		h.forgetView(view)
		reason := strOr(get(msg, "reason"))
		if !slices.Contains([]string{"noSession", "limit"}, reason) {
			reason = "failed"
		}
		h.browserNotOpened(view.client, view.requestID, machine, reason, e(browserOpenFailed))
	case t == "browser.closed":
		h.forgetView(view)
		h.send(view.client, map[string]any{"type": t, "view": id, "error": e(browserEnded)})
	case view.opened:
		fields, known := browserEvents[t]
		if !known {
			return
		}
		out, wrong := browserFieldsOf(msg, fields)
		if wrong == "" {
			out["type"], out["view"] = t, id
			if text := encode(out); len(text) <= maxBrowserMessage {
				h.sendBytes(view.client, text)
				return
			}
		}
		h.refuseBrowser(d, msg, t, browserWrongEvent)
	}
}

var (
	frameMime   = among("image/jpeg", "image/webp", "image/png")
	frameSide   = whole(1, maxFrameSide)
	frameExtent = between(1, maxCoordinate)

	// browserFrameFields are the fields of browser.frame besides the view, the marks and the image.
	browserFrameFields = []browserField{need("tab", browserID), need("seq", whole(0, 1<<53-1)), need("mime", frameMime),
		need("width", frameSide), need("height", frameSide), need("cssWidth", frameExtent), need("cssHeight", frameExtent)}
)

// relayFrame passes a frame of one of the views on to the app that opened it, its image as it came: a browser.frame or
// an html.frame, as path says, with those fields. One that cannot be is refused (gasho-daemon would wait for the app
// to say it came).
func (h *Hub) relayFrame(d *conn, machine string, views map[string]*browserView, path string, fields []browserField, raw map[string]json.RawMessage) {
	// A field but the image and the marks: none is long.
	field := func(key string) any {
		if v, ok := raw[key]; ok && len(v) <= 1000 {
			return decode(v)
		}
		return undefined
	}
	id, _ := str(field("view"))
	view := views[id]
	if view == nil || view.machine != machine || !view.opened {
		return
	}
	seq, numbered := safeInteger(field("seq"))
	refuse := func(e string) {
		msg := map[string]any{"type": path + ".refused", "view": id, "message": path + ".frame", "error": e}
		if numbered {
			msg["seq"] = seq
		}
		h.send(d, msg)
	}
	data, marks := raw["data"], raw["marks"]
	// Within its quotes.
	if len(data) > 2+maxFrameData {
		refuse(browserLargeFrame)
		return
	}
	pairs := []any{"type", path + ".frame", "view", id}
	for _, f := range fields {
		if _, ok := f.read(field(f.name)); !ok {
			refuse(browserWrongFrame)
			return
		}
		pairs = append(pairs, f.name, raw[f.name])
	}
	if marks != nil && path == "browser" {
		if marks[0] != '[' || len(marks) > maxFrameMarks {
			refuse(browserWrongFrame)
			return
		}
		pairs = append(pairs, "marks", marks)
	}
	if len(data) <= 2 || data[0] != '"' {
		refuse(browserWrongFrame)
		return
	}
	h.outbox = append(h.outbox, outgoing{view.client, out{text: object(append(pairs, "data", data)...), frame: id}})
}

// onBrowserDaemonClose: a working server is gone (why); the views of its browsers end, and those not open yet fail.
func (h *Hub) onBrowserDaemonClose(machine, why string) {
	for _, view := range viewsSorted(h.views, func(v *browserView) bool { return v.machine == machine }) {
		h.forgetView(view)
		if view.opened {
			h.send(view.client, map[string]any{"type": "browser.closed", "view": view.id, "error": why})
		} else {
			h.browserNotOpened(view.client, view.requestID, machine, "offline", why)
		}
	}
}

// viewsSorted is the views that match, in a fixed order (by id), for what is sent about them to be.
func viewsSorted(views map[string]*browserView, match func(*browserView) bool) []*browserView {
	var out []*browserView
	for _, v := range views {
		if match(v) {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b *browserView) int { return strings.Compare(a.id, b.id) })
	return out
}

// ---- the questions with `browser` ----

// browserSite is a site: its scheme, its host (in ASCII, lower case) and its port, and nothing more.
var browserSite = regexp.MustCompile(`^https?://([a-z0-9]([a-z0-9._-]*[a-z0-9])?|\[[0-9a-f:.]+\])(:([1-9][0-9]{0,4}))?$`)

// browserQuestion is a question with `browser` of a session as the browsers are told it: of what gasho-daemon told,
// only its id, its time and the site are read, for nothing a page says to be in it (as screenQuestion). nil when the
// site is not one, or it has no id.
func browserQuestion(r any) map[string]any {
	pid, ok := str(get(r, "id"))
	site, _ := str(get(get(r, "browser"), "site"))
	parts := browserSite.FindStringSubmatch(site)
	if !ok || parts == nil || len(site) > 300 || len(parts[4]) == 5 && parts[4] > "65535" {
		return nil
	}
	at := get(r, "at")
	if _, ok := finite(at); !ok {
		at = 0
	}
	what := site + " をブラウザーで開いて操作する"
	return map[string]any{"id": pid, "toolName": browserTool, "input": "", "summary": what, "at": at,
		"always": "このセッションのあいだ、" + what, "browser": map[string]any{"site": site}}
}
