// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// A read of a part of a file is relayed to its working server and answered with what it gave; a read under way fails
// when the working server's connection is gone, and one of a working server that is not connected at once
// (fail_media and Event::Media of the Rust gasho-hub).
func TestMediaPartsAreReadFromTheWorkingServerAndFailWhenItIsGone(t *testing.T) {
	h := start(t)
	machine, daemon, _, _ := h.registered("0.41.0")

	got := make(chan relay.MediaAnswer, 1)
	go func() { got <- h.hub.Media(machine, "s1", "/tmp/a.png", 2, 3) }()
	ask := daemon.next("media.get")
	if ask["sessionId"] != "s1" || ask["path"] != "/tmp/a.png" || ask["offset"] != 2.0 || ask["length"] != 3.0 {
		t.Fatalf("asked: %v", ask)
	}
	// An answer to another request is not taken for it.
	daemon.send(map[string]any{"type": "media", "requestId": "other", "error": "x"})
	daemon.send(map[string]any{"type": "media", "requestId": ask["requestId"],
		"media": map[string]any{"mime": "image/PNG", "size": 10, "mtime": 7, "offset": 2, "data": "AQID"}})
	part := <-got
	if part.Failed() || part.Mime != "image/png" || part.Size != 10 || part.Mtime != 7 || string(part.Bytes) != "\x01\x02\x03" {
		t.Fatalf("part: %+v", part)
	}

	go func() { got <- h.hub.Media(machine, "s1", "/tmp/a.png", 0, 0) }()
	daemon.next("media.get")
	daemon.c.CloseNow()
	if gone := <-got; gone.Status != 503 || gone.Error != "working server との接続が切れました。" {
		t.Fatalf("gone: %+v", gone)
	}
	if offline := h.hub.Media(machine, "s1", "/tmp/a.png", 0, 0); offline.Status != 503 || offline.Error != "この working server はオフラインです。" {
		t.Fatalf("offline: %+v", offline)
	}
}

// Any well-formed type is taken (application/octet-stream for a file that is neither an image nor a video:
// 4rtofl/Gasho.Epic#73); one that is not is a wrong answer.
func TestMediaPartsOfAnyTypeAreTaken(t *testing.T) {
	h := start(t)
	machine, daemon, _, _ := h.registered("0.41.0")
	for mime, want := range map[string]int{
		"application/octet-stream": 0,
		"Application/ZIP":          0,
		"text/html":                0,
		"application/pdf; x=1":     502,
		"application":              502,
		"/octet-stream":            502,
		"":                         502,
	} {
		got := make(chan relay.MediaAnswer, 1)
		go func() { got <- h.hub.Media(machine, "s1", "/tmp/a.zip", 0, 3) }()
		ask := daemon.next("media.get")
		daemon.send(map[string]any{"type": "media", "requestId": ask["requestId"],
			"media": map[string]any{"mime": mime, "size": 3, "mtime": 7, "offset": 0, "data": "AQID"}})
		part := <-got
		if part.Status != want || want == 0 && (part.Mime != strings.ToLower(mime) || string(part.Bytes) != "\x01\x02\x03") {
			t.Errorf("%q: %+v", mime, part)
		}
	}
}
