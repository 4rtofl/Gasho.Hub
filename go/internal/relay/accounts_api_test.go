// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// sentUntilPong is every message sent to the peer that it has not taken yet, up to the pong of a ping sent now, as
// they were sent.
func (p *peer) sentUntilPong() []string {
	p.t.Helper()
	p.send(map[string]any{"type": "ping"})
	var sent []string
	for {
		m := p.next("")
		b, _ := json.Marshal(m)
		sent = append(sent, string(b))
		if m["type"] == "pong" {
			return sent
		}
	}
}

// filesOf is what the files of hub.db hold (the database, its journal and its write-ahead log), as they are now.
func (h *hubT) filesOf() []byte {
	h.t.Helper()
	var all []byte
	matches, _ := filepath.Glob(h.dbFile + "*")
	for _, f := range matches {
		b, err := os.ReadFile(f)
		if err != nil {
			h.t.Fatal(err)
		}
		all = append(all, b...)
	}
	if len(all) == 0 {
		h.t.Fatalf("no hub.db at %s", h.dbFile)
	}
	return all
}

// An API connection added from a screen (account.api.add, 4rtofl/Gasho.Epic#777) reaches the gasho-daemon that says it
// can add one, with its key; the key is kept nowhere by the Gasho server: neither in its log, nor in hub.db, nor in what
// reaches any browser (the operations log, the machine, the answer), also when hub.db cannot be written and when
// gasho-daemon tells the key back.
func TestTheKeyOfAnAPIConnectionAddedReachesTheWorkingServerOnly(t *testing.T) {
	var log bytes.Buffer
	restore := hublog.WriteTo(&log)
	t.Cleanup(restore)
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.24.0")
	other, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	other.next("snapshot")

	const key = "sk-fake-Zq7K3-api-key"
	add := func(requestID string, more map[string]any) map[string]any {
		cmd := map[string]any{"type": "account.api.add", "requestId": requestID, "machine": machine,
			"name": "手元のモデル", "url": "http://192.168.1.10:8080/v1", "model": "qwen3-coder", "key": key}
		for k, v := range more {
			cmd[k] = v
		}
		return cmd
	}
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		if b, _ := json.Marshal(r); strings.Contains(string(b), key) {
			t.Fatalf("the key is told back: %s", b)
		}
		return r["result"].(map[string]any)
	}

	// A gasho-daemon that does not say it can add one is not sent it.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true})
	browser.next("machine")
	browser.send(add("a", nil))
	if r := result("a"); r["error"] != "この working server の gasho-daemon は古いため、API 接続を登録できません。gasho-daemon を更新してください。" {
		t.Fatalf("too old: %v", r)
	}
	// One that is not as gasho-daemon account add-api takes is refused, without its key in the error.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "canAddApiAccount": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canAddApiAccount"] != true {
		t.Fatalf("machine: %v", m)
	}
	browser.send(add("b", map[string]any{"url": "http://api.example.com/v1"}))
	if r := result("b"); r["error"] != "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。" {
		t.Fatalf("url: %v", r)
	}
	browser.send(add("c", map[string]any{"key": key + " " + key}))
	if r := result("c"); r["error"] != "API キーは、空白と制御文字を含まない 1〜4096 バイトの 1 行にしてください。" {
		t.Fatalf("key: %v", r)
	}

	// Relayed with what the protocol names; written in the operations log by its name and model, without its URL or key.
	browser.send(add("d", map[string]any{"contextTokens": 32768, "apiKey": "sk-other"}))
	if e := browser.next("event")["event"].(map[string]any); e["event"] != "Gasho:account.api.add" || !strings.HasPrefix(e["summary"].(string), "[api] 手元のモデル (qwen3-coder) (by ") {
		t.Fatalf("audit: %v", e)
	}
	relayed := daemon.next("account.api.add")
	if relayed["key"] != key || relayed["name"] != "手元のモデル" || relayed["url"] != "http://192.168.1.10:8080/v1" ||
		relayed["model"] != "qwen3-coder" || relayed["contextTokens"] != float64(32768) || relayed["apiKey"] != nil || relayed["requestId"] == "d" {
		t.Fatalf("relayed: %v", relayed)
	}
	// An answer that tells the key back reaches the browser without it.
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"],
		"result": map[string]any{"ok": false, "error": "キー " + key + " で接続できません。"}})
	if r := result("d"); r["error"] != "キー … で接続できません。" {
		t.Fatalf("told back: %v", r)
	}

	// While hub.db cannot be written (and that is logged), and once it can again.
	h.failWrites(true)
	browser.send(add("e", nil))
	relayed = daemon.next("account.api.add")
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": false, "error": "だめ"}})
	result("e")
	h.failWrites(false)
	browser.send(add("f", nil))
	relayed = daemon.next("account.api.add")
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": true, "account": "api-1", "key": key}})
	if r := result("f"); r["ok"] != true || r["account"] != "api-1" {
		t.Fatalf("added: %v", r)
	}
	// The API connection added reaches the browsers with its name and model, whatever gasho-daemon sends.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "canAddApiAccount": true,
		"accounts": map[string]any{"claude": map[string]any{"accounts": []any{
			map[string]any{"id": "home", "status": "available", "email": "a@example.com", "default": true},
			map[string]any{"id": "api-1", "status": "available", "default": false,
				"api": map[string]any{"name": "手元のモデル", "model": "qwen3-coder", "url": "http://192.168.1.10:8080/v1", "key": key}},
		}}}})
	if got, _ := json.Marshal(browser.next("machine")["machine"].(map[string]any)["accounts"]); string(got) != `{"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","status":"available"},{"api":{"model":"qwen3-coder","name":"手元のモデル"},"default":false,"id":"api-1","status":"available"}]}}` {
		t.Fatalf("accounts: %s", got)
	}

	// Nowhere: what the other browser was sent, what the browser that added it was sent besides, hub.db, the log.
	sent := strings.Join(append(other.sentUntilPong(), browser.sentUntilPong()...), "\n")
	if !strings.Contains(sent, "Gasho:account.api.add") || !strings.Contains(sent, "手元のモデル") || strings.Contains(sent, key) || strings.Contains(sent, "192.168.1.10") {
		t.Fatalf("sent: %s", sent)
	}
	h.hub.Stop()
	if db := h.filesOf(); !bytes.Contains(db, []byte("Gasho:account.api.add")) || bytes.Contains(db, []byte(key)) || bytes.Contains(db, []byte("192.168.1.10")) {
		t.Fatal("hub.db holds the key or the URL")
	}
	restore()
	if !strings.Contains(log.String(), "hub.db: cannot write events") || strings.Contains(log.String(), key) {
		t.Fatalf("log: %s", log.String())
	}
}

