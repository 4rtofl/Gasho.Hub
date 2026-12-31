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
		{`{"type":"account.login.start","agent":"antigravity"}`, ""},
		{`{"type":"account.login.start","agent":"cursor"}`, "エージェントの指定が正しくありません。"},
		{`{"type":"account.default.set","agent":"antigravity","account":"u2"}`, ""},
		{`{"type":"account.logout","agent":"antigravity","account":"u2","force":true}`, ""},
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
		{`{"type":"account.cvp.set","agent":"claude","account":"home","enabled":true}`, ""},
		{`{"type":"account.cvp.set","agent":"claude","account":"home","enabled":false}`, ""},
		{`{"type":"account.cvp.set","agent":"codex","account":"home","enabled":true}`, "CVP は、Claude Code のアカウントだけに設定できます。"},
		{`{"type":"account.cvp.set","agent":"antigravity","account":"home","enabled":true}`, "CVP は、Claude Code のアカウントだけに設定できます。"},
		{`{"type":"account.cvp.set","account":"home","enabled":true}`, "CVP は、Claude Code のアカウントだけに設定できます。"},
		{`{"type":"account.cvp.set","agent":"claude","account":"home"}`, "enabled の指定が正しくありません。"},
		{`{"type":"account.cvp.set","agent":"claude","account":"home","enabled":"on"}`, "enabled の指定が正しくありません。"},
		{`{"type":"account.cvp.set","agent":"claude","account":"home","enabled":null}`, "enabled の指定が正しくありません。"},
		{`{"type":"account.cvp.set","agent":"claude","enabled":true}`, "アカウントの指定が正しくありません。"},
		{`{"type":"account.cvp.set","agent":"claude","account":"a\nb","enabled":true}`, "アカウントの指定が正しくありません。"},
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
	}{{"account.api.add", 20 * time.Second}, {"account.login.start", 20 * time.Second}, {"account.login.code", 40 * time.Second}, {"account.default.set", 70 * time.Second}, {"account.logout", 20 * time.Second}, {"account.login.cancel", 20 * time.Second}, {"account.cvp.set", 20 * time.Second}, {"github.refs.resolve", 35 * time.Second}} {
		if got := commandTimeout(c.t); got != c.want {
			t.Errorf("%s: %v", c.t, got)
		}
	}
}

