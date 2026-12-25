// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

// The HTML in the replies (4rtofl/Gasho.Epic#1787, Gasho.Hub#427): gasho-daemon draws the pages an agent put in its
// reply in a headless Chromium kept from the network, and an app opens a view of them for each card; the relay passes
// what the app does to gasho-daemon, and the frames and the state to the app that opened the view, and to no other.
// The messages are in docs/reply-html.md. The frames, the input and the lists of <select>s are the IntegratedBrowser's
// (browser.go), but its views and these are kept apart.
//
// Names, addresses and errors come from pages not trusted: they are passed on as one line of plain text (plainLine).
// Nothing here goes to the operations log: the cards open and close as the conversation scrolls.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	// maxHTMLsPerPage is the views of HTML one app's connection may have open.
	maxHTMLsPerPage = 16
	// maxHTMLMessage is a message of a gasho-daemon's about a view but a frame, in bytes; maxSourcePart is the text of
	// a part of a page's source, which may be six times as long in JSON.
	maxHTMLMessage = 2 << 20
	maxSourcePart  = 256 << 10
	maxSourceSize  = 1_000_000_000
	maxHTMLPages   = 50
	maxHTMLHeight  = 20_000
	maxHTMLName    = 300
	maxHTMLError   = 1000
	// What a page was kept from: how many are told, and how many are counted.
	maxBlockedTargets = 50
	maxBlockedURL     = 1000
	maxBlockedCount   = 10_000

	htmlTooOld      = "この working server の gasho-daemon は古いため、返答の HTML を開けません。gasho-daemon を更新してください。"
	htmlNotYours    = "この HTML は、この画面で開いたものではありません。"
	htmlNotOpen     = "HTML は、まだ開いていません。"
	htmlWrong       = "HTML への指定が正しくありません。"
	htmlWrongTicket = "HTML の札の指定が正しくありません。"
	htmlWrongSize   = "HTML の大きさの指定が正しくありません。"
	htmlWrongEvent  = "HTML の知らせの形が正しくありません。"
	htmlOpenFailed  = "HTML を開けませんでした。"
	htmlEnded       = "HTML の表示が終わりました。"
	htmlToolsTooOld = "返答の HTML の道具を渡せません。gasho-daemon を更新してください。"
)

// ---- the shape of the messages ----

// isTicket is the ticket of the HTML of a reply, without its brackets.
var isTicket = regexp.MustCompile(`^[0-9a-z]{12}$`).MatchString

// plainLine is s as one line of plain text of at most max characters: control characters and line ends are spaces,
// those that turn the direction of the text are left out, and one too long is cut with "…".
func plainLine(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 || r >= 0x7f && r <= 0x9f || r == 0x2028 || r == 0x2029:
			return ' '
		case r == 0x061c || r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
	if jsLen(s) > max {
		return jsSlice(s, max-1) + "…"
	}
	return s
}

// line is a string, passed on as plainLine.
func line(max int) func(any) (any, bool) {
	return func(v any) (any, bool) {
		s, ok := str(v)
		return plainLine(s, max), ok
	}
}

// parts is an object with the fields, passed on without any other.
func parts(fields ...browserField) func(any) (any, bool) {
	return func(v any) (any, bool) {
		out, wrong := browserFieldsOf(v, fields)
		return out, isObject(v) && wrong == ""
	}
}

var (
	htmlName   = line(maxHTMLName)
	htmlError  = line(maxHTMLError)
	htmlRange  = parts(need("top", between(0, maxCoordinate)), need("height", between(1, maxViewSide)))
	htmlTheme  = among("dark", "light")
	layoutID   = whole(1, 1_000_000_000)
	sourceSize = whole(0, maxSourceSize)

	// htmlLayout is where and how large a view is drawn (html.open and html.layout).
	htmlLayout = []browserField{need("layout", layoutID), need("place", among("card", "panel")), need("width", viewSide), need("height", viewSide),
		need("scale", viewScale), may("range", htmlRange)}

	htmlPage = parts(need("id", browserID), need("title", htmlName), may("file", htmlName), may("height", between(0, maxHTMLHeight)),
		may("cut", browserFlag), may("themed", browserFlag), may("loading", browserFlag),
		may("error", parts(need("kind", text(1, 50)), need("text", htmlError))))

	htmlBlocked = parts(need("kind", text(1, 50)), need("url", line(maxBlockedURL)))
)

// htmlTargets are the first of what a page was kept from: of the rest, only the count is told.
func htmlTargets(v any) (any, bool) {
	list, ok := array(v)
	if !ok {
		return nil, false
	}
	return listOf(0, maxBlockedTargets, htmlBlocked)(list[:min(len(list), maxBlockedTargets)])
}

