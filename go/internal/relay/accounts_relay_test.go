// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"bytes"
	"encoding/json"
	"net/http"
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

// An API connection reaches browsers with its name and model only, cannot be made the default account, and is named by
// its name in the operations log; a session is launched with it as with any account (4rtofl/Gasho.Epic#715).
func TestAnAPIConnectionReachesBrowsersByItsNameAndIsNeverTheDefault(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.24.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "canPickAccount": true,
		"accounts": map[string]any{"claude": map[string]any{"accounts": []any{
			map[string]any{"id": "home", "status": "available", "email": "a@example.com", "default": true},
			map[string]any{"id": "local", "status": "available", "default": false,
				"api": map[string]any{"name": "手元のモデル", "model": "qwen3-coder", "url": "https://api.example.com", "apiKey": "sk-fake"}},
		}}}})
	m := browser.next("machine")["machine"].(map[string]any)
	got, _ := json.Marshal(m["accounts"])
	if string(got) != `{"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","status":"available"},{"api":{"model":"qwen3-coder","name":"手元のモデル"},"default":false,"id":"local","status":"available"}]}}` {
		t.Fatalf("accounts: %s", got)
	}

	browser.send(map[string]any{"type": "account.default.set", "requestId": "a", "machine": machine, "agent": "claude", "account": "local"})
	if r := browser.next("command.result"); r["requestId"] != "a" || r["result"].(map[string]any)["error"] != "API 接続は、既定のアカウントにできません。" {
		t.Fatalf("default: %v", r)
	}

	browser.send(map[string]any{"type": "session.launch", "requestId": "b", "machine": machine, "cwd": "/home/rg", "account": "local"})
	if e := browser.next("event")["event"].(map[string]any); !strings.Contains(e["summary"].(string), "[account: 手元のモデル (local)]") {
		t.Fatalf("audit: %v", e)
	}
	if launch := daemon.next("session.launch"); launch["account"] != "local" {
		t.Fatalf("launch: %v", launch)
	}
	browser.send(map[string]any{"type": "account.logout", "requestId": "c", "machine": machine, "agent": "claude", "account": "local"})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "[claude] 手元のモデル (local) (by ") {
		t.Fatalf("audit: %v", e)
	}
	daemon.next("account.logout")

	// The default account is set as before.
	browser.send(map[string]any{"type": "account.default.set", "requestId": "d", "machine": machine, "agent": "claude", "account": "home"})
	if set := daemon.next("account.default.set"); set["account"] != "home" {
		t.Fatalf("set: %v", set)
	}
}

