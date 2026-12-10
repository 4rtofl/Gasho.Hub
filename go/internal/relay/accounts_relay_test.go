package relay_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

func TestCommandsAboutAccountsAreRelayedAndTheirAccountsReachBrowsers(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.24.0")

	// A gasho-daemon that does not say it manages accounts is not asked to.
	browser.send(map[string]any{"type": "account.login.start", "requestId": "a", "machine": machine, "agent": "claude"})
	if r := browser.next("command.result"); r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、アカウントを扱えません。gasho-daemon を更新してください。" {
		t.Fatalf("too old: %v", r)
	}

	// Its accounts reach browsers, kept to what is expected.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "claudeSubscriptionType": "max",
		"accounts": map[string]any{"claude": map[string]any{"accounts": []any{
			map[string]any{"id": "home", "status": "available", "email": "a@example.com", "plan": "max", "default": true, "token": "secret"},
			map[string]any{"id": "u2", "status": "available", "email": "b@example.com", "default": false},
		}}}})
	m := browser.next("machine")["machine"].(map[string]any)
	got, _ := json.Marshal(m["accounts"])
	if string(got) != `{"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","plan":"max","status":"available"},{"default":false,"email":"b@example.com","id":"u2","status":"available"}]}}` ||
		m["canManageAccounts"] != true || m["claudeSubscriptionType"] != "max" {
		t.Fatalf("machine: %v", m)
	}

	// Checked, relayed, recorded and answered: the answer kept to what is expected.
	browser.send(map[string]any{"type": "account.logout", "requestId": "b", "machine": machine, "agent": "claude"})
	if r := browser.next("command.result"); r["requestId"] != "b" || r["result"].(map[string]any)["error"] != "アカウントの指定が正しくありません。" {
		t.Fatalf("wrong: %v", r)
	}
	browser.send(map[string]any{"type": "account.login.start", "requestId": "c", "machine": machine, "agent": "claude"})
	if e := browser.next("event")["event"].(map[string]any); e["event"] != "Gasho:account.login.start" || !strings.HasPrefix(e["summary"].(string), "[claude] (by ") {
		t.Fatalf("audit: %v", e)
	}
	start := daemon.next("account.login.start")
	if start["agent"] != "claude" || start["requestId"] == "c" {
		t.Fatalf("relayed: %v", start)
	}
	login := map[string]any{"loginId": "l1", "url": "https://claude.ai/oauth/authorize?x=1", "needsCode": true, "startedAt": 5, "codeVerifier": "secret"}
	daemon.send(map[string]any{"type": "command.result", "requestId": start["requestId"], "result": map[string]any{"ok": true, "login": login, "token": "secret"}})
	r := browser.next("command.result")
	got, _ = json.Marshal(r["result"])
	if r["requestId"] != "c" || string(got) != `{"login":{"loginId":"l1","needsCode":true,"startedAt":5,"url":"https://claude.ai/oauth/authorize?x=1"},"ok":true}` {
		t.Fatalf("result: %v %s", r, got)
	}

	// The code is relayed, but not written in the operations log.
	browser.send(map[string]any{"type": "account.login.code", "requestId": "d", "machine": machine, "loginId": "l1", "code": "abc#def"})
	if e := browser.next("event")["event"].(map[string]any); strings.Contains(e["summary"].(string), "abc") || !strings.HasPrefix(e["summary"].(string), "[login: l1] (by ") {
		t.Fatalf("audit: %v", e)
	}
	if code := daemon.next("account.login.code"); code["code"] != "abc#def" || code["loginId"] != "l1" {
		t.Fatalf("relayed: %v", code)
	}

	// The operations log names the account by its e-mail address.
	browser.send(map[string]any{"type": "account.default.set", "requestId": "e", "machine": machine, "agent": "claude", "account": "u2"})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "[claude] b@example.com (u2) (by ") {
		t.Fatalf("audit: %v", e)
	}
	set := daemon.next("account.default.set")
	daemon.send(map[string]any{"type": "command.result", "requestId": set["requestId"], "result": map[string]any{"ok": true, "stoppedTurns": 0}})
	if r := browser.next("command.result"); r["requestId"] != "e" || r["result"].(map[string]any)["stoppedTurns"] != float64(0) {
		t.Fatalf("result: %v", r)
	}
}

// The code a browser sends to finish a login is relayed to the working server only: it is written neither in gasho-hub's
// log nor in the operations log, also when hub.db cannot be written and that is logged (4rtofl/Gasho.Epic#497).
func TestTheCodeOfALoginReachesNeitherTheLogNorTheOperationsLog(t *testing.T) {
	var log bytes.Buffer
	restore := hublog.WriteTo(&log)
	t.Cleanup(restore)
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.24.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true})
	browser.next("machine")

	const code = "Zq7-login-code#K3"
	login := func(requestID string) {
		t.Helper()
		browser.send(map[string]any{"type": "account.login.code", "requestId": requestID, "machine": machine, "loginId": "l1", "code": code})
		relayed := daemon.next("account.login.code")
		if relayed["code"] != code {
			t.Fatalf("relayed: %v", relayed)
		}
		daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": false, "error": "コードが違います。"}})
		if r := browser.next("command.result"); r["requestId"] != requestID {
			t.Fatalf("result: %v", r)
		}
	}
	login("a")
	h.failWrites(true)
	login("b")
	h.failWrites(false)
	login("c")

	events, err := store.RecentEvents(h.ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	kept, _ := json.Marshal(events)
	if !strings.Contains(string(kept), "Gasho:account.login.code") || strings.Contains(string(kept), code) {
		t.Fatalf("operations log: %s", kept)
	}
	restore()
	if !strings.Contains(log.String(), "hub.db: cannot write events") || strings.Contains(log.String(), code) {
		t.Fatalf("log: %s", log.String())
	}
}
