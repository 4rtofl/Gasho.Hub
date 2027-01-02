// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"encoding/base64"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/machinepath"
)

// MaxMediaPart is the most of a file a working server is asked for at once (media.get), for /media/.
const MaxMediaPart = 1024 * 1024

// MediaAnswer is what a working server answered for a part of a file Claude sent in a session (media.get): the part,
// or why there is none, with the HTTP status to answer the browser with.
type MediaAnswer struct {
	// Status is 0 for a part; otherwise the read failed with Error.
	Status int
	Error  string
	// Mime, Size and Mtime are of the file as it is now; Bytes are its bytes from Offset.
	Mime   string
	Size   int64
	Mtime  int64
	Offset int64
	Bytes  []byte
}

// Failed is whether the read failed.
func (a MediaAnswer) Failed() bool { return a.Status != 0 }

func mediaFailed(status int, e string) MediaAnswer { return MediaAnswer{Status: status, Error: e} }

// pendingMedia is a read of a part of a file waiting for the working server's answer.
type pendingMedia struct {
	machine string
	// answer is the type of its answer (media, plugin.asset).
	answer string
	offset int64
	length int64
	done   chan<- MediaAnswer
}

// Media reads a part of a file Claude sent in a session on a working server (media.get), for /media/: length bytes
// from offset (none, to learn the file's type, size and version). It waits for the answer, for requestTimeout at most;
// once the relay has ended (Wait), it answers 503 at once.
func (h *Hub) Media(machine, sessionID, file string, offset, length int64) MediaAnswer {
	return h.awaitMedia(func(done chan<- MediaAnswer) error {
		h.media(machine, sessionID, file, offset, length, done)
		return nil
	})
}

// awaitMedia has the event loop ask for a part of a file, and waits for its answer.
func (h *Hub) awaitMedia(ask func(done chan<- MediaAnswer) error) MediaAnswer {
	done := make(chan MediaAnswer, 1)
	h.enqueue(func() error { return ask(done) })
	select {
	case a := <-done:
		return a
	case <-h.done:
		// The event loop has ended (Wait): what it answered before, if anything.
		select {
		case a := <-done:
			return a
		default:
			return mediaFailed(503, ErrStopped.Error())
		}
	}
}

func (h *Hub) media(machine, sessionID, file string, offset, length int64, done chan<- MediaAnswer) {
	if sessionID == "" || jsLen(sessionID) > maxSessionID {
		done <- mediaFailed(400, "セッションの指定が正しくありません。")
		return
	}
	if !machinepath.IsAbs(file) || jsLen(file) > maxFilePath || strings.ContainsRune(file, 0) {
		done <- mediaFailed(400, "パスの指定が正しくありません。")
		return
	}
	if offset < 0 || length < 0 || length > MaxMediaPart {
		done <- mediaFailed(400, "読む範囲の指定が正しくありません。")
		return
	}
	daemon := h.daemons[machine]
	if daemon == nil {
		done <- mediaFailed(503, "この working server はオフラインです。")
		return
	}
	h.askMedia(daemon, map[string]any{"type": "media.get", "sessionId": sessionID, "path": file},
		&pendingMedia{machine: machine, answer: "media", offset: offset, length: length, done: done})
}

// askMedia sends ask, for the part r, to the gasho-daemon of its working server.
func (h *Hub) askMedia(daemon *conn, ask map[string]any, r *pendingMedia) {
	id := newID()
	h.after(requestTimeout, func() {
		if r := h.mediaParts[id]; r != nil {
			delete(h.mediaParts, id)
			r.done <- mediaFailed(504, noAnswer)
		}
	})
	ask["requestId"], ask["offset"], ask["length"] = id, r.offset, r.length
	h.send(daemon, ask)
	h.mediaParts[id] = r
}

// onMedia takes a working server's answer t to media.get or plugin.asset.get.
func (h *Hub) onMedia(machine, t string, msg map[string]any) {
	rid, _ := str(get(msg, "requestId"))
	r := h.mediaParts[rid]
	if r == nil || r.machine != machine || r.answer != t {
		return
	}
	delete(h.mediaParts, rid)
	r.done <- mediaAnswerOf(msg, r.offset, r.length)
}

// failMedia fails the reads under way on a working server gone.
func (h *Hub) failMedia(machine, e string) {
	for id, r := range h.mediaParts {
		if r.machine == machine {
			delete(h.mediaParts, id)
			r.done <- mediaFailed(503, e)
		}
	}
}

// mediaAnswerOf is what a working server answered for a part of a file: its type is any well-formed MIME type (an image,
// a video, or application/octet-stream for any other file); /media/ decides how a browser is to take it.
func mediaAnswerOf(msg map[string]any, offset, length int64) MediaAnswer {
	wrong := mediaFailed(502, "working server の答えが正しくありません。")
	p := get(msg, "media")
	if !truthy(p) {
		status := 403
		if truthy(get(msg, "notFound")) {
			status = 404
		}
		e := "読めませんでした。"
		if s, ok := str(get(msg, "error")); ok {
			e = jsSlice(s, 500)
		}
		return mediaFailed(status, e)
	}
	whole := func(k string) (int64, bool) {
		n, ok := safeInteger(get(p, k))
		return n, ok && n >= 0
	}
	mime, ok1 := str(get(p, "mime"))
	size, ok2 := whole("size")
	mtime, ok3 := whole("mtime")
	if !ok1 || !isMime(mime) || !ok2 || !ok3 {
		return wrong
	}
	if o, ok := safeInteger(get(p, "offset")); !ok || o != offset {
		return wrong
	}
	data, ok := str(get(p, "data"))
	if !ok || !isBase64(data) {
		return wrong
	}
	bytes, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(data, "="))
	if err != nil {
		bytes = nil
	}
	n := int64(len(bytes))
	if n > length || offset+n > size {
		return wrong
	}
	return MediaAnswer{Mime: strings.ToLower(mime), Size: size, Mtime: mtime, Offset: offset, Bytes: bytes}
}

// isMime is ^[\w.+-]{1,100}\/[\w.+-]{1,100}$: a type and a subtype, without parameters.
func isMime(m string) bool {
	kind, sub, ok := strings.Cut(m, "/")
	return ok && isMimeToken(kind) && isMimeToken(sub)
}

func isMimeToken(s string) bool {
	if len(s) < 1 || len(s) > 100 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.+-", c) >= 0) {
			return false
		}
	}
	return true
}