// Whether the CVP (Cyber Verification Program) is set On for a Claude Code account reaches browsers, and a browser sets
// it with account.cvp.set: relayed to a gasho-daemon that says canSetAccountCvp, refused for an older one, for an API
// connection and for another agent's account (4rtofl/Gasho.Epic#1069). A session's CVP (SessionInfo.cvp) is relayed as
// gasho-daemon sends it.
func TestTheCVPOfAnAccountIsSetAndReachesBrowsers(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.24.0")
	accounts := map[string]any{
		"claude": map[string]any{"accounts": []any{
			map[string]any{"id": "home", "status": "available", "email": "a@example.com", "default": true, "cvp": true},
			map[string]any{"id": "u2", "status": "available", "email": "b@example.com", "default": false, "cvp": "yes"},
			map[string]any{"id": "local", "status": "available", "default": false, "cvp": true,
				"api": map[string]any{"name": "手元のモデル", "model": "qwen3-coder"}},
		}},
		"codex": map[string]any{"accounts": []any{
			map[string]any{"id": "home", "status": "available", "email": "c@example.com", "default": true, "cvp": true},
		}},
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "accounts": accounts})
	m := browser.next("machine")["machine"].(map[string]any)
	got, _ := json.Marshal(m["accounts"])
	if string(got) != `{"claude":{"accounts":[{"cvp":true,"default":true,"email":"a@example.com","id":"home","status":"available"},{"default":false,"email":"b@example.com","id":"u2","status":"available"},{"api":{"model":"qwen3-coder","name":"手元のモデル"},"default":false,"id":"local","status":"available"}]},"codex":{"accounts":[{"default":true,"email":"c@example.com","id":"home","status":"available"}]}}` {
		t.Fatalf("accounts: %s", got)
	}

	// A gasho-daemon that does not say canSetAccountCvp is not asked to.
	browser.send(map[string]any{"type": "account.cvp.set", "requestId": "a", "machine": machine, "agent": "claude", "account": "u2", "enabled": true})
	if r := browser.next("command.result"); r["requestId"] != "a" || r["result"].(map[string]any)["error"] != "この working server の gasho-daemon は古いため、アカウントの CVP を設定できません。gasho-daemon を更新してください。" {
		t.Fatalf("too old: %v", r)
	}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "canSetAccountCvp": true, "accounts": accounts})
	if m := browser.next("machine")["machine"].(map[string]any); m["canSetAccountCvp"] != true {
		t.Fatalf("machine: %v", m)
	}
	for _, c := range []struct {
		cmd  map[string]any
		want string
	}{
		{map[string]any{"agent": "claude", "account": "local", "enabled": true}, "API 接続には、CVP を設定できません。"},
		{map[string]any{"agent": "codex", "account": "home", "enabled": true}, "CVP は、Claude Code のアカウントだけに設定できます。"},
		{map[string]any{"agent": "claude", "account": "u2", "enabled": "on"}, "enabled の指定が正しくありません。"},
		{map[string]any{"agent": "claude", "enabled": true}, "アカウントの指定が正しくありません。"},
	} {
		c.cmd["type"], c.cmd["requestId"], c.cmd["machine"] = "account.cvp.set", "b", machine
		browser.send(c.cmd)
		if r := browser.next("command.result"); r["requestId"] != "b" || r["result"].(map[string]any)["error"] != c.want {
			t.Fatalf("%v: %v", c.cmd, r)
		}
	}

	// Checked, relayed, recorded and answered.
	for _, c := range []struct {
		enabled bool
		summary string
	}{{true, "[claude] b@example.com (u2) [cvp: on] (by "}, {false, "[claude] b@example.com (u2) [cvp: off] (by "}} {
		browser.send(map[string]any{"type": "account.cvp.set", "requestId": "c", "machine": machine, "agent": "claude", "account": "u2", "enabled": c.enabled})
		if e := browser.next("event")["event"].(map[string]any); e["event"] != "Gasho:account.cvp.set" || !strings.HasPrefix(e["summary"].(string), c.summary) {
			t.Fatalf("audit: %v", e)
		}
		set := daemon.next("account.cvp.set")
		if set["agent"] != "claude" || set["account"] != "u2" || set["enabled"] != c.enabled || set["requestId"] == "c" {
			t.Fatalf("relayed: %v", set)
		}
		daemon.send(map[string]any{"type": "command.result", "requestId": set["requestId"], "result": map[string]any{"ok": true, "token": "secret"}})
		r := browser.next("command.result")
		if got, _ := json.Marshal(r["result"]); r["requestId"] != "c" || string(got) != `{"ok":true}` {
			t.Fatalf("result: %v %s", r, got)
		}
	}

	// A session's CVP is relayed as gasho-daemon sends it.
	cvp := map[string]any{"enabled": true, "tier": "defense", "source": "refusal"}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "c1", "cwd": "/home/rg", "status": "idle", "managed": true, "cvp": cvp}}})
	s := browser.next("machine")["machine"].(map[string]any)["sessions"].([]any)[0].(map[string]any)
	if got, _ := json.Marshal(s["cvp"]); string(got) != `{"enabled":true,"source":"refusal","tier":"defense"}` {
		t.Fatalf("session: %v", s)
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

// A session asked to run with an account reaches only a gasho-daemon that can choose one for its agent; one that
// cannot is not sent it, since it would start the session with the default account (4rtofl/Gasho.Epic#498).
func TestASessionWithAnAccountIsLaunchedOnlyOnAGashoDaemonThatCanPickIt(t *testing.T) {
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
	agents := map[string]any{
		"claude":      map[string]any{"status": "available", "canLaunch": true},
		"codex":       map[string]any{"status": "available", "canLaunch": true},
		"antigravity": map[string]any{"status": "available", "canLaunch": true},
	}
	accounts := map[string]any{"claude": map[string]any{"accounts": []any{
		map[string]any{"id": "home", "status": "available", "email": "a@example.com", "default": true},
		map[string]any{"id": "u2", "status": "available", "email": "b@example.com", "default": false},
	}}}
	capabilities := func(more map[string]any) map[string]any {
		t.Helper()
		c := map[string]any{"type": "capabilities", "canLaunch": true, "canResume": true, "canManageAccounts": true, "agents": agents, "accounts": accounts}
		for k, v := range more {
			c[k] = v
		}
		daemon.send(c)
		return browser.next("machine")["machine"].(map[string]any)
	}
	claudeRefused := "この working server では、Claude Code のセッションのアカウントを選べません。gasho-daemon を更新してください。"
	codexRefused := "この working server では、Codex のセッションのアカウントを選べません。gasho-daemon を更新してください。"

	// Without canPickAccount, a launch, fork or resume with an account is refused; without one, it goes as before.
	capabilities(nil)
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/home/rg", "status": "idle"},
		map[string]any{"sessionId": "x1", "cwd": "/home/rg", "status": "idle", "agent": "codex"},
	}})
	browser.next("machine")
	for id, cmd := range map[string]map[string]any{
		"a": {"type": "session.launch", "cwd": "/home/rg", "account": "u2"},
		"b": {"type": "session.fork", "sessionId": "s1", "account": "u2"},
		"c": {"type": "session.resume", "sessionId": "p1", "account": "u2"},
	} {
		cmd["requestId"], cmd["machine"] = id, machine
		browser.send(cmd)
		if r := result(id); r["error"] != claudeRefused {
			t.Fatalf("%s: %v", cmd["type"], r)
		}
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "d", "machine": machine, "cwd": "/home/rg"})
	if launch := daemon.next("session.launch"); launch["account"] != nil {
		t.Fatalf("launch: %v", launch)
	}

	// With it, the account reaches gasho-daemon as it was asked, and the operations log names it by its e-mail address.
	capabilities(map[string]any{"canPickAccount": true})
	browser.send(map[string]any{"type": "session.launch", "requestId": "e", "machine": machine, "cwd": "/home/rg", "account": "u2"})
	if e := browser.next("event")["event"].(map[string]any); !strings.Contains(e["summary"].(string), "[account: b@example.com (u2)]") {
		t.Fatalf("audit: %v", e)
	}
	if launch := daemon.next("session.launch"); launch["account"] != "u2" {
		t.Fatalf("launch: %v", launch)
	}
	browser.send(map[string]any{"type": "session.fork", "requestId": "f", "machine": machine, "sessionId": "s1", "name": "copy", "account": "home"})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "copy [account: a@example.com (home)] (by ") {
		t.Fatalf("audit: %v", e)
	}
	if fork := daemon.next("session.fork"); fork["account"] != "home" {
		t.Fatalf("fork: %v", fork)
	}
	browser.send(map[string]any{"type": "session.resume", "requestId": "g", "machine": machine, "sessionId": "p1", "account": "u3"})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "p1 [account: u3] (by ") {
		t.Fatalf("audit: %v", e)
	}
	if resume := daemon.next("session.resume"); resume["account"] != "u3" {
		t.Fatalf("resume: %v", resume)
	}

	// Codex's sessions need canPickCodexAccount: a launch of Codex, and a fork of a session of Codex.
	for id, cmd := range map[string]map[string]any{
		"h": {"type": "session.launch", "cwd": "/home/rg", "agent": "codex", "account": "home"},
		"i": {"type": "session.fork", "sessionId": "x1", "account": "home"},
	} {
		cmd["requestId"], cmd["machine"] = id, machine
		browser.send(cmd)
		if r := result(id); r["error"] != codexRefused {
			t.Fatalf("%s: %v", cmd["type"], r)
		}
	}
	if m := capabilities(map[string]any{"canPickAccount": true, "canPickCodexAccount": true}); m["canPickAccount"] != true || m["canPickCodexAccount"] != true {
		t.Fatalf("machine: %v", m)
	}
	browser.send(map[string]any{"type": "session.fork", "requestId": "j", "machine": machine, "sessionId": "x1", "account": "home"})
	if fork := daemon.next("session.fork"); fork["account"] != "home" {
		t.Fatalf("fork: %v", fork)
	}

	// Antigravity's sessions need canPickAntigravityAccount (4rtofl/Gasho.Epic#777): a launch, and a fork of a session
	// of Antigravity.
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/home/rg", "status": "idle"},
		map[string]any{"sessionId": "x1", "cwd": "/home/rg", "status": "idle", "agent": "codex"},
		map[string]any{"sessionId": "g1", "cwd": "/home/rg", "status": "idle", "agent": "antigravity"},
	}})
	browser.next("machine")
	for id, cmd := range map[string]map[string]any{
		"k1": {"type": "session.launch", "cwd": "/home/rg", "agent": "antigravity", "account": "home"},
		"k2": {"type": "session.fork", "sessionId": "g1", "account": "home"},
	} {
		cmd["requestId"], cmd["machine"] = id, machine
		browser.send(cmd)
		if r := result(id); r["error"] != "この working server では、Antigravity のセッションのアカウントを選べません。gasho-daemon を更新してください。" {
			t.Fatalf("antigravity %s: %v", cmd["type"], r)
		}
	}
	if m := capabilities(map[string]any{"canPickAccount": true, "canPickCodexAccount": true, "canPickAntigravityAccount": true}); m["canPickAntigravityAccount"] != true {
		t.Fatalf("machine: %v", m)
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "k3", "machine": machine, "cwd": "/home/rg", "agent": "antigravity", "account": "g2"})
	if e := browser.next("event")["event"].(map[string]any); !strings.Contains(e["summary"].(string), "[antigravity] [account: g2]") {
		t.Fatalf("audit: %v", e)
	}
	if launch := daemon.next("session.launch"); launch["account"] != "g2" || launch["agent"] != "antigravity" {
		t.Fatalf("launch: %v", launch)
	}
	browser.send(map[string]any{"type": "session.fork", "requestId": "k4", "machine": machine, "sessionId": "g1", "account": "g2"})
	browser.next("event")
	if fork := daemon.next("session.fork"); fork["account"] != "g2" {
		t.Fatalf("fork: %v", fork)
	}

	// A logout goes with force, and the sessions that keep one without it reach the browser.
	browser.send(map[string]any{"type": "account.logout", "requestId": "l", "machine": machine, "agent": "claude", "account": "u2", "force": true})
	if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "[claude] b@example.com (u2) [force] (by ") {
		t.Fatalf("audit: %v", e)
	}
	if logout := daemon.next("account.logout"); logout["force"] != true {
		t.Fatalf("logout: %v", logout)
	}
	browser.send(map[string]any{"type": "account.logout", "requestId": "m", "machine": machine, "agent": "claude", "account": "u2"})
	logout := daemon.next("account.logout")
	daemon.send(map[string]any{"type": "command.result", "requestId": logout["requestId"], "result": map[string]any{"ok": false, "error": "使っています。", "inUse": []any{"s1"}}})
	if r := result("m"); r["inUse"] == nil || r["inUse"].([]any)[0] != "s1" {
		t.Fatalf("in use: %v", r)
	}
}