// htmlOpen are the fields of html.open, besides the machine and the id of the request.
var htmlOpen = append([]browserField{need("sessionId", browserID),
	need("ticket", is(func(v any) bool { s, ok := str(v); return ok && isTicket(s) })),
	may("page", browserID), need("theme", htmlTheme)}, htmlLayout...)

// htmlCommands are the messages of an app about a view it opened, with their fields besides the view.
var htmlCommands = map[string][]browserField{
	"html.close":         {},
	"html.show":          {need("shown", browserFlag), may("range", htmlRange)},
	"html.layout":        htmlLayout,
	"html.page.select":   {need("page", browserID)},
	"html.reload":        {need("page", browserID)},
	"html.theme":         {need("theme", htmlTheme)},
	"html.input":         {need("page", browserID), need("input", browserInput)},
	"html.frame.ack":     {need("seq", whole(0, 1<<53-1))},
	"html.selection.get": {need("requestId", browserID), need("page", browserID)},
	"html.select.choose": {need("page", browserID), need("id", browserID), may("selected", listOf(0, maxSelectOptions, whole(0, maxSelectOptions-1)))},
	"html.source.get":    {need("requestId", browserID), need("page", browserID), need("offset", sourceSize)},
}

// htmlEvents are what a gasho-daemon tells of a view, besides its frames, its opening and its end, with their fields
// besides the view.
var htmlEvents = map[string][]browserField{
	"html.state": {need("status", among("starting", "ready")), need("path", htmlName), need("pages", listOf(1, maxHTMLPages, htmlPage)),
		need("page", browserID)},
	"html.blocked":   {need("page", browserID), need("count", whole(0, maxBlockedCount)), need("targets", htmlTargets)},
	"html.focus":     {need("page", browserID), need("editable", browserFlag), may("rect", anyObject)},
	"html.reveal":    {need("page", browserID), need("rect", anyObject)},
	"html.selection": {need("requestId", browserID), need("page", browserID), need("text", anyText), may("truncated", browserFlag), may("error", htmlError)},
	"html.select":    {need("page", browserID), need("id", browserID), may("list", browserSelectList)},
	"html.source": {need("requestId", browserID), need("page", browserID), need("offset", sourceSize), need("size", sourceSize),
		need("text", is(func(v any) bool { s, ok := str(v); return ok && len(s) <= maxSourcePart })), may("next", sourceSize), may("error", htmlError)},
	"html.refused": {need("message", text(1, 100)), may("requestId", browserID), may("seq", anyNumber), need("error", htmlError)},
}

// htmlFrameFields are the fields of html.frame besides the view and the image.
var htmlFrameFields = []browserField{need("page", browserID), need("layout", layoutID), need("seq", whole(0, 1<<53-1)), need("mime", frameMime),
	need("width", frameSide), need("height", frameSide), need("top", between(0, maxCoordinate)), need("cssWidth", frameExtent),
	need("cssHeight", frameExtent)}

// ---- apps ----

// onHTMLClientMessage is an html.* message of an app.
func (h *Hub) onHTMLClientMessage(c *conn, t string, msg map[string]any) {
	if t == "html.open" {
		h.htmlOpen(c, msg)
		return
	}
	id, _ := str(get(msg, "view"))
	view := h.htmls[id]
	e := ""
	switch {
	case view == nil || view.client != c:
		e = htmlNotYours
	case !view.opened && t != "html.close":
		e = htmlNotOpen
	}
	if e != "" {
		// Closing a view and saying its frames came may cross with its end: nothing to tell then.
		if t != "html.close" && t != "html.frame.ack" {
			h.refuseHTML(c, msg, t, e)
		}
		return
	}
	out, wrong := browserFieldsOf(msg, htmlCommands[t])
	if wrong != "" {
		h.refuseHTML(c, msg, t, htmlWrong)
		return
	}
	if t == "html.close" {
		h.forgetHTML(view)
	}
	out["type"], out["view"] = t, id
	h.send(h.daemons[view.machine], out)
}

// refuseHTML tells a connection that its message (of type t) about a view was refused; the view goes on.
func (h *Hub) refuseHTML(c *conn, msg any, t, e string) {
	h.send(c, refusedMessage(msg, "html.refused", t, e))
}

