// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The relay's checks of what browsers and gasho-daemons send (hub.ts of the TypeScript gasho-hub, 4rtofl/Gasho.Legacy
// 3cbef57; src/relay/check.rs of the Rust one): the commands it relays, and what it keeps of what working servers
// tell. The words are its own.
//
// go/internal/relay/check.go. Go's (v, ok) is v, or null when it is not ok; a length Go counts in bytes (len of a
// string) is counted in UTF-8 bytes where a string not of ASCII can get to it.

namespace Gasho.Hub.Relay;

using System.Text;

public static partial class relay
{
    internal const int maxPath = 1024;
    internal const int maxRepo = 300;
    internal const int maxInput = 20_000;
    internal const int maxName = 60;
    internal const int maxSessionID = 100;
    internal const int maxEnds = 100;
    internal const int maxTaskID = 100;
    internal const int maxInputID = 100;
    internal const int maxPushed = 100;
    internal const int maxFilePath = 4096;
    internal const int maxWriteBytes = 1024 * 1024;
    internal const int maxFiles = 5;
    internal const int maxFilesBytes = 10 * 1024 * 1024;
    internal const int maxQuestions = 10;
    internal const int maxOptions = 20;
    internal const int maxAnswer = 4000;

    // An agent's list of models, and the effort levels of one of them.
    internal const int maxAgentModels = 50;
    internal const int maxAgentEfforts = 10;

    // The profiles a gasho-daemon launches sessions with, and the length of one.
    internal const int maxProfiles = 20;
    internal const int maxProfile = 40;

    internal static readonly string[] models = ["default", "opus", "fable", "sonnet", "haiku"];
    internal static readonly string[] efforts = ["low", "medium", "high", "xhigh", "max"];
    internal static readonly string[] features = ["model", "effort", "ultracode", "fast", "files"];
    internal static readonly string[] notifyKinds = ["done", "permission", "idle", "error"];

    /// <summary>The agents Gasho knows (AgentKind); antigravity is Antigravity CLI (`agy acp`, 4rtofl/Gasho.Epic#79),
    /// qwen is Qwen Code (`qwen --acp`, 4rtofl/Gasho.Epic#793).</summary>
    internal static readonly string[] agentKinds = ["claude", "codex", "antigravity", "qwen"];

    /// <summary>The settings a session can be launched with (session.launch's profile): "chat" for a chat that belongs
    /// to no folder (4rtofl/Gasho.Epic#176).</summary>
    internal static readonly string[] sessionProfiles = ["chat"];

    internal static readonly string[] agentStatuses = ["available", "loginRequired", "unknown"];

    /// <summary>What an agent can do (AgentInfo.operations); "chat" says gasho-daemon launches the agent as a chat
    /// (session.launch's profile "chat"), as it does Antigravity under just-chat-pickers (4rtofl/Gasho.Epic#649).
    /// </summary>
    internal static readonly string[] agentOperations =
        ["model", "effort", "ultracode", "fast", "files", "fork", "background", "skills", "shell", "chat"];

    internal static readonly string[] updateSteps = ["install", "check", "wait", "restart", "trial"];

    /// <summary>The names, for people, of the agents a session is launched with only on a gasho-daemon that says it can
    /// (AgentInfo.canLaunch): one that does not know the agent would launch Claude Code in its place.</summary>
    internal static readonly Dictionary<string, string> agentNames = new(StringComparer.Ordinal)
    {
        ["codex"] = "Codex",
        ["antigravity"] = "Antigravity",
        ["qwen"] = "Qwen Code",
    };

    /// <summary>What to do when a working server does not tell such an agent at all: it is not installed, or
    /// gasho-daemon is older than the agent.</summary>
    internal static readonly Dictionary<string, string> agentInstallHints = new(StringComparer.Ordinal)
    {
        ["codex"] = "Codex を入れて、gasho-daemon を更新してください。",
        ["antigravity"] = "agy を入れて、gasho-daemon を更新してください。",
        ["qwen"] = "Qwen Code を入れ、Beta 機能「Qwen Code」を On にして、gasho-daemon を更新してください。",
    };

    /// <summary>A string of the list.</summary>
    internal static bool oneOf(object? v, string[] list) => str(v) is string s && list.Contains(s);

    internal static bool isModel(object? v) => oneOf(v, models);

    internal static bool isEffort(object? v) => oneOf(v, efforts);