// The usage of each account is read when asked for and kept apart, by working server, agent and account; the usage of
// the default account of Claude Code goes as before (4rtofl/Gasho.Epic#500).
func TestTheUsageOfEachAccountIsReadAndKeptApart(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.24.0")
	usage := func(p *peer) (map[string]any, map[string]any) {
		t.Helper()
		m := p.next("machine.usage")
		return m, m["usage"].(map[string]any)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadUsage": true})
	browser.next("machine")

	// A gasho-daemon that cannot read an account's usage is not asked to: the browser is told why.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "claude", "account": "u2"})
	if m, u := usage(browser); m["agent"] != "claude" || m["account"] != "u2" || u["error"] != "この working server では、アカウントごとの使用量を読めません。gasho-daemon を更新してください。" {
		t.Fatalf("too old: %v", m)
	}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadUsage": true, "canReadAccountUsage": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canReadAccountUsage"] != true {
		t.Fatalf("machine: %v", m)
	}
	// A browser that never asked for an account's usage is told only the default account's.
	older, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	older.next("snapshot")

	// Claude Code's account: asked for with the agent and the account, answered with the account the limits were read with.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "claude", "account": "u2"})
	if m, u := usage(browser); m["account"] != "u2" || u["reading"] != true {
		t.Fatalf("reading: %v", m)
	}
	get := daemon.next("usage.get")
	if get["agent"] != "claude" || get["account"] != "u2" {
		t.Fatalf("usage.get: %v", get)
	}
	limits := map[string]any{"at": 5, "available": true, "fiveHour": map[string]any{"percent": 30}, "models": []any{}, "account": "u2"}
	daemon.send(map[string]any{"type": "usage", "agent": "claude", "account": "u2", "usage": limits})
	if m, u := usage(browser); m["account"] != "u2" || u["reading"] != nil || u["usage"].(map[string]any)["account"] != "u2" {
		t.Fatalf("usage: %v", m)
	}

	// Codex's default account: its limits are in codex.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "codex"})
	usage(browser)
	if get := daemon.next("usage.get"); get["agent"] != "codex" || get["account"] != nil {
		t.Fatalf("usage.get: %v", get)
	}
	daemon.send(map[string]any{"type": "usage", "agent": "codex", "codex": map[string]any{"at": 6, "primary": map[string]any{"percent": 40, "minutes": 300}}})
	if m, u := usage(browser); m["agent"] != "codex" || m["account"] != nil || u["codex"].(map[string]any)["primary"].(map[string]any)["percent"] != float64(40) {
		t.Fatalf("codex: %v", m)
	}

	// Without agent and account, as before: to every browser, in the old shape.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0})
	usage(browser)
	if get := daemon.next("usage.get"); len(get) != 1 {
		t.Fatalf("usage.get: %v", get)
	}
	daemon.send(map[string]any{"type": "usage", "usage": map[string]any{"at": 7, "available": true, "models": []any{}}})
	if m, u := usage(older); m["agent"] != nil || u["reading"] != true {
		t.Fatalf("older: %v", m)
	}
	for _, p := range []*peer{browser, older} {
		if m, u := usage(p); m["agent"] != nil || u["reading"] != nil || u["usage"].(map[string]any)["at"] != float64(7) {
			t.Fatalf("default: %v", m)
		}
	}

	// What is known and young enough is told to the browser that asks, without reading it again; the default account
	// of Claude Code stays apart from u2.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 60_000, "agent": "claude", "account": "u2"})
	if m, u := usage(browser); m["account"] != "u2" || u["usage"].(map[string]any)["at"] != float64(5) {
		t.Fatalf("known: %v", m)
	}
	later, _ := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	snapshot := later.next("snapshot")
	if got, _ := json.Marshal(snapshot["usage"]); string(got) != `{"`+machine+`":{"usage":{"at":7,"available":true,"models":[]}}}` {
		t.Fatalf("snapshot: %s", got)
	}

	// Antigravity's is not asked of a gasho-daemon that does not say it reads it, nor an agent it does not know.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "antigravity"})
	if m, u := usage(browser); m["agent"] != "antigravity" || u["error"] != "この working server では、Antigravity の使用量を読めません。" {
		t.Fatalf("antigravity: %v", m)
	}
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "qwen"})
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "codex", "account": "x1"})
	if get := daemon.next("usage.get"); get["account"] != "x1" {
		t.Fatalf("usage.get: %v", get)
	}
}

