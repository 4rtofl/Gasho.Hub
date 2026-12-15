// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"strings"
	"testing"
	"time"
)

func TestCommandsAboutAccountsAreChecked(t *testing.T) {
	for _, c := range []struct{ cmd, want string }{
		{`{"type":"account.login.start","agent":"claude"}`, ""},
		{`{"type":"account.login.start","agent":"antigravity"}`, "エージェントの指定が正しくありません。"},
		{`{"type":"account.login.start"}`, "エージェントの指定が正しくありません。"},
		{`{"type":"account.login.code","loginId":"l1","code":"abc#def"}`, ""},
		{`{"type":"account.login.code","loginId":"","code":"abc"}`, "ログインの指定が正しくありません。"},
		{`{"type":"account.login.code","loginId":"l1","code":"  "}`, "コードを入れてください。"},
		{`{"type":"account.login.code","loginId":"l1","code":"a\nb"}`, "コードの指定が正しくありません。"},
		{`{"type":"account.login.cancel","loginId":"l1"}`, ""},
		{`{"type":"account.login.cancel","loginId":7}`, "ログインの指定が正しくありません。"},
		{`{"type":"account.logout","agent":"codex","account":"home"}`, ""},
		{`{"type":"account.logout","agent":"codex"}`, "アカウントの指定が正しくありません。"},
		{`{"type":"account.default.set","agent":"claude","account":"home"}`, ""},
		{`{"type":"account.default.set","agent":"x","account":"home"}`, "エージェントの指定が正しくありません。"},
		{`{"type":"account.logout","agent":"claude","account":"u2","force":true}`, ""},
		{`{"type":"account.logout","agent":"claude","account":"u2","force":"yes"}`, "force の指定が正しくありません。"},
		{`{"type":"session.launch","cwd":"/home/rg","account":"u2"}`, ""},
		{`{"type":"session.launch","cwd":"/home/rg","account":""}`, "アカウントの指定が正しくありません。"},
		{`{"type":"session.launch","cwd":"/home/rg","account":"a\nb"}`, "アカウントの指定が正しくありません。"},
		{`{"type":"session.launch","cwd":"/home/rg","account":null}`, "アカウントの指定が正しくありません。"},
		{`{"type":"session.fork","sessionId":"s1","account":"home"}`, ""},
		{`{"type":"session.fork","sessionId":"s1","account":7}`, "アカウントの指定が正しくありません。"},
		{`{"type":"session.resume","sessionId":"s1","account":"home"}`, ""},
		{`{"type":"session.resume","sessionId":"s1","account":"` + strings.Repeat("a", 101) + `"}`, "アカウントの指定が正しくありません。"},
	} {
		if got := validateCommand(js(t, c.cmd)); got != c.want {
			t.Errorf("%s: %q", c.cmd, got)
		}
	}
	for _, c := range []struct {
		t    string
		want time.Duration
	}{{"account.login.start", 20 * time.Second}, {"account.login.code", 40 * time.Second}, {"account.default.set", 70 * time.Second}, {"account.logout", 20 * time.Second}, {"account.login.cancel", 20 * time.Second}} {
		if got := commandTimeout(c.t); got != c.want {
			t.Errorf("%s: %v", c.t, got)
		}
	}
}

func TestAccountsAreKeptToWhatIsExpected(t *testing.T) {
	accounts := machineAccountsOf(js(t, `{
		"claude": {
			"accounts": [
				{"id": "home", "status": "available", "email": "a@example.com", "plan": "max", "default": true, "accessToken": "secret"},
				{"id": "home", "status": "available", "default": false},
				{"id": "b", "status": "nope", "default": false},
				{"id": "", "status": "available", "default": false},
				{"id": "c", "status": "loginRequired", "email": 5, "plan": "Max!", "default": "yes"}
			],
			"login": {"loginId": "l1", "url": "https://claude.ai/oauth?x=1", "needsCode": true, "startedAt": 5, "refreshToken": "secret"}
		},
		"codex": {"accounts": [], "login": {"loginId": "l2", "url": "javascript:alert(1)", "needsCode": false, "startedAt": 5}},
		"antigravity": {"accounts": [{"id": "home", "status": "available", "default": true}]}
	}`))
	want := `{"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","plan":"max","status":"available"},{"default":false,"id":"c","status":"loginRequired"}],"login":{"loginId":"l1","needsCode":true,"startedAt":5,"url":"https://claude.ai/oauth?x=1"}},"codex":{"accounts":[]}}`
	if got := string(encode(accounts)); got != want {
		t.Error(got)
	}
	if defined(machineAccountsOf(undefined)) || defined(machineAccountsOf([]any{})) {
		t.Error("what is not an object is not kept")
	}
	if got := string(encode(machineAccountsOf(js(t, `{"claude":{"accounts":"x"}}`)))); got != `{}` {
		t.Error(got)
	}

	result := accountResultOf(js(t, `{"ok":true,"token":"secret","stoppedTurns":2,"login":{"loginId":"l3","url":"https://auth.openai.com/codex/device","userCode":"ABCD-1234","needsCode":false,"startedAt":9,"error":"x","id_token":"secret"}}`))
	if got := string(encode(result)); got != `{"login":{"error":"x","loginId":"l3","needsCode":false,"startedAt":9,"url":"https://auth.openai.com/codex/device","userCode":"ABCD-1234"},"ok":true,"stoppedTurns":2}` {
		t.Error(got)
	}
	if got := string(encode(accountResultOf(js(t, `{"ok":false,"error":"だめ","stoppedTurns":-1}`)))); got != `{"error":"だめ","ok":false}` {
		t.Error(got)
	}
	// A logout refused for the sessions that use the account: their ids are kept, what is not one is left out.
	if got := string(encode(accountResultOf(js(t, `{"ok":false,"error":"使っています。","inUse":["s1","",7,"s2"]}`)))); got != `{"error":"使っています。","inUse":["s1","s2"],"ok":false}` {
		t.Error(got)
	}
}