    static bool allDigits(string s)
    {
        foreach (char c in s)
        {
            if (c is < '0' or > '9')
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>^\d{1,9}\.\d{1,9}\.\d{1,9}$.</summary>
    internal static bool isVersion(string s)
    {
        var parts = s.Split('.');
        if (parts.Length != 3)
        {
            return false;
        }
        foreach (var p in parts)
        {
            if (p.Length is < 1 or > 9 || !allDigits(p))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>An agent's version: x.y.z, with a pre-release after it.</summary>
    internal static bool isAgentVersion(string s)
    {
        string core = s, rest = "";
        bool cut = false;
        int i = s.AsSpan().IndexOfAny('-', '+');
        if (i >= 0)
        {
            (core, rest, cut) = (s[..i], s[(i + 1)..], true);
        }
        if (!isVersion(core))
        {
            return false;
        }
        if (!cut)
        {
            return true;
        }
        if (rest.Length is < 1 or > 40)
        {
            return false;
        }
        foreach (char c in rest)
        {
            if (!isAlnum(c) && c != '.' && c != '+' && c != '-')
            {
                return false;
            }
        }
        return true;
    }

    static bool isAlnum(char c) => c is >= '0' and <= '9' or >= 'a' and <= 'z' or >= 'A' and <= 'Z';

    /// <summary>^[A-Za-z0-9][A-Za-z0-9._:/@+()-]{0,99}$: the id of a model of an agent's list ("gpt-5.6-luna"; Qwen Code's
    /// end in its auth type in parentheses, "qwen3-coder(openai)").</summary>
    internal static bool isAgentModel(object? v)
    {
        if (str(v) is not string s || s.Length is < 1 or > 100 || !isAlnum(s[0]))
        {
            return false;
        }
        for (int i = 1; i < s.Length; i++)
        {
            if (!isAlnum(s[i]) && !"._:/@+()-".Contains(s[i]))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>^[a-z][a-z0-9_-]{0,31}$: an effort level as an agent names it ("xhigh").</summary>
    internal static bool isAgentEffort(object? v)
    {
        if (str(v) is not string s || s.Length is < 1 or > 32 || s[0] is < 'a' or > 'z')
        {
            return false;
        }
        for (int i = 1; i < s.Length; i++)
        {
            if (!(s[i] is >= 'a' and <= 'z' or >= '0' and <= '9' or '_' or '-'))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>An agent's list of models, kept to the models that are as expected.</summary>
    internal static object? agentModelsOf(object? v)
    {
        if (array(v) is not { } list)
        {
            return undefined;
        }
        var kept = new List<object?>();
        foreach (var m in list)
        {
            string? name = str(get(m, "name"));
            var raw = array(get(m, "efforts"));
            if (kept.Count == maxAgentModels || !isAgentModel(get(m, "id")) || name is null || jsLen(name) < 1 ||
                jsLen(name) > 60 || raw is null)
            {
                continue;
            }
            var efforts = new List<object?>();
            foreach (var e in raw)
            {
                if (isAgentEffort(e) && !efforts.Contains(e) && efforts.Count < maxAgentEfforts)
                {
                    efforts.Add(e);
                }
            }
            var model = new Dictionary<string, object?>(StringComparer.Ordinal)
            {
                ["id"] = get(m, "id"),
                ["name"] = name,
                ["efforts"] = efforts,
            };
            if (get(m, "defaultEffort") is var d && isAgentEffort(d))
            {
                model["defaultEffort"] = d;
            }
            kept.Add(model);
        }
        return kept;
    }

    /// <summary>^[a-z][a-z0-9-]{1,31}$: a plugin's id (the plugin a command came from).</summary>
    internal static bool isPluginID(string s)
    {
        if (s.Length is < 2 or > 32 || s[0] is < 'a' or > 'z')
        {
            return false;
        }
        for (int i = 1; i < s.Length; i++)
        {
            if (!(s[i] is >= 'a' and <= 'z' or >= '0' and <= '9' or '-'))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>Whether a gasho-daemon's version is at least major.minor.</summary>
    internal static bool versionAtLeast(string version, long major, long minor)
    {
        var parts = version.Split('.');
        long a = 0, b = 0;
        if (parts.Length > 0)
        {
            a = parseInt(parts[0]);
        }
        if (parts.Length > 1)
        {
            b = parseInt(parts[1]);
        }
        return a > major || (a == major && b >= minor);
    }

    /// <summary>Number.parseInt(n, 10) || 0.</summary>
    internal static long parseInt(string s)
    {
        s = jsTrimStart(s);
        long sign = 1;
        if (s.StartsWith('-'))
        {
            (sign, s) = (-1, s[1..]);
        }
        else
        {
            s = strings.TrimPrefix(s, "+");
        }
        int end = 0;
        while (end < s.Length && s[end] is >= '0' and <= '9')
        {
            end++;
        }
        // strconv.ParseInt of the digits: nothing, or what does not fit, is 0.
        return end == 0 || strconv.ParseInt(s[..end]) is not { } n ? 0 : sign * n;
    }

    /// <summary>Whether version (x.y.z) comes after than; an unknown version does not.</summary>
    internal static bool versionAfter(string version, long[] than)
    {
        if (!isVersion(version))
        {
            return false;
        }
        var parts = version.Split('.');
        for (int i = 0; i < parts.Length; i++)
        {
            long v = long.Parse(parts[i], System.Globalization.CultureInfo.InvariantCulture);
            if (v != than[i])
            {
                return v > than[i];
            }
        }
        return false;
    }

    /// <summary>What a gasho-daemon that does not list its features (older than 0.6.0) can do with an input; Go's nil
    /// is an empty list.</summary>
    internal static List<string> legacyFeatures(string daemonVersion) =>
        versionAtLeast(daemonVersion, 0, 5) ? ["model", "files"] : [];

    /// <summary>The agents a gasho-daemon says it found, kept to what is expected.</summary>
    internal static object? agentsOf(object? u)
    {
        if (u is not (Dictionary<string, object?> or List<object?>))
        {
            return undefined;
        }
        var agents = new Dictionary<string, object?>(StringComparer.Ordinal);
        foreach (var kind in agentKinds)
        {
            var a = get(u, kind);
            if (!truthy(a))
            {
                continue;
            }
            var status = get(a, "status");
            if (!oneOf(status, agentStatuses))
            {
                continue;
            }
            var info = new Dictionary<string, object?>(StringComparer.Ordinal) { ["status"] = status };
            if (str(get(a, "version")) is string v && isAgentVersion(v))
            {
                info["version"] = v;
            }
            if (isTrue(get(a, "canLaunch")))
            {
                info["canLaunch"] = true;
            }
            if (array(get(a, "operations")) is { } ops)
            {
                var seen = new List<object?>();
                foreach (var o in ops)
                {
                    if (oneOf(o, agentOperations) && !seen.Contains(o))
                    {
                        seen.Add(o);
                    }
                }
                info["operations"] = seen;
            }
            if (agentModelsOf(get(a, "models")) is var agentModels && defined(agentModels))
            {
                info["models"] = agentModels;
            }
            agents[kind] = info;
        }
        return agents;
    }

    internal const double trialMaxMs = 3_600_000.0;
    internal const string daemonInstallCommand = "curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh";
    internal const string updateTooOld = "この working server の gasho-daemon は古いため、Gasho からは更新できません。working server で curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh を実行してください。";
    internal const string updateRenamed = "この working server の gasho-daemon は、パッケージの名前が変わる前の版のため、Gasho からは更新できません。working server でこのコマンドを一度実行してください。これからは Gasho から更新できます。";

    internal static readonly long[] lastBeforeRename = [0, 21, 1];

    /// <summary>What a gasho-daemon says about updating it, kept to what is expected.</summary>
    internal static object? updateInfoOf(object? u)
    {
        if (u is not (Dictionary<string, object?> or List<object?>))
        {
            return undefined;
        }
        object? text(object? v, int max) => str(v) is string s && s != "" ? jsSlice(s, max) : undefined;
        object? version(object? v) => str(v) is string s && isVersion(s) ? s : undefined;
        object? at(object? v) => finite(v) is not null ? v : undefined;
        object? sub(string k)
        {
            var v = get(u, k);
            return v is null || !defined(v) ? new Dictionary<string, object?>(StringComparer.Ordinal) : v;
        }
        object? p = sub("progress"), f = sub("failed"), b = sub("rolledBack");
        var installed = new List<object?>();
        if (array(get(u, "installed")) is { } list)
        {
            foreach (var v in list)
            {
                if (defined(version(v)) && installed.Count < 50)
                {
                    installed.Add(v);
                }
            }
        }
        object? progress = undefined, failed = undefined, rolledBack = undefined;
        object? step = undefined;
        if (oneOf(get(p, "step"), updateSteps))
        {
            step = get(p, "step");
        }
        {
            object? v = version(get(p, "version")), a = at(get(p, "at"));
            if (defined(v) && defined(step) && defined(a))
            {
                progress = new Dictionary<string, object?>(StringComparer.Ordinal) { ["version"] = v, ["step"] = step, ["at"] = a };
            }
        }
        {
            object? v = version(get(f, "version")), e = text(get(f, "error"), 2000), a = at(get(f, "at"));
            if (defined(v) && defined(e) && defined(a))
            {
                failed = new Dictionary<string, object?>(StringComparer.Ordinal) { ["version"] = v, ["error"] = e, ["at"] = a };
            }
        }
        {
            object? from = version(get(b, "from")), to = version(get(b, "to")), a = at(get(b, "at"));
            if (defined(from) && defined(to) && defined(a))
            {
                rolledBack = obj(("from", from), ("to", to), ("error", text(get(b, "error"), 2000)), ("at", a));
            }
        }
        object? trial = undefined;
        if (number(get(u, "trialMs")) is double t && t > 0 && t <= trialMaxMs)
        {
            trial = get(u, "trialMs");
        }
        object? inst = undefined;
        if (installed.Count > 0)
        {
            inst = installed;
        }
        return obj(
            ("canUpdate", isTrue(get(u, "canUpdate"))),
            ("reason", text(get(u, "reason"), 500)),
            ("command", text(get(u, "command"), 300)),
            ("installed", inst),
            ("previous", version(get(u, "previous"))),
            ("progress", progress),
            ("failed", failed),
            ("rolledBack", rolledBack),
            ("trialMs", trial));
    }

    /// <summary>What a gasho-daemon of daemonVersion says about updating it; one from before the package was renamed
    /// is told to be moved by hand.</summary>
    internal static object? updateInfoFor(string daemonVersion, object? u)
    {
        var info = updateInfoOf(u);
        if (info is not Dictionary<string, object?> m || versionAfter(daemonVersion, lastBeforeRename))
        {
            return info;
        }
        m["canUpdate"] = false;
        m["reason"] = updateRenamed;
        m["command"] = daemonInstallCommand;
        m.Remove("installed");
        m.Remove("previous");
        return m;
    }

    /// <summary>Checks a path inside a session's folder: an error message, or "".</summary>
    internal static string filePathError(object? v, bool file)
    {
        if (str(v) is not string p || jsLen(p) > maxFilePath || p.Contains('\0'))
        {
            return "パスの指定が正しくありません。";
        }
        if (p == "")
        {
            return file ? "ファイルを指定してください。" : "";
        }
        if (p.StartsWith('/'))
        {
            return "セッションのフォルダーの中のパスを指定してください。";
        }
        foreach (var s in p.Split('/'))
        {
            if (s is "" or "." or "..")
            {
                return "セッションのフォルダーの中のパスを指定してください。";
            }
        }
        return "";
    }

    /// <summary>Checks a session's name: an error message, or "" when it is fine (or left out where not required).
    /// </summary>
    internal static string nameError(object? name, bool required)
    {
        if (!defined(name) && !required)
        {
            return "";
        }
        if (str(name) is not string n || jsTrim(n) == "")
        {
            return "名前を入れてください。";
        }
        if (jsLen(jsTrim(n)) > maxName)
        {
            return $"名前は{maxName}文字までです。";
        }
        if (hasControl(n))
        {
            return "名前に改行や制御文字は使えません。";
        }
        return "";
    }

    /// <summary>The name given to a worktree: "" to take it away, or an error message.</summary>
    internal static (string Name, string Error) worktreeNameOf(object? name)
    {
        if (!defined(name))
        {
            return ("", "");
        }
        if (str(name) is not string n)
        {
            return ("", "名前が正しくありません。");
        }
        string trimmed = jsTrim(n);
        if (jsLen(trimmed) > maxName)
        {
            return ("", $"名前は{maxName}文字までです。");
        }
        if (hasControl(trimmed))
        {
            return ("", "名前に改行や制御文字は使えません。");
        }
        return (trimmed, "");
    }

    /// <summary>Checks an absolute path on a working server: an error message, or "".</summary>
    internal static string folderError(object? dir) =>
        str(dir) is string d && d.StartsWith('/') && jsLen(d) <= maxPath && !hasControl(d) ? "" : "フォルダーを絶対パスで指定してください。";

    internal static string folderNameError(object? v)
    {
        if (str(v) is not string name || name == "")
        {
            return "フォルダーの名前を入れてください。";
        }
        if (name != jsTrim(name))
        {
            return "フォルダーの名前の前後に空白は使えません。";
        }
        if (name is "." or ".." || name.Contains('/') || name.StartsWith('-') || hasControl(name))
        {
            return "このフォルダーの名前は使えません。";
        }
        if (Encoding.UTF8.GetByteCount(name) > 255)
        {
            return "フォルダーの名前が長すぎます。";
        }
        return "";
    }

    internal static string answersError(object? answers)
    {
        const string wrong = "質問への答えが正しくありません。";
        if (array(answers) is not { } list || list.Count == 0 || list.Count > maxQuestions)
        {
            return wrong;
        }
        foreach (var a in list)
        {
            if (array(get(a, "picked")) is not { } picked || picked.Count > maxOptions)
            {
                return wrong;
            }
            foreach (var k in picked)
            {
                if (safeInteger(k) is not { } n || n < 0 || n >= maxOptions)
                {
                    return wrong;
                }
            }
            var text = get(a, "text");
            string? t = str(text);
            if (defined(text) && t is null)
            {
                return wrong;
            }
            if (t is not null && jsLen(t) > maxAnswer)
            {
                return $"答えは{maxAnswer}文字までです。";
            }
        }
        return "";
    }

    /// <summary>How an answer to a permission request is recorded (r: the request, undefined when it is not known).
    /// </summary>
    internal static string answerSummary(object? cmd, object? r)
    {
        string decision = strOr(get(cmd, "decision"));
        string message = str(get(cmd, "message")) is string m ? jsTrim(m) : "";
        var answers = get(cmd, "answers");
        if (array(get(r, "questions")) is { } questions && decision != "deny" && answers is not null && defined(answers))
        {
            var parts = new List<string>(questions.Count);
            for (int i = 0; i < questions.Count; i++)
            {
                var q = questions[i];
                object? a = undefined;
                if (array(answers) is { } list && i < list.Count)
                {
                    a = list[i];
                }
                var chosen = new List<string>();
                if (array(get(a, "picked")) is { } picked)
                {
                    foreach (var k in picked)
                    {
                        string label = "?";
                        if (safeInteger(k) is { } n && n >= 0 && array(get(q, "options")) is { } options && n < options.Count &&
                            str(get(options[(int)n], "label")) is string l)
                        {
                            label = l;
                        }
                        chosen.Add(label);
                    }
                }
                if (str(get(a, "text")) is string t && jsTrim(t) != "")
                {
                    chosen.Add(jsTrim(t));
                }
                var header = get(q, "header");
                if (header is null || !defined(header))
                {
                    header = get(q, "question");
                }
                parts.Add(jsString(header) + " → " + string.Join(", ", chosen));
            }
            return jsSlice("[answer] " + string.Join(" / ", parts), 300);
        }
        if (defined(r) && defined(get(r, "plan")))
        {
            string summary = strOr(get(r, "summary"));
            if (decision != "deny")
            {
                return jsSlice(jsTrim("[approve] " + summary), 300);
            }
            if (message != "")
            {
                return jsSlice("[revise] " + message, 300);
            }
        }
        string what = "";
        if (defined(r))
        {
            string summary = "";
            if (get(r, "summary") is var s && s is not null && defined(s))
            {
                summary = jsString(s);
            }
            what = jsTrim(jsString(get(r, "toolName")) + " " + summary);
        }
        if (message != "")
        {
            message = " — " + message;
        }
        return jsSlice(jsTrim("[" + decision + "] " + what + message), 300);
    }

    const string base64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

    /// <summary>^[A-Za-z0-9+/]*={0,2}$.</summary>
    internal static bool isBase64(string s)
    {
        string body = s.TrimEnd('=');
        if (s.Length - body.Length > 2)
        {
            return false;
        }
        foreach (char c in body)
        {
            if (!base64Alphabet.Contains(c))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>The size of the data a base64 string holds.</summary>
    internal static int base64Bytes(string data)
    {
        int n = Encoding.UTF8.GetByteCount(data) * 3 / 4;
        if (data.EndsWith("==", StringComparison.Ordinal))
        {
            return n - 2;
        }
        if (data.EndsWith('='))
        {
            return n - 1;
        }
        return n;
    }

    /// <summary>The tokens of one day.</summary>
    internal readonly record struct tokenDay(string Day, long Tokens);

    /// <summary>The days a working server told, without what cannot be one: at most the last 400. Go's nil is an empty
    /// list.</summary>
    internal static List<tokenDay> tokenDaysOf(object? v)
    {
        var days = new List<tokenDay>();
        if (array(v) is not { } list)
        {
            return days;
        }
        foreach (var d in list)
        {
            if (array(d) is not { } pair || pair.Count < 2)
            {
                continue;
            }
            if (str(pair[0]) is not string day || !isDay(day))
            {
                continue;
            }
            if (safeInteger(pair[1]) is not { } tokens || tokens < 0)
            {
                continue;
            }
            days.Add(new tokenDay(day, tokens));
        }
        if (days.Count > 400)
        {
            days = days[^400..];
        }
        return days;
    }

    /// <summary>^\d{4}-\d{2}-\d{2}$.</summary>
    static bool isDay(string s)
    {
        if (s.Length != 10)
        {
            return false;
        }
        for (int i = 0; i < 10; i++)
        {
            char c = s[i];
            if (i is 4 or 7)
            {
                if (c != '-')
                {
                    return false;
                }
            }
            else if (c is < '0' or > '9')
            {
                return false;
            }
        }
        return true;
    }

    internal static bool isWindow(object? w)
    {
        if (!defined(w))
        {
            return false;
        }
        if (finite(get(w, "percent")) is null)
        {
            return false;
        }
        var r = get(w, "resetsAt");
        return !defined(r) || finite(r) is not null;
    }

    /// <summary>Whether a working server's plan usage has what the browsers read of it.</summary>
    internal static bool isPlanUsage(object? u)
    {
        if (!defined(u))
        {
            return false;
        }
        if (number(get(u, "at")) is null)
        {
            return false;
        }
        if (!isBool(get(u, "available")))
        {
            return false;
        }
        foreach (var k in (string[])["fiveHour", "sevenDay", "sevenDaySonnet"])
        {
            if (get(u, k) is var w && defined(w) && !isWindow(w))
            {
                return false;
            }
        }
        if (get(u, "account") is var a && defined(a) && idOf(a, maxAccountID) is null)
        {
            return false;
        }
        if (array(get(u, "models")) is not { } list || list.Count > 20)
        {
            return false;
        }
        foreach (var m in list)
        {
            if (!isWindow(m) || str(get(m, "name")) is not string n || jsLen(n) < 1 || jsLen(n) > 40)
            {
                return false;
            }
        }
        return true;
    }

    internal static bool isMemory(object? m) =>
        finite(get(m, "total")) is double total && finite(get(m, "used")) is double used && total > 0 && used >= 0 && used <= total;

    /// <summary>A working server's sessions without those that lack what the browsers read of every session, and how
    /// many it left out: a browser draws the whole sidebar from them, so one such session would stop it drawing
    /// anything (4rtofl/Gasho.Epic#46). Null when they are not a list (Go's ok false).</summary>
    internal static (List<object?> Kept, int LeftOut)? sessionsOf(object? v)
    {
        if (array(v) is not { } list)
        {
            return null;
        }
        var kept = new List<object?>(list.Count);
        foreach (var s in list)
        {
            if (isSession(s))
            {
                kept.Add(s);
            }
        }
        return (kept, list.Count - kept.Count);
    }

    /// <summary>A session with its id and folder and, when it is in a worktree, the worktree's folder and repository.
    /// The other fields protocol requires are not checked: an older gasho-daemon may leave them out.</summary>
    internal static bool isSession(object? s) =>
        isObject(s) && str(get(s, "sessionId")) is not null && str(get(s, "cwd")) is not null && isSessionWorktree(get(s, "worktree"));

    static bool isSessionWorktree(object? w)
    {
        if (w is null || !defined(w))
        {
            return true;
        }
        bool path = str(get(w, "path")) is not null;
        bool repo = str(get(w, "repo")) is not null;
        var branch = get(w, "branch");
        bool named = str(branch) is not null;
        return isObject(w) && path && repo && (named || branch is null || !defined(branch));
    }

    /// <summary>Entries of a conversation without those that lack what the browsers read of every entry, and how many
    /// it left out: a browser reads every entry loaded to draw any of them. What is not a list is kept as it is.
    /// </summary>
    internal static (object? Entries, int LeftOut) transcriptEntriesOf(object? v)
    {
        if (array(v) is not { } list)
        {
            return (v, 0);
        }
        var kept = new List<object?>(list.Count);
        foreach (var e in list)
        {
            if (isTranscriptEntry(e))
            {
                kept.Add(e);
            }
        }
        return (kept, list.Count - kept.Count);
    }

    /// <summary>An entry with its uuid, its role and its blocks, each block of a type (a text block with its text).
    /// </summary>
    internal static bool isTranscriptEntry(object? e)
    {
        bool uuid = str(get(e, "uuid")) is not null;
        bool role = str(get(e, "role")) is not null;
        if (array(get(e, "blocks")) is not { } blocks || !isObject(e) || !uuid || !role)
        {
            return false;
        }
        foreach (var b in blocks)
        {
            if (str(get(b, "type")) is not string t || !isObject(b))
            {
                return false;
            }
            if (t == "text" && str(get(b, "text")) is null)
            {
                return false;
            }
        }
        return true;
    }

    internal static bool isHookEvent(object? e) =>
        isObject(e) && str(get(e, "sessionId")) is not null && str(get(e, "event")) is not null && finite(get(e, "at")) is not null;

    /// <summary>The features of an input a working server's gasho-daemon handles.</summary>
    internal static object? featuresOf(object? v)
    {
        if (array(v) is not { } list)
        {
            return undefined;
        }
        var seen = new List<object?>();
        foreach (var f in list)
        {
            if (oneOf(f, features) && !seen.Contains(f))
            {
                seen.Add(f);
            }
        }
        return seen;
    }

    /// <summary>The profiles a gasho-daemon launches sessions with (capabilities' profiles), each once: the strings of
    /// the list, those this Gasho server does not know too (a browser may), or undefined for what is not a list.
    /// </summary>
    internal static object? profilesOf(object? v)
    {
        if (array(v) is not { } list)
        {
            return undefined;
        }
        var seen = new List<object?>();
        foreach (var p in list)
        {
            if (str(p) is string s && s != "" && jsLen(s) <= maxProfile && seen.Count < maxProfiles && !seen.Contains(p))
            {
                seen.Add(s);
            }
        }
        return seen;
    }

    /// <summary>The strings of a list.</summary>
    internal static List<string> stringsOf(object? v)
    {
        var output = new List<string>();
        foreach (var x in array(v) ?? [])
        {
            if (str(x) is string s)
            {
                output.Add(s);
            }
        }
        return output;
    }

    static string viaError(object? cmd)
    {
        var via = get(cmd, "via");
        if (!defined(via))
        {
            return "";
        }
        if (str(via) is string s && isPluginID(s))
        {
            return "";
        }
        return "送ったプラグインの指定が正しくありません。";
    }

    static bool isSHA(string s)
    {
        if (s.Length is < 7 or > 40)
        {
            return false;
        }
        foreach (char c in s)
        {
            if (!(c is >= '0' and <= '9' or >= 'a' and <= 'f' or >= 'A' and <= 'F'))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>/^\s*\/&lt;word&gt;(?=\s|$)/i (word is of ASCII letters).</summary>
    static bool startsWithCommand(string text, string word)
    {
        string start = jsTrimStart(text);
        if (!start.StartsWith('/'))
        {
            return false;
        }
        string rest = start[1..];
        // strings.EqualFold of the first len(word) bytes: only ASCII letters can match those of word.
        if (rest.Length < word.Length)
        {
            return false;
        }
        for (int i = 0; i < word.Length; i++)
        {
            char c = rest[i];
            if (c != word[i] && !(c is >= 'A' and <= 'Z' && (char)(c + 32) == word[i]))
            {
                return false;
            }
        }
        string after = rest[word.Length..];
        return after == "" || isJSSpace(after[0]);
    }

    /// <summary>/^\s*\/effort\s+ultracode\s+(on|off)\s*$/i.</summary>
    static bool isEffortUltracode(string text)
    {
        var words = new List<string>();
        int i = 0;
        while (i < text.Length)
        {
            while (i < text.Length && isJSSpace(text[i]))
            {
                i++;
            }
            int start = i;
            while (i < text.Length && !isJSSpace(text[i]))
            {
                i++;
            }
            if (i > start)
            {
                words.Add(text[start..i]);
            }
        }
        if (!jsTrimStart(text).StartsWith('/') || words.Count != 3)
        {
            return false;
        }
        string w(int k) => strings.ToLower(words[k]);
        return w(0) == "/effort" && w(1) == "ultracode" && (w(2) == "on" || w(2) == "off");
    }

    /// <summary>A string that starts with / and is at most max long.</summary>
    static bool absolute(object? v, int max) => str(v) is string s && s.StartsWith('/') && jsLen(s) <= max;

    /// <summary>Checks a command from a browser: an error message, or "".</summary>
    internal static string validateCommand(object? cmd)
    {
        // "sessionId" in cmd: any command that names a session names it rightly.
        if (get(cmd, "sessionId") is var sid && defined(sid))
        {
            if (str(sid) is not string s || s == "" || jsLen(s) > maxSessionID)
            {
                return "セッションの指定が正しくありません。";
            }
        }
        object? v(string k) => get(cmd, k);
        bool has(string k) => defined(v(k));
        if (isAccountCommand(strOr(v("type"))))
        {
            return validateAccountCommand(cmd);
        }
        if (isAutomationCommand(strOr(v("type"))))
        {
            return validateAutomationCommand(cmd);
        }
        switch (strOr(v("type")))
        {
            case "screen.grant" or "screen.revoke":
                if (!has("sessionId"))
                {
                    return "セッションの指定が正しくありません。";
                }
                if (str(v("device")) is not string device || device == "" || jsLen(device) > 100)
                {
                    return "Senju の指定が正しくありません。";
                }
                if (strOr(v("type")) == "screen.grant" && !oneOf(v("level"), screenLevels))
                {
                    return "段の指定が正しくありません（view か operate）。";
                }
                return "";
            case "session.launch":
                if (!absolute(v("cwd"), 1024))
                {
                    return "フォルダーを絶対パスで指定してください。";
                }
                if (has("name") && (str(v("name")) is not string n || jsLen(n) > 60))
                {
                    return "名前は60文字までです。";
                }
                if (has("trust") && !isBool(v("trust")))
                {
                    return "信頼の指定が正しくありません。";
                }
                if (has("agent") && !oneOf(v("agent"), agentKinds))
                {
                    return "エージェントの指定が正しくありません。";
                }
                // Qwen Code also takes "none": thinking off (4rtofl/Gasho.Epic#793).
                if (has("effort") && !isEffort(v("effort")) && !(strOr(v("agent")) == "qwen" && strOr(v("effort")) == "none"))
                {
                    return "Effort の指定が正しくありません。";
                }
                if (has("model") && !isModel(v("model")))
                {
                    return "モデルの指定が正しくありません。";
                }
                if (has("profile") && !oneOf(v("profile"), sessionProfiles))
                {
                    return "起動の設定の指定が正しくありません。";
                }
                return sessionAccountError(cmd);
            case "folder.create":
                {
                    string e = folderError(v("parent"));
                    return e != "" ? e : folderNameError(v("name"));
                }
            case "repo.clone":
                {
                    if (str(v("repo")) is not string repo || jsTrim(repo) == "")
                    {
                        return "clone するリポジトリを入れてください。";
                    }
                    if (jsLen(repo) > maxRepo || hasSpace(repo) || hasControl(repo) || repo.StartsWith('-'))
                    {
                        return "リポジトリの指定が正しくありません。";
                    }
                    string e = folderError(v("parent"));
                    if (e != "")
                    {
                        return e;
                    }
                    return !has("name") ? "" : folderNameError(v("name"));
                }
            case "session.input":
                return validateInput(cmd);
            case "session.remove":
                return viaError(cmd);
            case "session.resume":
                return sessionAccountError(cmd);
            case "session.interrupt" or "session.wake" or "session.skills":
                return "";
            case "session.cancelInput":
                if (str(v("inputId")) is not string input || input == "" || jsLen(input) > maxInputID)
                {
                    return "取り消す指示の指定が正しくありません。";
                }
                return "";
            case "session.end":
                {
                    var ids = array(v("sessionIds"));
                    bool ok = ids is not null && ids.Count > 0 && ids.Count <= maxEnds;
                    foreach (var id in ids ?? [])
                    {
                        if (str(id) is not string s || s == "" || jsLen(s) > maxSessionID)
                        {
                            ok = false;
                        }
                    }
                    return ok ? "" : "会話の指定が正しくありません。";
                }
            case "session.stopTask":
                if (has("taskId") && (str(v("taskId")) is not string task || task == "" || jsLen(task) > maxTaskID))
                {
                    return "タスクの指定が正しくありません。";
                }
                return "";
            case "session.history":
                if (!absolute(v("cwd"), 1024))
                {
                    return "フォルダーを絶対パスで指定してください。";
                }
                if (has("subfolders") && !isBool(v("subfolders")))
                {
                    return "中のフォルダーの指定が正しくありません。";
                }
                return "";
            case "repo.cloneable":
                return "";
            case "repo.register" or "repo.unregister":
                return absolute(v("path"), 1024) ? "" : "フォルダーを絶対パスで指定してください。";
            case "session.rename":
                return nameError(v("name"), true);
            case "session.pin":
                if (!has("sessionId"))
                {
                    return "セッションの指定が正しくありません。";
                }
                if (!isBool(v("pinned")))
                {
                    return "固定の指定が正しくありません。";
                }
                return "";
            case "session.fork":
                {
                    string e = nameError(v("name"), false);
                    return e != "" ? e : sessionAccountError(cmd);
                }
            case "permission.answer":
                if (str(v("permissionId")) is not string permission || permission == "" || jsLen(permission) > 100)
                {
                    return "確認の指定が正しくありません。";
                }
                if (!oneOf(v("decision"), ["allow", "always", "deny"]))
                {
                    return "答えの指定が正しくありません。";
                }
                if (has("answers") && answersError(v("answers")) is var answers && answers != "")
                {
                    return answers;
                }
                if (has("mode") && !oneOf(v("mode"), ["auto", "default"]))
                {
                    return "計画を承認したあとの進め方の指定が正しくありません。";
                }
                if (has("message") && (str(v("message")) is not string message || jsLen(message) > maxInput))
                {
                    return $"伝えることは{maxInput}文字までです。";
                }
                return "";
            case "daemon.update":
                return str(v("version")) is string version && isVersion(version) ? "" : "版の指定が正しくありません。";
            case "worktree.remove":
                {
                    if (!absolute(v("path"), maxPath))
                    {
                        return "worktree のフォルダーを絶対パスで指定してください。";
                    }
                    if (has("branch") && (str(v("branch")) is not string b || b == "" || jsLen(b) > 250 || b.StartsWith('-') ||
                        hasSpace(b) || hasControl(b)))
                    {
                        return "ブランチの指定が正しくありません。";
                    }
                    if (has("force") && !isBool(v("force")))
                    {
                        return "force の指定が正しくありません。";
                    }
                    if (has("pushed"))
                    {
                        var list = array(v("pushed"));
                        bool ok = list is not null && list.Count <= maxPushed;
                        foreach (var c in list ?? [])
                        {
                            if (str(c) is not string s || !isSHA(s))
                            {
                                ok = false;
                            }
                        }
                        if (!ok)
                        {
                            return "push 済みとして数える commit の指定が正しくありません。";
                        }
                    }
                    return viaError(cmd);
                }
            case "file.write":
                {
                    string e = filePathError(v("path"), true);
                    if (e != "")
                    {
                        return e;
                    }
                    if (str(v("content")) is not string content)
                    {
                        return "ファイルの中身が正しくありません。";
                    }
                    if (Encoding.UTF8.GetByteCount(content) > maxWriteBytes)
                    {
                        return $"保存できるのは {maxWriteBytes / 1024 / 1024}MB までです。";
                    }
                    if (has("baseHash"))
                    {
                        bool ok = str(v("baseHash")) is string h && h.Length == 64;
                        if (ok)
                        {
                            foreach (char c in (string)v("baseHash")!)
                            {
                                if (!(c is >= '0' and <= '9' or >= 'a' and <= 'f'))
                                {
                                    ok = false;
                                    break;
                                }
                            }
                        }
                        if (!ok)
                        {
                            return "ファイルの版の指定が正しくありません。";
                        }
                    }
                    if (has("create") && !isBool(v("create")))
                    {
                        return "作成の指定が正しくありません。";
                    }
                    return "";
                }
        }
        return "不明な命令です。";
    }

    static string validateInput(object? cmd)
    {
        object? v(string k) => get(cmd, k);
        bool has(string k) => defined(v(k));
        object? files = new List<object?>();
        if (v("files") is var f && f is not null && defined(f))
        {
            files = f;
        }
        if (str(v("text")) is not string text || array(files) is not { } list)
        {
            return "入力が正しくありません。";
        }
        if (jsTrim(text) == "" && list.Count == 0)
        {
            return "入力が空です。";
        }
        if (jsLen(text) > maxInput)
        {
            return $"入力が長すぎます（{maxInput} 文字まで）。";
        }
        if (has("model") && !isModel(v("model")))
        {
            return "モデルの指定が正しくありません。";
        }
        if (has("effort") && !isEffort(v("effort")))
        {
            return "Effort の指定が正しくありません。";
        }
        if (has("ultracode") && !isBool(v("ultracode")))
        {
            return "Ultracode の指定が正しくありません。";
        }
        if (has("fast") && !isBool(v("fast")))
        {
            return "Fast の指定が正しくありません。";
        }
        if (has("agentModel") && !isAgentModel(v("agentModel")))
        {
            return "モデルの指定が正しくありません。";
        }
        if (has("agentEffort") && !isAgentEffort(v("agentEffort")))
        {
            return "Effort の指定が正しくありません。";
        }
        if (has("via") && (str(v("via")) is not string via || !isPluginID(via)))
        {
            return "送ったプラグインの指定が正しくありません。";
        }
        if (startsWithCommand(text, "model"))
        {
            return "モデルは、入力欄のモデルの選択で切り替えてください。/model で切り替えると、これから始めるすべてのセッションの既定のモデルも変わります。";
        }
        if (startsWithCommand(text, "effort") && !isEffortUltracode(text))
        {
            return "Effort は、入力欄の Effort のボタンで切り替えてください。/effort で切り替えると、これから始めるすべてのセッションの既定の Effort も変わります（/effort ultracode on と off は、このセッションだけなので送れます）。";
        }
        // /fast is refused with or without on|off: Fast is switched by the tools button of the prompt input, for this
        // session only, and told when it could not be (as gasho-daemon's refused_command does, 4rtofl/Gasho.Epic#780).
        if (startsWithCommand(text, "fast"))
        {
            return "Fast は、入力欄のツールのボタンで切り替えてください。ツールのボタンなら、このセッションだけに効き、切り替えられなかったときも知らせます。";
        }
        string trimmedStart = jsTrimStart(text);
        if (trimmedStart.StartsWith('!'))
        {
            if (jsTrim(trimmedStart[1..]) == "")
            {
                return "「!」のあとに、実行するコマンドを入れてください。";
            }
            if (list.Count > 0)
            {
                return "シェルのコマンド（「!」で始まる入力）には、ファイルを添付できません。";
            }
        }
        if (list.Count > maxFiles)
        {
            return $"添付できるファイルは {maxFiles} 個までです。";
        }
        long total = 0;
        foreach (var file in list)
        {
            if (str(get(file, "name")) is not string n || n == "" || jsLen(n) > 255)
            {
                return "ファイル名が正しくありません。";
            }
            if (str(get(file, "data")) is not string data || jsLen(data) % 4 != 0 || !isBase64(data))
            {
                return "ファイルの中身が正しくありません。";
            }
            total += base64Bytes(data);
        }
        if (total > maxFilesBytes)
        {
            return $"添付できるのは、合わせて {maxFilesBytes / 1024 / 1024}MB までです。";
        }
        return "";
    }
}