// Antigravity's usage is read of a gasho-daemon that says canReadAntigravityUsage: its groups of models reach the
// browser in antigravity, and an answer of another shape is not passed on (4rtofl/Gasho.Epic#1053).
func TestTheUsageOfAntigravityIsReadOfAGashoDaemonThatSaysItCan(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.24.0")
	usage := func() (map[string]any, map[string]any) {
		t.Helper()
		m := browser.next("machine.usage")
		return m, m["usage"].(map[string]any)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canReadUsage": true, "canReadAccountUsage": true, "canReadAntigravityUsage": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canReadAntigravityUsage"] != true {
		t.Fatalf("machine: %v", m)
	}

	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "antigravity", "account": "a1"})
	if m, u := usage(); m["agent"] != "antigravity" || m["account"] != "a1" || u["reading"] != true {
		t.Fatalf("reading: %v", m)
	}
	if get := daemon.next("usage.get"); get["agent"] != "antigravity" || get["account"] != "a1" {
		t.Fatalf("usage.get: %v", get)
	}
	groups := []any{
		map[string]any{"name": "Gemini Models", "models": []any{"Gemini 4 Neon"},
			"fiveHour": map[string]any{"percent": 10, "resetsAt": 9}, "weekly": map[string]any{"percent": 36}},
		map[string]any{"name": "Claude and GPT models", "models": []any{}},
	}
	daemon.send(map[string]any{"type": "usage", "agent": "antigravity", "account": "a1", "antigravity": map[string]any{"at": 8, "groups": groups}})
	m, u := usage()
	read := u["antigravity"].(map[string]any)
	if m["account"] != "a1" || u["reading"] != nil || len(read["groups"].([]any)) != 2 ||
		read["groups"].([]any)[0].(map[string]any)["weekly"].(map[string]any)["percent"] != float64(36) {
		t.Fatalf("antigravity: %v", m)
	}

	// Not logged in: no groups, which is not an error.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "antigravity"})
	usage()
	daemon.next("usage.get")
	daemon.send(map[string]any{"type": "usage", "agent": "antigravity", "antigravity": map[string]any{"at": 9, "groups": []any{}}})
	if m, u := usage(); m["account"] != nil || u["error"] != nil || len(u["antigravity"].(map[string]any)["groups"].([]any)) != 0 {
		t.Fatalf("none: %v", m)
	}

	// A group without a name is not passed on; what was read before is kept beside the error.
	browser.send(map[string]any{"type": "usage.get", "machine": machine, "maxAgeMs": 0, "agent": "antigravity", "account": "a1"})
	usage()
	daemon.next("usage.get")
	bad := []any{map[string]any{"models": []any{}, "weekly": map[string]any{"percent": 1}}}
	daemon.send(map[string]any{"type": "usage", "agent": "antigravity", "account": "a1", "antigravity": map[string]any{"at": 10, "groups": bad}})
	if _, u := usage(); u["error"] != "使用量の上限を読めませんでした。" || u["antigravity"].(map[string]any)["at"] != float64(8) {
		t.Fatalf("bad: %v", u)
	}
}

