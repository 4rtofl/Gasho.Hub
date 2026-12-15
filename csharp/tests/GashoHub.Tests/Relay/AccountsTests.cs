// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/accounts_test.go: the checks of accounts.go and usage.go, without the relay.

namespace Gasho.Hub.Tests.Relay;

using static Gasho.Hub.Relay.relay;

public sealed class AccountsTests
{
    static object? js(string text) => JsTests.js(text);

    static string s(object? v) => utf8.Decode(encode(v));

    [Fact]
    public void TestCommandsAboutAccountsAreChecked()
    {
        foreach (var (cmd, want) in new (string Cmd, string Want)[]
        {
            ("""{"type":"account.login.start","agent":"claude"}""", ""),
            ("""{"type":"account.login.start","agent":"antigravity"}""", ""),
            ("""{"type":"account.login.start","agent":"cursor"}""", "エージェントの指定が正しくありません。"),
            ("""{"type":"account.default.set","agent":"antigravity","account":"u2"}""", ""),
            ("""{"type":"account.logout","agent":"antigravity","account":"u2","force":true}""", ""),
            ("""{"type":"account.login.start"}""", "エージェントの指定が正しくありません。"),
            ("""{"type":"account.login.code","loginId":"l1","code":"abc#def"}""", ""),
            ("""{"type":"account.login.code","loginId":"","code":"abc"}""", "ログインの指定が正しくありません。"),
            ("""{"type":"account.login.code","loginId":"l1","code":"  "}""", "コードを入れてください。"),
            ("""{"type":"account.login.code","loginId":"l1","code":"a\nb"}""", "コードの指定が正しくありません。"),
            ("""{"type":"account.login.cancel","loginId":"l1"}""", ""),
            ("""{"type":"account.login.cancel","loginId":7}""", "ログインの指定が正しくありません。"),
            ("""{"type":"account.logout","agent":"codex","account":"home"}""", ""),
            ("""{"type":"account.logout","agent":"codex"}""", "アカウントの指定が正しくありません。"),
            ("""{"type":"account.default.set","agent":"claude","account":"home"}""", ""),
            ("""{"type":"account.default.set","agent":"x","account":"home"}""", "エージェントの指定が正しくありません。"),
            ("""{"type":"account.logout","agent":"claude","account":"u2","force":true}""", ""),
            ("""{"type":"account.logout","agent":"claude","account":"u2","force":"yes"}""", "force の指定が正しくありません。"),
            ("""{"type":"session.launch","cwd":"/home/rg","account":"u2"}""", ""),
            ("""{"type":"session.launch","cwd":"/home/rg","account":""}""", "アカウントの指定が正しくありません。"),
            ("""{"type":"session.launch","cwd":"/home/rg","account":"a\nb"}""", "アカウントの指定が正しくありません。"),
            ("""{"type":"session.launch","cwd":"/home/rg","account":null}""", "アカウントの指定が正しくありません。"),
            ("""{"type":"session.fork","sessionId":"s1","account":"home"}""", ""),
            ("""{"type":"session.fork","sessionId":"s1","account":7}""", "アカウントの指定が正しくありません。"),
            ("""{"type":"session.resume","sessionId":"s1","account":"home"}""", ""),
            ("""{"type":"session.resume","sessionId":"s1","account":"A101"}""".Replace("A101", new string('a', 101), StringComparison.Ordinal), "アカウントの指定が正しくありません。"),
        })
        {
            string got = validateCommand(js(cmd));
            Assert.True(got == want, $"{cmd}: {got}");
        }
        foreach (var (t, want) in new (string T, TimeSpan Want)[]
        {
            ("account.api.add", TimeSpan.FromSeconds(20)), ("account.login.start", TimeSpan.FromSeconds(20)),
            ("account.login.code", TimeSpan.FromSeconds(40)), ("account.default.set", TimeSpan.FromSeconds(70)),
            ("account.logout", TimeSpan.FromSeconds(20)), ("account.login.cancel", TimeSpan.FromSeconds(20)),
        })
        {
            Assert.True(commandTimeout(t) == want, $"{t}: {commandTimeout(t)}");
        }
    }

