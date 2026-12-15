// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/check_test.go: js, and TestJavaScriptChecks (the checks of js.go). The rest of check_test.go is in
// CheckTests.cs.

namespace Gasho.Hub.Tests.Relay;

using Gasho.Hub.Json;
using static Gasho.Hub.Relay.relay;

public sealed class JsTests
{
    /// <summary>A JSON value as the relay reads it.</summary>
    internal static object? js(string text) => json.Unmarshal(text);

    [Fact]
    public void TestJavaScriptChecks()
    {
        foreach (var (v, n, safe) in new (object? V, long N, bool Safe)[] { (3.0, 3, true), (3.5, 0, false), ("3", 0, false), (9007199254740992.0, 0, false) })
        {
            long? got = safeInteger(v);
            Assert.True((got ?? 0) == n && got.HasValue == safe, $"safeInteger({fmt.V(v)}): {got}");
        }
        Assert.True(truthy("x") && !truthy(0.0) && truthy(new Dictionary<string, object?>()) && !truthy(undefined) && !truthy(null) && !truthy(""), "truthy");
        Assert.True(jsLen("😀") == 2 && jsSlice("a😀b", 2) == "a" && jsSlice("a😀b", 3) == "a😀", "UTF-16 units");
        Assert.True(hasControl("a\nb") && !hasControl("a b") && hasControl("\u0085"), "hasControl");
        Assert.True(jsTrim("　 x \ufeff") == "x" && !hasSpace("a\u0085b"), "white space");
        foreach (var (v, want) in new (object? V, string Want)[] { (1.0, "1"), (1.5, "1.5"), (1e21, "1e+21"), (null, "null"), ("s", "s"), (true, "true") })
        {
            Assert.True(jsString(v) == want, $"String({fmt.V(v)}): {jsString(v)}");
        }
        Assert.True(jsString(new List<object?> { 1.0, null, "a" }) == "1,,a" && jsString(new Dictionary<string, object?>()) == "[object Object]", "String of an array or an object");
        var o = obj(("a", 1), ("b", undefined), ("c", null));
        Assert.True(o.Count == 2 && o["c"] is null, $"obj: {json.StringifyString(o)}");
        Assert.True(utf8.Decode(encode(new Dictionary<string, object?> { ["a"] = "<&>" })) == """{"a":"<&>"}""", "encode escapes HTML");
    }
}