// Switching a running session to another account (4rtofl/Gasho.Epic#994, the Beta feature session-account-switch):
// relayed to a gasho-daemon that says it can (it says so while the feature is enabled for it), checked before, and
// recorded with the session's name and the account.
func TestSwitchingASessionsAccountIsRelayedOnlyToAGashoDaemonThatCanAndOnlyRightlyMade(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.99.0")
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		return r["result"].(map[string]any)
	}
	accounts := map[string]any{"claude": map[string]any{"accounts": []any{
		map[string]any{"id": "home", "status": "available", "email": "a@example.com", "default": true},
		map[string]any{"id": "u2", "status": "available", "email": "b@example.com", "default": false},
	}}}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "canPickAccount": true, "accounts": accounts})
	if m := browser.next("machine")["machine"].(map[string]any); m["canSwitchAccount"] != nil {
		t.Fatalf("not said: %v", m)
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/x", "status": "idle", "managed": true, "name": "指示"},
	}})
	browser.next("machine")

	// One that does not say it can (older, or the feature is not enabled for it) is not sent it: it would not answer.
	switchTo := map[string]any{"type": "session.switchAccount", "requestId": "a", "machine": machine, "sessionId": "s1", "account": "u2"}
	browser.send(switchTo)
	if r := result("a"); r["error"] != "この working server の gasho-daemon は古いため、セッションのアカウントを切り替えられません。gasho-daemon を更新し、Beta 機能「セッションのアカウントの切り替え」を On にしてください。" {
		t.Fatalf("older: %v", r)
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canManageAccounts": true, "canPickAccount": true, "accounts": accounts, "canSwitchAccount": true})
	if m := browser.next("machine")["machine"].(map[string]any); m["canSwitchAccount"] != true {
		t.Fatalf("said: %v", m)
	}

	// What is wrongly made is answered without being relayed.
	for id, cmd := range map[string]map[string]any{
		"b": {"type": "session.switchAccount", "sessionId": "s1"},
		"c": {"type": "session.switchAccount", "sessionId": "s1", "account": ""},
		"d": {"type": "session.switchAccount", "sessionId": "s1", "account": strings.Repeat("x", 101)},
		"e": {"type": "session.switchAccount", "sessionId": "s1", "account": 2},
		"f": {"type": "session.switchAccount", "account": "u2"},
	} {
		cmd["requestId"], cmd["machine"] = id, machine
		browser.send(cmd)
		if r := result(id); r["ok"] != false || r["error"] == "" {
			t.Fatalf("%s: %v", id, r)
		}
	}

	// Rightly made, it reaches gasho-daemon, and its answer the browser.
	switchTo["requestId"] = "g"
	browser.send(switchTo)
	event := browser.next("event")["event"].(map[string]any)
	if event["event"] != "Gasho:session.switchAccount" || !strings.HasPrefix(event["summary"].(string), "指示 [account: b@example.com (u2)] (by ") {
		t.Fatalf("audit: %v", event)
	}
	relayed := daemon.next("session.switchAccount")
	if relayed["sessionId"] != "s1" || relayed["account"] != "u2" || relayed["requestId"] == "g" {
		t.Fatalf("relayed: %v", relayed)
	}
	daemon.send(map[string]any{"type": "command.result", "requestId": relayed["requestId"], "result": map[string]any{"ok": false, "error": "ターンの最中は、アカウントを切り替えられません。"}})
	if r := result("g"); r["ok"] != false || r["error"] != "ターンの最中は、アカウントを切り替えられません。" {
		t.Fatalf("result: %v", r)
	}
}