func (h *Hub) htmlOpen(c *conn, msg map[string]any) {
	rid, ok := str(get(msg, "requestId"))
	if !ok || rid == "" || jsLen(rid) > 100 {
		return
	}
	machine, _ := str(get(msg, "machine"))
	refuse := func(reason, e string) { h.htmlNotOpened(c, rid, machine, reason, e) }
	out, wrong := browserFieldsOf(msg, htmlOpen)
	switch wrong {
	case "":
	case "sessionId":
		refuse("invalid", "セッションの指定が正しくありません。")
		return
	case "ticket":
		refuse("invalid", htmlWrongTicket)
		return
	case "width", "height", "scale", "range":
		refuse("invalid", htmlWrongSize)
		return
	default:
		refuse("invalid", htmlWrong)
		return
	}
	daemon := h.daemons[machine]
	if daemon == nil {
		refuse("offline", "この working server はオフラインです。")
		return
	}
	if !isTrue(get(h.machines[machine], "canHtml")) {
		refuse("unsupported", htmlTooOld)
		return
	}
	if c.htmls >= maxHTMLsPerPage {
		refuse("limit", fmt.Sprintf("1 つの画面で開いておける HTML は %d までです。", maxHTMLsPerPage))
		return
	}
	view := &browserView{id: newID(), client: c, requestID: rid, machine: machine, sessionID: strOr(out["sessionId"])}
	h.htmls[view.id] = view
	c.htmls++
	h.after(requestTimeout, func() {
		if h.htmls[view.id] == view && !view.opened {
			h.forgetHTML(view)
			refuse("timeout", noAnswer)
			h.send(h.daemons[machine], map[string]any{"type": "html.close", "view": view.id})
		}
	})
	out["type"], out["view"] = "html.open", view.id
	h.send(daemon, out)
}

// htmlNotOpened answers an html.open that opened nothing.
func (h *Hub) htmlNotOpened(c *conn, rid, machine, reason, e string) {
	h.send(c, map[string]any{"type": "html.opened", "requestId": rid, "machine": machine, "reason": reason, "error": e})
}

// forgetHTML ends a view: a frame of it that waits is not sent.
func (h *Hub) forgetHTML(view *browserView) {
	delete(h.htmls, view.id)
	view.client.htmls--
	view.client.dropFrame(view.id)
}

// onHTMLClientClose: an app's connection is gone; each of its views is closed.
func (h *Hub) onHTMLClientClose(c *conn) {
	for _, view := range viewsSorted(h.htmls, func(v *browserView) bool { return v.client == c }) {
		h.forgetHTML(view)
		h.send(h.daemons[view.machine], map[string]any{"type": "html.close", "view": view.id})
	}
}

// ---- gasho-daemons ----

// onHTMLDaemonMessage is an html.* message of a gasho-daemon. One of a view not known (closed meanwhile) is passed by.
func (h *Hub) onHTMLDaemonMessage(d *conn, machine, t string, msg map[string]any, raw map[string]json.RawMessage) {
	if t == "html.frame" {
		h.relayFrame(d, machine, h.htmls, "html", htmlFrameFields, raw)
		return
	}
	id, _ := str(get(msg, "view"))
	view := h.htmls[id]
	if view == nil || view.machine != machine {
		return
	}
	// Why it is not open, or not any more.
	why := func(otherwise string) (reason, e string) {
		reason = strOr(get(msg, "reason"))
		if !slices.Contains([]string{"noSession", "noTicket", "gone", "tooLarge", "missing", "limit"}, reason) &&
			(reason != "idle" || !view.opened) {
			reason = "failed"
		}
		if e = plainLine(strOr(get(msg, "error")), maxHTMLError); e == "" {
			e = otherwise
		}
		return reason, e
	}
	switch {
	case t == "html.opened" && view.opened:
	case t == "html.opened" && !defined(get(msg, "error")) && !defined(get(msg, "reason")):
		view.opened = true
		h.send(view.client, map[string]any{"type": t, "requestId": view.requestID, "machine": machine, "view": id})
	case t == "html.opened" || t == "html.closed" && !view.opened:
		h.forgetHTML(view)
		reason, e := why(htmlOpenFailed)
		h.htmlNotOpened(view.client, view.requestID, machine, reason, e)
	case t == "html.closed":
		h.forgetHTML(view)
		reason, e := why(htmlEnded)
		h.send(view.client, map[string]any{"type": t, "view": id, "reason": reason, "error": e})
	case view.opened:
		out, wrong := browserFieldsOf(msg, htmlEvents[t])
		if wrong == "" {
			out["type"], out["view"] = t, id
			if text := encode(out); len(text) <= maxHTMLMessage {
				h.sendBytes(view.client, text)
				return
			}
		}
		h.refuseHTML(d, msg, t, htmlWrongEvent)
	}
}

// onHTMLDaemonClose: a working server is gone (why); the views of its HTML end, and those not open yet fail.
func (h *Hub) onHTMLDaemonClose(machine, why string) {
	for _, view := range viewsSorted(h.htmls, func(v *browserView) bool { return v.machine == machine }) {
		h.forgetHTML(view)
		if view.opened {
			h.send(view.client, map[string]any{"type": "html.closed", "view": view.id, "reason": "offline", "error": why})
		} else {
			h.htmlNotOpened(view.client, view.requestID, machine, "offline", why)
		}
	}
}
