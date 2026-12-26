// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"strings"
	"testing"
)

// A gasho-daemon that takes file.get's encoding says canReadFileEncodings, which the screens are told in its machine;
// it is sent the encoding asked for, and the name of the one it read the file in goes back to the screen
// (4rtofl/Gasho.Epic#1273).
func TestTheEncodingOfAFileIsRelayedAndCanReadFileEncodingsIsTold(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.120.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadFileEncodings": "yes"})
	if m := browser.next("machine")["machine"].(map[string]any); m["canReadFileEncodings"] != nil {
		t.Fatalf("not a boolean: %v", m)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadFileEncodings": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canReadFileEncodings"] != true {
		t.Fatalf("machine: %v", m)
	}

	browser.send(map[string]any{"type": "file.get", "machine": machine, "sessionId": "s1", "path": "a.csv", "encoding": "Shift_JIS"})
	ask := daemon.next("file.get")
	if ask["encoding"] != "Shift_JIS" || ask["path"] != "a.csv" || ask["sessionId"] != "s1" {
		t.Fatalf("asked: %v", ask)
	}
	daemon.send(map[string]any{"type": "file", "requestId": ask["requestId"], "sessionId": "s1", "path": "a.csv",
		"file": map[string]any{"path": "a.csv", "size": 6, "mtime": 1, "text": "日本語", "encoding": "Shift_JIS", "writable": false}})
	if f, _ := browser.next("file")["file"].(map[string]any); f["encoding"] != "Shift_JIS" || f["text"] != "日本語" || f["writable"] != false {
		t.Fatalf("file: %v", f)
	}

	// Without one, gasho-daemon is asked as before.
	browser.send(map[string]any{"type": "file.get", "machine": machine, "sessionId": "s1", "path": "a.csv"})
	ask = daemon.next("file.get")
	if _, has := ask["encoding"]; has || len(ask) != 4 {
		t.Fatalf("asked with no encoding: %v", ask)
	}
}

// A gasho-daemon that does not say canReadFileEncodings drops a file.get with an encoding, which it does not know: it
// is not sent one, and the screen is told why.
func TestTheEncodingOfAFileIsNotSentToAGashoDaemonThatDoesNotTakeIt(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.118.0")
	browser.send(map[string]any{"type": "file.get", "machine": machine, "sessionId": "s1", "path": "a.csv", "encoding": "auto"})
	r := browser.next("file")
	if r["path"] != "a.csv" || r["file"] != nil || r["error"] != "この working server の gasho-daemon は古いため、文字コードを指定してファイルを読めません。gasho-daemon を更新してください。" {
		t.Fatalf("answer: %v", r)
	}
	// The next it is asked is the one without an encoding.
	browser.send(map[string]any{"type": "file.get", "machine": machine, "sessionId": "s1", "path": "b.csv"})
	if ask := daemon.next("file.get"); ask["path"] != "b.csv" {
		t.Fatalf("asked: %v", ask)
	}
}

func TestAWrongEncodingOfAFileIsRefused(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.120.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadFileEncodings": true})
	browser.next("machine")
	for _, wrong := range []any{1, true, nil, []any{"auto"}, "", strings.Repeat("x", 41)} {
		browser.send(map[string]any{"type": "file.get", "machine": machine, "sessionId": "s1", "path": "a.csv", "encoding": wrong})
		if r := browser.next("file"); r["file"] != nil || r["error"] != "文字コードの指定が正しくありません。" {
			t.Fatalf("%v: %v", wrong, r)
		}
	}
	browser.send(map[string]any{"type": "file.get", "machine": machine, "sessionId": "s1", "path": "b.csv", "encoding": "auto"})
	if ask := daemon.next("file.get"); ask["path"] != "b.csv" {
		t.Fatalf("asked: %v", ask)
	}
}