// An API connection reaches a browser with its name and model only, never as the default account; one whose api is not
// as expected is left out, and the other accounts are kept as before (4rtofl/Gasho.Epic#715).
func TestAnAPIConnectionIsKeptToItsNameAndModel(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	accounts := machineAccountsOf(js(t, `{"claude": {"accounts": [
		{"id": "home", "status": "available", "email": "a@example.com", "plan": "max", "default": true},
		{"id": "local", "status": "available", "default": true, "email": "x@example.com", "plan": "max",
			"api": {"name": "手元のモデル", "model": "qwen3-coder", "url": "https://api.example.com", "apiKey": "sk-fake", "key": "sk-fake"}},
		{"id": "edge", "status": "available", "default": false, "api": {"name": "`+long(64)+`", "model": "`+long(200)+`"}},
		{"id": "n0", "status": "available", "default": false, "api": {"name": "", "model": "m"}},
		{"id": "n1", "status": "available", "default": false, "api": {"name": "`+long(65)+`", "model": "m"}},
		{"id": "n2", "status": "available", "default": false, "api": {"name": "a\nb", "model": "m"}},
		{"id": "n3", "status": "available", "default": false, "api": {"name": "n", "model": "`+long(201)+`"}},
		{"id": "n4", "status": "available", "default": false, "api": {"name": "n", "model": "a\u0007b"}},
		{"id": "n5", "status": "available", "default": false, "api": {"name": "n"}},
		{"id": "n6", "status": "available", "default": false, "api": null},
		{"id": "n7", "status": "available", "default": false, "api": "https://api.example.com"},
		{"id": "u2", "status": "available", "email": "b@example.com", "default": false}
	]}}`))
	want := `{"claude":{"accounts":[` +
		`{"default":true,"email":"a@example.com","id":"home","plan":"max","status":"available"},` +
		`{"api":{"model":"qwen3-coder","name":"手元のモデル"},"default":false,"id":"local","status":"available"},` +
		`{"api":{"model":"` + long(200) + `","name":"` + long(64) + `"},"default":false,"id":"edge","status":"available"},` +
		`{"default":false,"email":"b@example.com","id":"u2","status":"available"}]}}`
	if got := string(encode(accounts)); got != want {
		t.Error(got)
	}
}

func TestTheUsageOfAnAccountIsKeptToWhatIsExpected(t *testing.T) {
	for text, want := range map[string]bool{
		`{"at":1}`: true,
		`{"at":1,"primary":{"percent":40,"minutes":300,"resetsAt":9},"secondary":{"percent":2},"plan":"plus"}`: true,
		`{}`:                                 false,
		`{"at":1,"primary":{"minutes":300}}`: false,
		`{"at":1,"secondary":{"percent":4,"minutes":"x"}}`: false,
		`{"at":1,"plan":""}`: false,
	} {
		if got := isCodexLimits(js(t, text)); got != want {
			t.Errorf("isCodexLimits(%s): %v", text, got)
		}
	}
	for text, want := range map[string]bool{
		`{"at":1,"available":true,"models":[],"account":"u2"}`: true,
		`{"at":1,"available":true,"models":[],"account":""}`:   false,
		`{"at":1,"available":true,"models":[],"account":7}`:    false,
	} {
		if got := isPlanUsage(js(t, text)); got != want {
			t.Errorf("isPlanUsage(%s): %v", text, got)
		}
	}
	for _, c := range []struct {
		agent, account any
		want           usageKey
		ok             bool
	}{
		{undefined, undefined, usageKey{"m", "claude", ""}, true},
		{"claude", undefined, usageKey{"m", "claude", ""}, true},
		{"codex", "x1", usageKey{"m", "codex", "x1"}, true},
		{"antigravity", undefined, usageKey{}, false},
		{undefined, "", usageKey{}, false},
	} {
		k, ok := usageKeyOf("m", c.agent, c.account)
		if ok != c.ok || (ok && k != c.want) {
			t.Errorf("usageKeyOf(%v, %v): %v %v", c.agent, c.account, k, ok)
		}
	}
}