    // An API connection to add (account.api.add) is checked as gasho-daemon account add-api checks it, and no message
    // tells its key (4rtofl/Gasho.Epic#777).
    [Fact]
    public void TestAnAPIConnectionToAddIsCheckedAsGashoDaemonChecksIt()
    {
        const string key = "sk-test-Zq7K3";
        static string add(string more) =>
            """{"type":"account.api.add","name":" 手元のモデル ","url":"https://api.example.com/v1","model":"qwen3-coder","key":"KEY"MORE}"""
                .Replace("KEY", key, StringComparison.Ordinal).Replace("MORE", more, StringComparison.Ordinal);
        const string name = "名前は、制御文字を含まない 1〜64 文字にしてください。";
        const string model = "モデル名は、制御文字を含まない 1〜200 文字にしてください。";
        const string tokens = "コンテキストのトークン数は、1〜100000000 にしてください。";
        const string keyBad = "API キーは、空白と制御文字を含まない 1〜4096 バイトの 1 行にしてください。";
        foreach (var (cmd, want) in new (string Cmd, string Want)[]
        {
            (add(""), ""),
            (add(",\"contextTokens\":32768"), ""),
            (add(",\"contextTokens\":100000000"), ""),
            (add(",\"contextTokens\":0"), tokens),
            (add(",\"contextTokens\":100000001"), tokens),
            (add(",\"contextTokens\":1.5"), tokens),
            (add(",\"contextTokens\":\"32768\""), tokens),
            ("""{"type":"account.api.add","url":"https://a.example","model":"m","key":"k"}""", name),
            ("""{"type":"account.api.add","name":"  ","url":"https://a.example","model":"m","key":"k"}""", name),
            ("""{"type":"account.api.add","name":"a\u0007b","url":"https://a.example","model":"m","key":"k"}""", name),
            ("""{"type":"account.api.add","name":"N","url":"https://a.example","model":"m","key":"k"}""".Replace("\"N\"", "\"" + new string('名', 65) + "\"", StringComparison.Ordinal), name),
            ("""{"type":"account.api.add","name":"N","url":"https://a.example","model":"m","key":"k"}""".Replace("\"N\"", "\"" + new string('名', 64) + "\"", StringComparison.Ordinal), ""),
            ("""{"type":"account.api.add","name":"n","url":"https://a.example","key":"k"}""", model),
            ("""{"type":"account.api.add","name":"n","url":"https://a.example","model":"M","key":"k"}""".Replace("\"M\"", "\"" + new string('m', 201) + "\"", StringComparison.Ordinal), model),
            ("""{"type":"account.api.add","name":"n","model":"m","key":"k"}""", "URL が正しくありません。"),
            ("""{"type":"account.api.add","name":"n","url":"https://a.example","model":"m"}""", keyBad),
            ("""{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"  "}""", keyBad),
            ("""{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"sk test"}""", keyBad),
            ("""{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"sk\ntest"}""", keyBad),
            ("""{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"K"}""".Replace("\"K\"", "\"" + new string('k', 4097) + "\"", StringComparison.Ordinal), keyBad),
            ("""{"type":"account.api.add","name":"n","url":"https://a.example","model":"m","key":"K\n"}""".Replace("\"K", "\"" + new string('k', 4096), StringComparison.Ordinal), ""),
        })
        {
            string got = validateCommand(js(cmd));
            Assert.True(got == want, $"{cmd}: {got}");
            Assert.False(got.Contains(key, StringComparison.Ordinal) || got.Contains("sk", StringComparison.Ordinal), $"{cmd}: the key is told: {got}");
        }
        const string near = "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。";
        foreach (var (url, want) in new Dictionary<string, string>
        {
            ["https://api.example.com"] = "",
            [" https://api.example.com/v1?x=1#y "] = "",
            ["https://API.Example.com:8443/v1"] = "",
            ["http://localhost:8080"] = "",
            ["http://a.localhost"] = "",
            ["http://127.0.0.1:11434/v1"] = "",
            ["http://10.1.2.3"] = "",
            ["http://172.16.0.1"] = "",
            ["http://192.168.1.10:8080"] = "",
            ["http://100.64.0.1"] = "",
            ["http://100.127.255.254"] = "",
            ["http://box.tail1234.ts.net"] = "",
            ["http://[::1]:8080"] = "",
            ["http://[fd7a:115c:a1e0::1]"] = "",
            ["http://[::ffff:192.168.0.1]"] = "",
            ["https://[2001:db8::1]:443"] = "",
            ["http://api.example.com"] = near,
            ["http://8.8.8.8"] = near,
            ["http://100.128.0.1"] = near,
            ["http://[2001:db8::1]"] = near,
            ["ftp://api.example.com"] = "URL は https:// か http:// で始めてください。",
            ["api.example.com"] = "URL は https:// か http:// で始めてください。",
            ["https://user:pass@api.example.com"] = "ユーザー名やパスワードを含む URL は使えません。",
            ["https://user@api.example.com/v1"] = "ユーザー名やパスワードを含む URL は使えません。",
            ["https://api.example.com/v1?u=a@b"] = "",
            ["https://api example.com"] = "URL が正しくありません。",
            ["https://api.example.com:"] = "URL が正しくありません。",
            ["https://api.example.com:123456"] = "URL が正しくありません。",
            ["https://api.example.com:80a"] = "URL が正しくありません。",
            ["https://"] = "URL が正しくありません。",
            ["https://api_example.com"] = "URL が正しくありません。",
            ["https://[::1"] = "URL が正しくありません。",
            ["http://[fe80::1%25eth0]"] = "URL が正しくありません。",
            ["https://" + new string('a', 2041)] = "URL が正しくありません。",
            ["https://" + new string('a', 2040)] = "",
        })
        {
            string got = apiURLError(url);
            Assert.True(got == want, $"{url}: {got}");
        }
        // What reaches gasho-daemon is what the protocol names, nothing else.
        var command = (Dictionary<string, object?>)js(add(",\"contextTokens\":32768,\"apiKey\":\"x\",\"machine\":\"m\""))!;
        Assert.Equal("""{"contextTokens":32768,"key":"KEY","model":"qwen3-coder","name":" 手元のモデル ","type":"account.api.add","url":"https://api.example.com/v1"}""".Replace("KEY", key, StringComparison.Ordinal), s(apiAddCommand(command)));
        // An answer that tells the key back is relayed without it; the id of the API connection added is kept.
        var result = accountResultOf(js("""{"ok":false,"error":"この API キー KEY は使えません。","account":"a1"}""".Replace("KEY", key, StringComparison.Ordinal)), key + "\n");
        Assert.Equal("""{"account":"a1","error":"この API キー … は使えません。","ok":false}""", s(result));
        Assert.Equal("""{"ok":true}""", s(accountResultOf(js("""{"ok":true,"account":"KEY"}""".Replace("KEY", key, StringComparison.Ordinal)), key)));
        Assert.Equal("""{"ok":true}""", s(accountResultOf(js("""{"ok":true,"account":7}"""), key)));
    }

