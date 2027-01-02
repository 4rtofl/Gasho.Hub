// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

const setupTooOld = "この working server の gasho-daemon は古いため、ソフトの導入とログインを扱えません。gasho-daemon を更新してください。"

// setupCommands are the commands about the tools, each as a screen sends it.
func setupCommands(machine any) []map[string]any {
	return []map[string]any{
		{"type": "setup.get", "requestId": "get", "machine": machine},
		{"type": "setup.install", "requestId": "install", "machine": machine, "tool": "claude", "termsAccepted": true},
		{"type": "setup.git", "requestId": "git", "machine": machine, "name": "試験 太郎", "email": "a@example.invalid"},
		{"type": "setup.github.login", "requestId": "login", "machine": machine},
		{"type": "setup.github.login.cancel", "requestId": "cancel", "machine": machine, "loginId": "l1"},
	}
}

// 4rtofl/Gasho.Hub#454, condition 1: what is asked of a gasho-daemon that handles the tools reaches it as it was asked,
// and its answer and what it tells of them reach the screens.
func TestTheToolsAreAskedOfTheWorkingServerAndTheirProgressReachesEveryScreen(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.200.0")
	other := h.browserOf(cookie)
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canSetUpTools": true})
	browser.next("machine")
	for _, cmd := range setupCommands(machine) {
		browser.send(cmd)
		// Looking changes nothing: no operation is recorded.
		if cmd["type"] != "setup.get" {
			if e := browser.next("event", "command.result"); e["type"] != "event" || e["event"].(map[string]any)["event"] != "Gasho:"+cmd["type"].(string) {
				t.Fatalf("audit: %v", e)
			}
		}
		relayed := daemon.next(cmd["type"].(string))
		if relayed["requestId"] == cmd["requestId"] {
			t.Fatalf("relayed: %v", relayed)
		}
		want := map[string]any{}
		for k, v := range cmd {
			if k != "machine" {
				want[k] = v
			}
		}
		want["requestId"] = relayed["requestId"]
		if !reflect.DeepEqual(relayed, want) {
			t.Fatalf("relayed: %v", relayed)
		}
		result := map[string]any{"ok": false, "error": "e", "setupTools": []any{map[string]any{"id": "git", "installed": false, "manualCommand": "sudo dnf install -y git"}},
			"login": map[string]any{"loginId": "l1", "url": "https://github.com/login/device", "userCode": "ABCD-1234", "needsCode": false, "startedAt": 5.0}}
		daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": result})
		if r := browser.next("command.result", "event"); r["requestId"] != cmd["requestId"] || r["machine"] != machine || !reflect.DeepEqual(r["result"], result) {
			t.Fatalf("result: %v", r)
		}
	}

	for _, state := range []string{"downloading", "installing", "failed"} {
		tool := map[string]any{"id": "codex", "installed": false, "install": map[string]any{"state": state, "startedAt": 5.0}}
		daemon.send(map[string]any{"type": "setup.tool", "tool": tool})
		for i, s := range []*peer{browser, other} {
			if m := s.next("setup.tool"); !reflect.DeepEqual(m, map[string]any{"type": "setup.tool", "machine": machine, "tool": tool}) {
				t.Fatalf("screen %d: %v", i, m)
			}
		}
	}
	// One that says no tool is passed by.
	for _, tool := range []any{nil, "codex", map[string]any{"installed": true}} {
		daemon.send(map[string]any{"type": "setup.tool", "tool": tool})
	}
	browser.notSent("setup.tool")
}

// 4rtofl/Gasho.Hub#454, conditions 2 and 3: only a gasho-daemon that says it handles the tools is marked so, and asked;
// for another, the screen is told why.
func TestAGashoDaemonThatDoesNotHandleTheToolsIsNotAsked(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.200.0")
	refused := func() {
		t.Helper()
		for _, cmd := range setupCommands(machine) {
			browser.send(cmd)
			r := browser.next("command.result", "event")
			if r["requestId"] != cmd["requestId"] || !reflect.DeepEqual(r["result"], map[string]any{"ok": false, "error": setupTooOld}) {
				t.Fatalf("%s: %v", cmd["type"], r)
			}
		}
	}
	refused()
	// Only true says so.
	for _, said := range []any{nil, false, "yes"} {
		daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canSetUpTools": said})
		if m := browser.next("machine")["machine"].(map[string]any); m["canSetUpTools"] != nil {
			t.Fatalf("copied: %v", m)
		}
		refused()
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canSetUpTools": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canSetUpTools"] != true {
		t.Fatalf("capabilities: %v", m)
	}
	// Condition 4: one that is not right is not sent either.
	browser.send(map[string]any{"type": "setup.install", "requestId": "a", "machine": machine, "tool": "vim", "termsAccepted": true})
	if r := browser.next("command.result", "event"); !reflect.DeepEqual(r["result"], map[string]any{"ok": false, "error": "ソフトの指定が正しくありません。"}) {
		t.Fatalf("wrong: %v", r)
	}
	// Had one of those been relayed, it would come first.
	browser.send(map[string]any{"type": "setup.install", "requestId": "b", "machine": machine, "tool": "gh", "termsAccepted": true})
	first := daemon.next("setup.get", "setup.install", "setup.git", "setup.github.login", "setup.github.login.cancel")
	if first["type"] != "setup.install" || first["tool"] != "gh" {
		t.Fatalf("relayed: %v", first)
	}
}