// An API connection to add (account.api.add) is checked as gasho-daemon account add-api checks it, and no message tells
// its key (4rtofl/Gasho.Epic#777).
func TestAnAPIConnectionToAddIsCheckedAsGashoDaemonChecksIt(t *testing.T) {
	const key = "sk-test-Zq7K3"
	add := func(more string) string {
		return `{"type":"account.api.add","name":" 手元のモデル ","url":"https://api.example.com/v1","model":"qwen3-coder","key":"` + key + `"` + more + `}`
	}
	name := "名前は、制御文字を含まない 1〜64 文字にしてください。"
	model := "モデル名は、制御文字を含まない 1〜200 文字にしてください。"
	tokens := "コンテキストのトークン数は、1〜100000000 にしてください。"
	keyBad := "API キーは、空白と制御文字を含まない 1〜4096 バイトの 1 行にしてください。"
	for _, c := range []struct{ cmd, want string }{
		{add(``), ""},
		{add(`,"contextTokens":32768`), ""},
		{add(`,"contextTokens":100000000`), ""},
		{add(`,"contextTokens":0`), tokens},
		{add(`,"contextTokens":100000001`), tokens},
		{add(`,"contextTokens":1.5`), tokens},
		{add(`,"contextTokens":"32768"`), tokens},
		{`{"type":"account.api.add","url":"https://a.example","model":"m","key":"k"}`, name},
		{`{"type":"account.api.add","name":"  ","url":"https://a.example","model":"m","key":"k"}`, name},
		{`{"type":"account.api.add","name":"a\u0007b","url":"https://a.example","model":"m","key":"k"}`, name},
		{`{"type":"account.api.add","name":"` + strings.Repeat("名", 65) + `","url":"https://a.example","model":"m","key":"k"}`, name},
		{`{"type":"account.api.add","name":"` + strings.Repeat("名", 64) + `","url":"https://a.example","model":"m","key":"k"}`, ""},
		{`{"type":"account.api.add","name":"n","url":"https://a.example","key":"k"}`, model},
		{`{"type":"account.api.add","name":"n","url":"https://a.example","model":"` + strings.Repeat("m", 201) + `","key":"k"}`, model},
		{`{"type":"account.api.add","name":"n","model":"m","key":"k"}`, "URL が正しくありません。"},
		{`{"type":"account.api.add","name":"n","url":"https://a.example","model":"m"}`, keyBad},
		{`{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"  "}`, keyBad},
		{`{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"sk test"}`, keyBad},
		{`{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"sk\ntest"}`, keyBad},
		{`{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"` + strings.Repeat("k", 4097) + `"}`, keyBad},
		{`{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"` + strings.Repeat("k", 4096) + `\n"}`, ""},
	} {
		got := validateCommand(js(t, c.cmd))
		if got != c.want {
			t.Errorf("%s: %q", c.cmd, got)
		}
		if strings.Contains(got, key) || strings.Contains(got, "sk") {
			t.Errorf("%s: the key is told: %q", c.cmd, got)
		}
	}
	for url, want := range map[string]string{
		"https://api.example.com":              "",
		" https://api.example.com/v1?x=1#y ":   "",
		"https://API.Example.com:8443/v1":      "",
		"http://localhost:8080":                "",
		"http://a.localhost":                   "",
		"http://127.0.0.1:11434/v1":            "",
		"http://10.1.2.3":                      "",
		"http://172.16.0.1":                    "",
		"http://192.168.1.10:8080":             "",
		"http://100.64.0.1":                    "",
		"http://100.127.255.254":               "",
		"http://box.tail1234.ts.net":           "",
		"http://[::1]:8080":                    "",
		"http://[fd7a:115c:a1e0::1]":           "",
		"http://[::ffff:192.168.0.1]":          "",
		"https://[2001:db8::1]:443":            "",
		"http://api.example.com":               "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。",
		"http://8.8.8.8":                       "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。",
		"http://100.128.0.1":                   "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。",
		"http://[2001:db8::1]":                 "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。",
		"ftp://api.example.com":                "URL は https:// か http:// で始めてください。",
		"api.example.com":                      "URL は https:// か http:// で始めてください。",
		"https://user:pass@api.example.com":    "ユーザー名やパスワードを含む URL は使えません。",
		"https://user@api.example.com/v1":      "ユーザー名やパスワードを含む URL は使えません。",
		"https://api.example.com/v1?u=a@b":     "",
		"https://api example.com":              "URL が正しくありません。",
		"https://api.example.com:":             "URL が正しくありません。",
		"https://api.example.com:123456":       "URL が正しくありません。",
		"https://api.example.com:80a":          "URL が正しくありません。",
		"https://":                             "URL が正しくありません。",
		"https://api_example.com":              "URL が正しくありません。",
		"https://[::1":                         "URL が正しくありません。",
		"http://[fe80::1%25eth0]":              "URL が正しくありません。",
		"https://" + strings.Repeat("a", 2041): "URL が正しくありません。",
		"https://" + strings.Repeat("a", 2040): "",
	} {
		if got := apiURLError(url); got != want {
			t.Errorf("%q: %q", url, got)
		}
	}
	// What reaches gasho-daemon is what the protocol names, nothing else.
	cmd := js(t, add(`,"contextTokens":32768,"apiKey":"x","machine":"m"`)).(map[string]any)
	if got := string(encode(apiAddCommand(cmd))); got != `{"contextTokens":32768,"key":"`+key+`","model":"qwen3-coder","name":" 手元のモデル ","type":"account.api.add","url":"https://api.example.com/v1"}` {
		t.Error(got)
	}
	// An answer that tells the key back is relayed without it; the id of the API connection added is kept.
	result := accountResultOf(js(t, `{"ok":false,"error":"この API キー `+key+` は使えません。","account":"a1"}`), key+"\n")
	if got := string(encode(result)); got != `{"account":"a1","error":"この API キー … は使えません。","ok":false}` {
		t.Error(got)
	}
	if got := string(encode(accountResultOf(js(t, `{"ok":true,"account":"`+key+`"}`), key))); got != `{"ok":true}` {
		t.Error(got)
	}
	if got := string(encode(accountResultOf(js(t, `{"ok":true,"account":7}`), key))); got != `{"ok":true}` {
		t.Error(got)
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
		"antigravity": {"accounts": [{"id": "home", "status": "available", "email": "g@example.com", "default": true, "token": "secret"}],
			"login": {"loginId": "l3", "url": "https://accounts.google.com/o/oauth2/auth?x=1", "needsCode": true, "startedAt": 6}},
		"cursor": {"accounts": [{"id": "home", "status": "available", "default": true}]}
	}`))
	want := `{"antigravity":{"accounts":[{"default":true,"email":"g@example.com","id":"home","status":"available"}],"login":{"loginId":"l3","needsCode":true,"startedAt":6,"url":"https://accounts.google.com/o/oauth2/auth?x=1"}},"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","plan":"max","status":"available"},{"default":false,"id":"c","status":"loginRequired"}],"login":{"loginId":"l1","needsCode":true,"startedAt":5,"url":"https://claude.ai/oauth?x=1"}},"codex":{"accounts":[]}}`
	if got := string(encode(accounts)); got != want {
		t.Error(got)
	}
	if defined(machineAccountsOf(undefined)) || defined(machineAccountsOf([]any{})) {
		t.Error("what is not an object is not kept")
	}
	if got := string(encode(machineAccountsOf(js(t, `{"claude":{"accounts":"x"}}`)))); got != `{}` {
		t.Error(got)
	}

	result := accountResultOf(js(t, `{"ok":true,"token":"secret","stoppedTurns":2,"login":{"loginId":"l3","url":"https://auth.openai.com/codex/device","userCode":"ABCD-1234","needsCode":false,"startedAt":9,"error":"x","id_token":"secret"}}`), "")
	if got := string(encode(result)); got != `{"login":{"error":"x","loginId":"l3","needsCode":false,"startedAt":9,"url":"https://auth.openai.com/codex/device","userCode":"ABCD-1234"},"ok":true,"stoppedTurns":2}` {
		t.Error(got)
	}
	if got := string(encode(accountResultOf(js(t, `{"ok":false,"error":"だめ","stoppedTurns":-1}`), ""))); got != `{"error":"だめ","ok":false}` {
		t.Error(got)
	}
	// A logout refused for the sessions that use the account: their ids are kept, what is not one is left out.
	if got := string(encode(accountResultOf(js(t, `{"ok":false,"error":"使っています。","inUse":["s1","",7,"s2"]}`), ""))); got != `{"error":"使っています。","inUse":["s1","s2"],"ok":false}` {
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
		`{"at":1,"plan":""}`:                               false,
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
	for text, want := range map[string]bool{
		`{"at":1,"groups":[]}`: true,
		`{"at":1,"groups":[{"name":"Gemini Models","models":["Gemini 4 Neon"],"fiveHour":{"percent":10,"resetsAt":2},"weekly":{"percent":0}}]}`: true,
		`{"at":1,"groups":[{"name":"G","models":[]}]}`: true,
		`{"groups":[]}`:                     false,
		`{"at":1}`:                          false,
		`{"at":1,"groups":[{"models":[]}]}`: false,
		`{"at":1,"groups":[{"name":"","models":[]}]}`:                           false,
		`{"at":1,"groups":[{"name":"G"}]}`:                                      false,
		`{"at":1,"groups":[{"name":"G","models":[""]}]}`:                        false,
		`{"at":1,"groups":[{"name":"G","models":[],"weekly":{"percent":"x"}}]}`: false,
		`{"at":1,"groups":[7]}`:                                                 false,
	} {
		if got := isAntigravityUsage(js(t, text)); got != want {
			t.Errorf("isAntigravityUsage(%s): %v", text, got)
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
		{"antigravity", "a1", usageKey{"m", "antigravity", "a1"}, true},
		{"qwen", undefined, usageKey{}, false},
		{undefined, "", usageKey{}, false},
	} {
		k, ok := usageKeyOf("m", c.agent, c.account)
		if ok != c.ok || (ok && k != c.want) {
			t.Errorf("usageKeyOf(%v, %v): %v %v", c.agent, c.account, k, ok)
		}
	}
}