// Antigravity's accounts (4rtofl/Gasho.Epic#777) are handled only by a gasho-daemon that says
// canManageAntigravityAccounts: its accounts reach the browsers, and its commands go to it as Claude's and Codex's do.
func TestAntigravitysAccountsReachOnlyAGashoDaemonThatHandlesThem(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.24.0")
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		return r["result"].(map[string]any)
	}
	commands := []map[string]any{
		{"type": "account.login.start", "agent": "antigravity"},
		{"type": "account.logout", "agent": "antigravity", "account": "g2"},
		{"type": "account.default.set", "agent": "antigravity", "account": "g2"},
	}

	// A gasho-daemon that handles Claude's and Codex's accounts only is not sent Antigravity's; Claude's still go.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true})
	browser.next("machine")
	for i, cmd := range commands {
		id := string(rune('a' + i))
		cmd["requestId"], cmd["machine"] = id, machine
		browser.send(cmd)
		if r := result(id); r["error"] != "この working server の gasho-daemon は古いため、Antigravity のアカウントを扱えません。gasho-daemon を更新してください。" {
			t.Fatalf("%s: %v", cmd["type"], r)
		}
	}
	browser.send(map[string]any{"type": "account.login.start", "requestId": "x", "machine": machine, "agent": "claude"})
	if start := daemon.next("account.login.start"); start["agent"] != "claude" {
		t.Fatalf("claude: %v", start)
	}

	// One that handles them: its accounts and its login reach the browsers, and its commands go to it.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "canManageAntigravityAccounts": true,
		"accounts": map[string]any{"antigravity": map[string]any{"accounts": []any{
			map[string]any{"id": "home", "status": "available", "email": "g@example.com", "default": true, "token": "secret"},
			map[string]any{"id": "g2", "status": "available", "email": "h@example.com", "default": false},
		}}}})
	m := browser.next("machine")["machine"].(map[string]any)
	if got, _ := json.Marshal(m["accounts"]); m["canManageAntigravityAccounts"] != true || string(got) != `{"antigravity":{"accounts":[{"default":true,"email":"g@example.com","id":"home","status":"available"},{"default":false,"email":"h@example.com","id":"g2","status":"available"}]}}` {
		t.Fatalf("machine: %v %s", m, got)
	}
	browser.send(map[string]any{"type": "account.login.start", "requestId": "s", "machine": machine, "agent": "antigravity"})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "[antigravity] (by ") {
		t.Fatalf("audit: %v", e)
	}
	start := daemon.next("account.login.start")
	login := map[string]any{"loginId": "l1", "url": "https://accounts.google.com/o/oauth2/auth?x=1", "needsCode": true, "startedAt": 5}
	daemon.send(map[string]any{"type": "command.result", "requestId": start["requestId"], "result": map[string]any{"ok": true, "login": login}})
	if r := result("s"); r["login"].(map[string]any)["needsCode"] != true {
		t.Fatalf("login: %v", r)
	}
	browser.send(map[string]any{"type": "account.default.set", "requestId": "t", "machine": machine, "agent": "antigravity", "account": "g2"})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "[antigravity] h@example.com (g2) (by ") {
		t.Fatalf("audit: %v", e)
	}
	if set := daemon.next("account.default.set"); set["agent"] != "antigravity" || set["account"] != "g2" {
		t.Fatalf("set: %v", set)
	}
	browser.send(map[string]any{"type": "account.logout", "requestId": "u", "machine": machine, "agent": "antigravity", "account": "g2"})
	if logout := daemon.next("account.logout"); logout["agent"] != "antigravity" || logout["account"] != "g2" {
		t.Fatalf("logout: %v", logout)
	}
}