// 4rtofl/Gasho.Hub#454, condition 3: the mark ends with a new connection, which is to say it again.
func TestANewConnectionDoesNotKeepThatItHandlesTheTools(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	browser := h.browserOf(strings.Split(headers.Get("Set-Cookie"), ";")[0])
	connect := func(version string) *peer {
		t.Helper()
		d, err := h.dial("/ws/daemon", nil)
		if err != nil {
			t.Fatal(err)
		}
		d.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": version})
		d.next("welcome")
		return d
	}
	told := func(version string) map[string]any {
		t.Helper()
		for {
			x := browser.next("machine")["machine"].(map[string]any)
			if x["connected"] == true && x["daemonVersion"] == version {
				return x
			}
		}
	}
	first := connect("1.200.0")
	told("1.200.0")
	first.send(map[string]any{"type": "capabilities", "canLaunch": true, "canSetUpTools": true})
	if x := told("1.200.0"); x["canSetUpTools"] != true {
		t.Fatalf("capabilities: %v", x)
	}
	connect("1.199.0")
	if x := told("1.199.0"); x["canSetUpTools"] != nil {
		t.Fatalf("kept after hello: %v", x)
	}
}

// 4rtofl/Gasho.Hub#454, condition 5: neither gasho-hub's log nor hub.db has the code of a login, a token or Git's email
// address, also when hub.db cannot be written and that is logged.
func TestNeitherTheLogNorTheDatabaseHasWhatTheToolsAreSetUpWith(t *testing.T) {
	const (
		code  = "WDJB-7391"
		token = "gho_Zk3v9TqLw8RsXy2Bn5Mc7Pd1Gh4Jf6"
		email = "setup-secret@example.invalid"
	)
	var log bytes.Buffer
	restore := hublog.WriteTo(&log)
	t.Cleanup(restore)
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.200.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canSetUpTools": true})
	browser.next("machine")

	gh := map[string]any{"id": "gh", "installed": true, "login": "loginRequired",
		"githubLogin": map[string]any{"loginId": "l1", "url": "https://github.com/login/device", "userCode": code, "needsCode": false, "startedAt": 5, "error": token}}
	git := map[string]any{"id": "git", "installed": true, "identity": map[string]any{"name": "n", "email": email}}
	round := func() {
		t.Helper()
		for _, cmd := range setupCommands(machine) {
			if cmd["type"] == "setup.git" {
				cmd["email"] = email
			}
			browser.send(cmd)
			relayed := daemon.next(cmd["type"].(string))
			daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"],
				"result": map[string]any{"ok": true, "setupTools": []any{git, gh}, "login": gh["githubLogin"]}})
			if r := browser.next("command.result"); r["requestId"] != cmd["requestId"] {
				t.Fatalf("result: %v", r)
			}
			for _, tool := range []any{git, gh} {
				daemon.send(map[string]any{"type": "setup.tool", "tool": tool})
				browser.next("setup.tool")
			}
		}
		// The working server is written again after them.
		daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canSetUpTools": true, "folders": []any{"/w"}})
		browser.next("machine")
	}
	round()
	h.failWrites(true)
	round()
	h.failWrites(false)
	round()

	events, err := store.RecentEvents(h.ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	kept, _ := json.Marshal(events)
	if !strings.Contains(string(kept), "Gasho:setup.git") || !strings.Contains(string(kept), "[claude]") {
		t.Fatalf("operations log: %s", kept)
	}
	db := h.filesOf()
	restore()
	if !strings.Contains(log.String(), "hub.db: cannot write events") {
		t.Fatalf("log: %s", log.String())
	}
	for _, secret := range []string{code, token, email} {
		if strings.Contains(string(kept), secret) || bytes.Contains(db, []byte(secret)) || strings.Contains(log.String(), secret) {
			t.Errorf("%s is kept", secret)
		}
	}
}