    [Fact]
    public void TestAccountsAreKeptToWhatIsExpected()
    {
        var accounts = machineAccountsOf(js("""
            {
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
            }
            """));
        const string want = """{"antigravity":{"accounts":[{"default":true,"email":"g@example.com","id":"home","status":"available"}],"login":{"loginId":"l3","needsCode":true,"startedAt":6,"url":"https://accounts.google.com/o/oauth2/auth?x=1"}},"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","plan":"max","status":"available"},{"default":false,"id":"c","status":"loginRequired"}],"login":{"loginId":"l1","needsCode":true,"startedAt":5,"url":"https://claude.ai/oauth?x=1"}},"codex":{"accounts":[]}}""";
        Assert.Equal(want, s(accounts));
        Assert.False(defined(machineAccountsOf(undefined)) || defined(machineAccountsOf(new List<object?>())), "what is not an object is not kept");
        Assert.Equal("{}", s(machineAccountsOf(js("""{"claude":{"accounts":"x"}}"""))));

        var result = accountResultOf(js("""{"ok":true,"token":"secret","stoppedTurns":2,"login":{"loginId":"l3","url":"https://auth.openai.com/codex/device","userCode":"ABCD-1234","needsCode":false,"startedAt":9,"error":"x","id_token":"secret"}}"""), "");
        Assert.Equal("""{"login":{"error":"x","loginId":"l3","needsCode":false,"startedAt":9,"url":"https://auth.openai.com/codex/device","userCode":"ABCD-1234"},"ok":true,"stoppedTurns":2}""", s(result));
        Assert.Equal("""{"error":"だめ","ok":false}""", s(accountResultOf(js("""{"ok":false,"error":"だめ","stoppedTurns":-1}"""), "")));
        // A logout refused for the sessions that use the account: their ids are kept, what is not one is left out.
        Assert.Equal("""{"error":"使っています。","inUse":["s1","s2"],"ok":false}""", s(accountResultOf(js("""{"ok":false,"error":"使っています。","inUse":["s1","",7,"s2"]}"""), "")));
    }

    // An API connection reaches a browser with its name and model only, never as the default account; one whose api is
    // not as expected is left out, and the other accounts are kept as before (4rtofl/Gasho.Epic#715).
    [Fact]
    public void TestAnAPIConnectionIsKeptToItsNameAndModel()
    {
        static string @long(int n) => new('a', n);
        var accounts = machineAccountsOf(js("""
            {"claude": {"accounts": [
            	{"id": "home", "status": "available", "email": "a@example.com", "plan": "max", "default": true},
            	{"id": "local", "status": "available", "default": true, "email": "x@example.com", "plan": "max",
            		"api": {"name": "手元のモデル", "model": "qwen3-coder", "url": "https://api.example.com", "apiKey": "sk-fake", "key": "sk-fake"}},
            	{"id": "edge", "status": "available", "default": false, "api": {"name": "LONG64", "model": "LONG200"}},
            	{"id": "n0", "status": "available", "default": false, "api": {"name": "", "model": "m"}},
            	{"id": "n1", "status": "available", "default": false, "api": {"name": "LONG65", "model": "m"}},
            	{"id": "n2", "status": "available", "default": false, "api": {"name": "a\nb", "model": "m"}},
            	{"id": "n3", "status": "available", "default": false, "api": {"name": "n", "model": "LONG201"}},
            	{"id": "n4", "status": "available", "default": false, "api": {"name": "n", "model": "a\u0007b"}},
            	{"id": "n5", "status": "available", "default": false, "api": {"name": "n"}},
            	{"id": "n6", "status": "available", "default": false, "api": null},
            	{"id": "n7", "status": "available", "default": false, "api": "https://api.example.com"},
            	{"id": "u2", "status": "available", "email": "b@example.com", "default": false}
            ]}}
            """.Replace("LONG64", @long(64), StringComparison.Ordinal).Replace("LONG65", @long(65), StringComparison.Ordinal)
               .Replace("LONG200", @long(200), StringComparison.Ordinal).Replace("LONG201", @long(201), StringComparison.Ordinal)));
        string want = """{"claude":{"accounts":[""" +
            """{"default":true,"email":"a@example.com","id":"home","plan":"max","status":"available"},""" +
            """{"api":{"model":"qwen3-coder","name":"手元のモデル"},"default":false,"id":"local","status":"available"},""" +
            """{"api":{"model":"L200","name":"L64"},"default":false,"id":"edge","status":"available"},""".Replace("L200", @long(200), StringComparison.Ordinal).Replace("L64", @long(64), StringComparison.Ordinal) +
            """{"default":false,"email":"b@example.com","id":"u2","status":"available"}]}}""";
        Assert.Equal(want, s(accounts));
    }

    [Fact]
    public void TestTheUsageOfAnAccountIsKeptToWhatIsExpected()
    {
        foreach (var (text, want) in new Dictionary<string, bool>
        {
            ["""{"at":1}"""] = true,
            ["""{"at":1,"primary":{"percent":40,"minutes":300,"resetsAt":9},"secondary":{"percent":2},"plan":"plus"}"""] = true,
            ["{}"] = false,
            ["""{"at":1,"primary":{"minutes":300}}"""] = false,
            ["""{"at":1,"secondary":{"percent":4,"minutes":"x"}}"""] = false,
            ["""{"at":1,"plan":""}"""] = false,
        })
        {
            Assert.True(isCodexLimits(js(text)) == want, $"isCodexLimits({text})");
        }
        foreach (var (text, want) in new Dictionary<string, bool>
        {
            ["""{"at":1,"available":true,"models":[],"account":"u2"}"""] = true,
            ["""{"at":1,"available":true,"models":[],"account":""}"""] = false,
            ["""{"at":1,"available":true,"models":[],"account":7}"""] = false,
        })
        {
            Assert.True(isPlanUsage(js(text)) == want, $"isPlanUsage({text})");
        }
        foreach (var (agent, account, want) in new (object? Agent, object? Account, usageKey? Want)[]
        {
            (undefined, undefined, new usageKey("m", "claude", "")),
            ("claude", undefined, new usageKey("m", "claude", "")),
            ("codex", "x1", new usageKey("m", "codex", "x1")),
            ("antigravity", undefined, null),
            (undefined, "", null),
        })
        {
            var k = usageKeyOf("m", agent, account);
            Assert.True(k == want, $"usageKeyOf({fmt.V(agent)}, {fmt.V(account)}): {k}");
        }
    }
}
