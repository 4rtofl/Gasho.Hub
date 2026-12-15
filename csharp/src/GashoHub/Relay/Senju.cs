// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// ---- Senjus (the Beta feature senju, 4rtofl/Gasho.Epic#782, docs/senju.md) ----
//
// A gasho-senju connects on /ws/senju with its device's token (hello), and tells its state (status). A session's
// screen tool goes gasho-daemon -> here (screen.request) -> gasho-senju, and its answer back (screen.result). The
// Gasho server passes a command on only when the Senju's policy lets it go, or the person allowed it: what it takes as
// the person's leave is what it recorded itself of the operations it relayed (answers to questions with `screen`,
// screen.grant, screen.revoke), never what gasho-daemon says of its grants (SessionInfo.screenGrants). What it
// recorded lasts while the gasho-daemon's connection does, until the session ends, or until the Senju stops.
//
// go/internal/relay/senju.go.

namespace Gasho.Hub.Relay;

using Gasho.Hub.Beta;
using Gasho.Hub.Store;

public static partial class relay
{
    internal const string senjuFeature = "senju";

    /// <summary>How long a screen command waits for its Senju's answer.</summary>
    internal static readonly TimeSpan screenTimeout = TimeSpan.FromSeconds(30);

    internal const int maxScreens = 16;
    internal const int maxNeedsHuman = 500;
    internal const int maxReason = 2000;

    internal static readonly string[] senjuPolicies = ["off", "ask", "view", "operate"];
    internal static readonly string[] senjuPlatforms = ["windows", "macos", "x11", "wayland"];
    internal static readonly string[] screenActions = ["screenshot", "zoom", "click", "type_text", "key", "scroll", "move", "drag"];
    internal static readonly string[] screenLevels = ["view", "operate"];
    internal static readonly string[] mouseButtons = ["left", "right", "middle"];
    internal static readonly string[] refusalKinds = ["stopped", "offline", "policy", "denied", "held", "needsHuman", "unsupported", "notAllowed", "failed"];

    /// <summary>A registered Senju as the relay knows it.</summary>
    internal sealed class senju
    {
        internal string id = "", name = "";

        /// <summary>When it last connected or went (Unix ms; 0: never).</summary>
        internal long lastSeen;

        /// <summary>Its connection, once it said hello; null while it is not connected.</summary>
        internal conn? conn;

        /// <summary>As it said them in its hello (kept while it is not connected).</summary>
        internal string version = "", platform = "";

        /// <summary>It told its state (status) since it connected. Commands wait for it (refused as offline).</summary>
        internal bool told;

        internal bool stopped;
        internal string needsHuman = "";
        internal List<object?> screens = [];

        /// <summary>The commands it can do; null: all of them.</summary>
        internal List<object?>? commands;

        internal string policy = "";

        /// <summary>The session that may operate it now, as the person granted it.</summary>
        internal screenSession? @operator;
    }

    /// <summary>A session of a working server.</summary>
    internal readonly record struct screenSession(string machine, string sessionID);

    /// <summary>A session's grant of a Senju (its level: view or operate).</summary>
    internal readonly record struct screenGrantKey(string device, string machine, string sessionID);

    /// <summary>An answer "allow" to a question with `screen`: one command of that session, on that Senju, at that level,
    /// which names the question (screen.request's permissionId).</summary>
    internal sealed record screenAllow(string machine, string sessionID, string device, string level);

    /// <summary>A screen command passed on to a Senju, waiting for its answer. requestID is the gasho-daemon's.</summary>
    internal sealed class screenRequest
    {
        internal ulong seq;
        internal conn daemon = null!;
        internal string machine = "";
        internal string requestID = "";
        internal string device = "";
    }

    // The fields of the commands and of their session that gasho-senju knows, with the version of gasho-senju that
    // first knew each. gasho-senju drops a command with a field it does not know: it is sent only the fields its version
    // knows. A field added later is written here with the version that brought it.
    internal static readonly Dictionary<string, Dictionary<string, string>> screenCommandFields = new(StringComparer.Ordinal)
    {
        ["screenshot"] = fields(("screen", "0.0.0")),
        ["zoom"] = fields(("screen", "0.0.0"), ("x", "0.0.0"), ("y", "0.0.0"), ("width", "0.0.0"), ("height", "0.0.0")),
        ["click"] = fields(("screen", "0.0.0"), ("x", "0.0.0"), ("y", "0.0.0"), ("button", "0.0.0"), ("count", "0.0.0"),
            ("modifiers", "0.0.0"), ("screenshot", "0.0.0")),
        ["type_text"] = fields(("text", "0.0.0"), ("screenshot", "0.0.0")),
        ["key"] = fields(("keys", "0.0.0"), ("count", "0.0.0"), ("screenshot", "0.0.0")),
        ["scroll"] = fields(("screen", "0.0.0"), ("x", "0.0.0"), ("y", "0.0.0"), ("dx", "0.0.0"), ("dy", "0.0.0"),
            ("modifiers", "0.0.0"), ("screenshot", "0.0.0")),
        ["move"] = fields(("screen", "0.0.0"), ("x", "0.0.0"), ("y", "0.0.0"), ("screenshot", "0.0.0")),
        ["drag"] = fields(("screen", "0.0.0"), ("x", "0.0.0"), ("y", "0.0.0"), ("toX", "0.0.0"), ("toY", "0.0.0"),
            ("button", "0.0.0"), ("modifiers", "0.0.0"), ("screenshot", "0.0.0")),
    };

    /// <summary>The fields a command must have.</summary>
    internal static readonly Dictionary<string, string[]> screenCommandRequired = new(StringComparer.Ordinal)
    {
        ["zoom"] = ["x", "y", "width", "height"],
        ["click"] = ["x", "y"],
        ["type_text"] = ["text"],
        ["key"] = ["keys"],
        ["scroll"] = ["x", "y", "dx", "dy"],
        ["move"] = ["x", "y"],
        ["drag"] = ["x", "y", "toX", "toY"],
    };

    /// <summary>Those of ScreenSession that are not always there (machine and sessionId are).</summary>
    internal static readonly Dictionary<string, string> screenSessionFields = fields(("name", "0.0.0"));

    static Dictionary<string, string> fields(params (string Field, string Since)[] pairs)
    {
        var m = new Dictionary<string, string>(StringComparer.Ordinal);
        foreach (var (field, since) in pairs)
        {
            m[field] = since;
        }
        return m;
    }

    internal sealed partial class conn
    {
        /// <summary>A gasho-senju's connection (set by Serve); senjuDevice its device once it said hello.</summary>
        internal bool senju;

        internal string senjuDevice = "";

        /// <summary>A gasho-daemon was told the Senjus, as the Beta feature senju is enabled for it.</summary>
        internal bool senjuTold;
    }

    public sealed partial class Hub
    {
        // The Senjus: those registered, by device id, in the order they were; the connections of gasho-senjus; the
        // person's grants and answers "allow" recorded; the screen commands waiting for their Senju's answer.
        internal readonly Dictionary<string, senju> senjus = new(StringComparer.Ordinal);
        internal readonly List<string> senjuOrder = [];
        internal readonly HashSet<conn> senjuConns = [];
        readonly Dictionary<screenGrantKey, string> screenGrants = [];
        readonly Dictionary<string, screenAllow> screenAllows = new(StringComparer.Ordinal);
        readonly Dictionary<string, screenRequest> screenRequests = new(StringComparer.Ordinal);

        /// <summary>Whether the Senjus were taken, as of the last time the Beta features were told (senjuEnabled).
        /// </summary>
        internal bool senjuOn;

        /// <summary>The senju told last (broadcastSenju).</summary>
        byte[]? senjuLast;

        internal static readonly bool senjuTaken =
            Client(static (h, m) => h.onSenjuPolicySet(m), "senju.policy.set") &&
            Daemon(static (h, d) => h.onScreenRequest(d.Conn, d.Machine, d.Msg), "screen.request");

        /// <summary>New: the Senjus hub.db knows, and whether they are taken.</summary>
        partial void startSenju()
        {
            foreach (var d in store.ListSenjus(ctx))
            {
                addSenju(d);
            }
            senjuOn = senjuEnabled();
        }

        // ---- whether the Senjus are taken ----

        /// <summary>The Gasho server takes Senjus (their connections, browsers' senju, senju.policy.set) on the Beta
        /// channel while the feature is On, whatever the versions of the screens and the gasho-daemons. Each screen shows
        /// them as its own Beta features say; a gasho-daemon is told them only while the feature is enabled for it
        /// (senjuTold).</summary>
        internal bool senjuEnabled()
        {
            if (betaList.Find(senjuFeature) is not { } f || releaseChannel() != beta.ChannelBeta)
            {
                return false;
            }
            if (betaChoices.TryGetValue(senjuFeature, out bool on))
            {
                return on;
            }
            return f.Default;
        }

        /// <summary>Follows the Beta features (betaChanged): Senjus are taken or let go, and gasho-daemons told them or
        /// not.</summary>
        internal void senjuBetaChanged()
        {
            bool on = senjuEnabled();
            if (on != senjuOn)
            {
                senjuOn = on;
                if (on)
                {
                    senjuLast = null;
                    broadcastSenju();
                }
                else
                {
                    senjuOff();
                }
            }
            bool forDaemons = on && betaList.Enabled(betaSituation(null)).Contains(senjuFeature);
            foreach (var d in daemonList())
            {
                bool want = forDaemons && d.betaFeatures is not null;
                if (want && !d.senjuTold)
                {
                    d.senjuTold = true;
                    send(d, senjuMessage());
                }
                else if (!want && d.senjuTold)
                {
                    d.senjuTold = false;
                    forgetScreenMachine(d.machine);
                }
            }
        }

        /// <summary>Lets every Senju go (closed with CloseSenjuDisabled), and forgets every grant.</summary>
        void senjuOff()
        {
            foreach (var c in senjuConns.ToArray())
            {
                close(c, CloseSenjuDisabled, "the Beta feature senju is disabled");
                senjuConns.Remove(c);
            }
            foreach (string id in senjuOrder)
            {
                var s = senjus[id];
                if (s.conn is not null)
                {
                    senjuGone(s);
                }
                s.@operator = null;
            }
            failScreenRequests(static _ => true, "offline", "Beta 機能「Senju」が Off になりました。");
            screenGrants.Clear();
            screenAllows.Clear();
        }

        // ---- what the Senjus are ----

        /// <summary>A Senju known from now on.</summary>
        senju addSenju(store.SenjuDevice d)
        {
            var s = new senju { id = d.ID, name = d.Name, policy = d.Policy, screens = [] };
            if (!senjuPolicies.Contains(s.policy))
            {
                s.policy = store.DefaultSenjuPolicy;
            }
            if (d.LastSeenAt is { } seen)
            {
                s.lastSeen = seen;
            }
            senjus[d.ID] = s;
            senjuOrder.Add(d.ID);
            return s;
        }

        /// <summary>A Senju as gasho-daemons and browsers are told it (SenjuInfo).</summary>
        Dictionary<string, object?> senjuInfo(senju s)
        {
            var info = obj(("id", s.id), ("name", s.name), ("connected", s.conn is not null), ("screens", s.screens), ("policy", s.policy));
            if (s.lastSeen > 0)
            {
                info["lastSeen"] = s.lastSeen;
            }
            if (s.version != "")
            {
                info["version"] = s.version;
            }
            if (s.platform != "")
            {
                info["platform"] = s.platform;
            }
            if (s.stopped)
            {
                info["stopped"] = true;
            }
            if (s.needsHuman != "")
            {
                info["needsHuman"] = s.needsHuman;
            }
            if (s.commands is not null)
            {
                info["commands"] = s.commands;
            }
            if (s.@operator is { } op)
            {
                info["operator"] = screenSessionInfo(op, "");
            }
            return info;
        }

        /// <summary>A session as ScreenSession names it, with the fields of version (of a gasho-senju; "": all).
        /// </summary>
        Dictionary<string, object?> screenSessionInfo(screenSession x, string version)
        {
            var output = obj(("machine", x.machine), ("sessionId", x.sessionID));
            if (str(get(session(x.machine, x.sessionID), "name")) is { Length: > 0 } name && senjuKnows(version, screenSessionFields["name"]))
            {
                output["name"] = name;
            }
            return output;
        }

        List<object?> senjuList()
        {
            var output = new List<object?>(senjuOrder.Count);
            foreach (string id in senjuOrder)
            {
                output.Add(senjuInfo(senjus[id]));
            }
            return output;
        }

        Dictionary<string, object?> senjuMessage() => obj(("type", "senju"), ("devices", senjuList()));

        /// <summary>The snapshot's senju: absent while the Senjus are not taken.</summary>
        object? senjuSnapshot() => senjuOn ? senjuList() : undefined;

        /// <summary>Tells the browsers, and the gasho-daemons told the Senjus, of the Senjus, when they changed.
        /// </summary>
        void broadcastSenju()
        {
            if (!senjuOn)
            {
                return;
            }
            byte[] text = encode(senjuMessage());
            if (senjuLast is not null && text.AsSpan().SequenceEqual(senjuLast))
            {
                return;
            }
            senjuLast = text;
            foreach (var c in clients)
            {
                sendBytes(c, text);
            }
            foreach (var d in daemonList())
            {
                if (d.senjuTold)
                {
                    sendBytes(d, text);
                }
            }
        }

        // ---- gasho-senjus ----

        void onSenjuMessage(conn c, Dictionary<string, object?> msg)
        {
            if (!senjuConns.Contains(c))
            {
                return;
            }
            string t = strOr(msg.GetValueOrDefault("type"));
            if (t == "hello")
            {
                senjuHello(c, msg);
                return;
            }
            if (c.senjuDevice == "")
            {
                close(c, CloseInvalidCredentials, "hello first");
                return;
            }
            if (!senjus.TryGetValue(c.senjuDevice, out var s) || s.conn != c)
            {
                return;
            }
            switch (t)
            {
                case "status":
                    senjuStatus(s, msg);
                    break;
                case "screen.result":
                {
                    string rid = str(get(msg, "requestId")) ?? "";
                    if (!screenRequests.TryGetValue(rid, out var r) || r.device != s.id)
                    {
                        return;
                    }
                    screenRequests.Remove(rid);
                    send(r.daemon, screenResultMessage(r.requestID, screenResultOf(get(msg, "result"))));
                    break;
                }
            }
        }

        void senjuHello(conn c, Dictionary<string, object?> msg)
        {
            if (!senjuOn)
            {
                close(c, CloseSenjuDisabled, "the Beta feature senju is disabled");
                return;
            }
            store.Device? device = null;
            if (msg.GetValueOrDefault("deviceId") is string id && msg.GetValueOrDefault("token") is string token)
            {
                device = store.VerifyDevice(ctx, id, token, store.Senju);
            }
            if (device is not { } d)
            {
                close(c, CloseInvalidCredentials, "invalid credentials");
                return;
            }
            if (!senjus.TryGetValue(d.ID, out var s))
            {
                s = addSenju(new store.SenjuDevice { ID = d.ID, Name = d.Name, Policy = store.DefaultSenjuPolicy });
            }
            if (s.conn is { } previous && previous != c)
            {
                close(previous, CloseReplaced, "replaced by a new connection");
                senjuConns.Remove(previous);
                senjuGone(s);
            }
            c.senjuDevice = d.ID;
            s.conn = c;
            s.name = d.Name;
            s.version = "";
            if (versionOf(get(msg, "senjuVersion")) is var v && beta.AtLeast(v, "0.0.0"))
            {
                s.version = v;
            }
            s.platform = "";
            if (str(get(msg, "platform")) is { } p && senjuPlatforms.Contains(p))
            {
                s.platform = p;
            }
            s.lastSeen = now();
            long seen = s.lastSeen;
            kept("devices", () => store.TouchDevice(ctx, d.ID, seen));
            send(c, obj(("type", "welcome")));
            broadcastSenju();
        }

        /// <summary>Takes a Senju's state. Once its stop switch is on, every grant of it is forgotten, and the commands it
        /// was given are refused.</summary>
        void senjuStatus(senju s, Dictionary<string, object?> msg)
        {
            bool stopped = isTrue(get(msg, "stopped"));
            if (stopped && (!s.stopped || !s.told))
            {
                forgetScreenDevice(s.id);
                failScreenRequests(r => r.device == s.id, "stopped", stoppedReason);
            }
            s.told = true;
            s.stopped = stopped;
            s.needsHuman = "";
            if (str(get(msg, "needsHuman")) is { } n)
            {
                s.needsHuman = jsSlice(jsTrim(n), maxNeedsHuman);
            }
            s.screens = screensOf(get(msg, "screens"));
            s.commands = null;
            if (array(get(msg, "commands")) is { } list)
            {
                s.commands = [];
                foreach (var x in list)
                {
                    if (str(x) is { } a && screenActions.Contains(a) && !s.commands.Contains(x))
                    {
                        s.commands.Add(a);
                    }
                }
            }
            broadcastSenju();
        }

        /// <summary>A Senju whose connection went: the commands it was given are refused.</summary>
        void senjuGone(senju s)
        {
            s.conn = null;
            s.told = false;
            s.stopped = false;
            s.needsHuman = "";
            s.screens = [];
            s.commands = null;
            s.lastSeen = now();
            long seen = s.lastSeen;
            string id = s.id;
            kept("devices", () => store.TouchDevice(ctx, id, seen));
            failScreenRequests(r => r.device == id, "offline", "Senju との接続が切れました。");
        }

        void onSenjuClose(conn c)
        {
            if (!senjuConns.Remove(c))
            {
                return;
            }
            if (!senjus.TryGetValue(c.senjuDevice, out var s) || s.conn != c)
            {
                return;
            }
            senjuGone(s);
            broadcastSenju();
        }

        /// <summary>Lets a Senju whose device was revoked go, with all that was recorded of it.</summary>
        void senjuRevoked(string id)
        {
            if (!senjus.TryGetValue(id, out var s))
            {
                return;
            }
            if (s.conn is { } c)
            {
                close(c, CloseInvalidCredentials, "registration revoked");
                senjuConns.Remove(c);
                s.conn = null;
            }
            failScreenRequests(r => r.device == id, "offline", "Senju の登録が外されました。");
            forgetScreenDevice(id);
            senjus.Remove(id);
            senjuOrder.Remove(id);
            broadcastSenju();
        }

        /// <summary>Tells of a Senju renamed.</summary>
        void senjuRenamed(string id, string name)
        {
            if (senjus.TryGetValue(id, out var s))
            {
                s.name = name;
                broadcastSenju();
            }
        }

        /// <summary>A browser's senju.policy.set, answered with server.result once every browser and gasho-daemon was
        /// told; nothing without a requestId.</summary>
        void onSenjuPolicySet(ClientMessage m)
        {
            if (m.RequestID() is { } rid)
            {
                senjuSetPolicy(m.Conn, rid, m.Msg);
            }
        }

        /// <summary>Set "off", every grant of the Senju is forgotten.</summary>
        void senjuSetPolicy(conn c, object? rid, Dictionary<string, object?> msg)
        {
            if (!senjuOn)
            {
                serverResult(c, rid, failed("Beta 機能「Senju」が有効ではありません。"));
                return;
            }
            if (!senjus.TryGetValue(strOr(get(msg, "device")), out var s))
            {
                serverResult(c, rid, failed("この Senju は登録されていません。"));
                return;
            }
            if (str(get(msg, "policy")) is not { } policy || !senjuPolicies.Contains(policy))
            {
                serverResult(c, rid, failed("端末の設定の指定が正しくありません（off・ask・view・operate のどれか）。"));
                return;
            }
            try
            {
                store.SetSenjuPolicy(ctx, s.id, policy);
            }
            catch (Exception)
            {
                serverResult(c, rid, failed("端末の設定を保存できませんでした。"));
                throw;
            }
            s.policy = policy;
            if (policy == "off")
            {
                forgetScreenDevice(s.id);
            }
            broadcastSenju();
            serverResult(c, rid, succeeded());
        }

        // ---- the commands of the screen tools ----

        /// <summary>A gasho-daemon's screen.request: checked, and passed on to its Senju, or refused.</summary>
        void onScreenRequest(conn d, string machine, Dictionary<string, object?> msg)
        {
            if (!d.senjuTold)
            {
                return;
            }
            if (str(get(msg, "requestId")) is not { } rid || rid == "" || jsLen(rid) > 100)
            {
                return;
            }
            void refuse(string kind, string reason) => send(d, screenResultMessage(rid, refusal(kind, reason)));
            if (str(get(msg, "sessionId")) is not { } sid || sid == "" || jsLen(sid) > maxSessionID)
            {
                refuse("failed", "セッションの指定が正しくありません。");
                return;
            }
            var cmd = get(msg, "command") as Dictionary<string, object?>;
            string action = strOr(get(cmd, "type"));
            if (!screenActions.Contains(action))
            {
                refuse("unsupported", "命令の種類が正しくありません。");
                return;
            }
            if (!senjus.TryGetValue(strOr(get(msg, "device")), out var s))
            {
                refuse("offline", "この Senju は登録されていません。");
                return;
            }
            if (s.conn is null || !s.told)
            {
                refuse("offline", offlineReason);
                return;
            }
            if (s.stopped)
            {
                refuse("stopped", stoppedReason);
                return;
            }
            if (s.needsHuman != "")
            {
                refuse("needsHuman", "Senju は人の操作を待っています（" + s.needsHuman + "）。自分で試し直さず、人に知らせてください。");
                return;
            }
            if (s.policy == "off")
            {
                refuse("policy", policyReason);
                return;
            }
            if (s.commands is not null && !s.commands.Contains(action))
            {
                refuse("unsupported", "この Senju は、この命令（" + action + "）をできません。");
                return;
            }
            if (senjuCommand(cmd!, s.version) is not { } command)
            {
                refuse("unsupported", "命令を読めませんでした。欄の名前と値を確かめてください。");
                return;
            }
            if (screenAllowed(machine, sid, s, screenLevelOf(action), get(msg, "permissionId")) is var (kind, reason) && kind != "")
            {
                refuse(kind, reason);
                return;
            }
            string hrid = newID();
            var r = new screenRequest { seq = nextSeq(), daemon = d, machine = machine, requestID = rid, device = s.id };
            screenRequests[hrid] = r;
            after(screenTimeout, () =>
            {
                if (screenRequests.GetValueOrDefault(hrid) == r)
                {
                    screenRequests.Remove(hrid);
                    send(d, screenResultMessage(rid, refusal("failed", "Senju から 30 秒のあいだ答えがありませんでした。")));
                }
            });
            send(s.conn, obj(
                ("type", "screen.request"), ("requestId", hrid),
                ("session", screenSessionInfo(new screenSession(machine, sid), s.version)), ("command", command)));
        }

        /// <summary>Why a command of a session that needs level may not go to the Senju ("" when it may): its policy lets
        /// it go, a grant the person gave the session does, or the person's answer "allow" to the question it names
        /// (permissionID), which is then spent. Operating once is refused while another session may operate the Senju.
        /// </summary>
        (string Kind, string Reason) screenAllowed(string machine, string sid, senju s, string level, object? permissionID)
        {
            string pid = str(permissionID) ?? "";
            var allow = screenAllows.GetValueOrDefault(pid);
            if (allow is not null && (allow.machine != machine || allow.sessionID != sid || allow.device != s.id))
            {
                allow = null;
            }
            bool byPolicy = s.policy == "operate" || (s.policy == "view" && level == "view");
            if (!byPolicy && !covers(screenGrants.GetValueOrDefault(new screenGrantKey(s.id, machine, sid), ""), level))
            {
                if (allow is null || !covers(allow.level, level))
                {
                    return ("notAllowed", notAllowed);
                }
                if (level == "operate" && s.@operator is { } op && op != new screenSession(machine, sid))
                {
                    return ("held", heldReason);
                }
            }
            if (allow is not null)
            {
                screenAllows.Remove(pid);
            }
            return ("", "");
        }

        /// <summary>Refuses the commands waiting for a Senju that match, in the order they were passed on.</summary>
        void failScreenRequests(Func<screenRequest, bool> match, string kind, string reason)
        {
            var failing = new List<screenRequest>();
            foreach (var (rid, r) in screenRequests.ToArray())
            {
                if (match(r))
                {
                    screenRequests.Remove(rid);
                    failing.Add(r);
                }
            }
            failing.Sort(static (a, b) => a.seq.CompareTo(b.seq));
            foreach (var r in failing)
            {
                send(r.daemon, screenResultMessage(r.requestID, refusal(kind, reason)));
            }
        }

        // ---- what the person allowed ----

        /// <summary>Records what a person's command relayed to a gasho-daemon told of the Senjus: an answer to a question
        /// with `screen`, screen.grant, screen.revoke. Only for a gasho-daemon told the Senjus.</summary>
        internal void recordScreenOperation(conn d, string machine, Dictionary<string, object?> cmd)
        {
            if (!d.senjuTold)
            {
                return;
            }
            string sid = strOr(cmd.GetValueOrDefault("sessionId"));
            switch (strOr(cmd.GetValueOrDefault("type")))
            {
                case "permission.answer":
                {
                    string pid = strOr(cmd.GetValueOrDefault("permissionId"));
                    var ask = get(permissionRequest(machine, sid, pid), "screen");
                    string device = strOr(get(ask, "device")), level = strOr(get(ask, "level"));
                    if (!isObject(ask) || !senjus.ContainsKey(device) || !screenLevels.Contains(level))
                    {
                        return;
                    }
                    switch (strOr(cmd.GetValueOrDefault("decision")))
                    {
                        case "allow":
                            // With a holder, "allow" is not offered: only "always" moves the grant.
                            if (!defined(get(ask, "holder")))
                            {
                                screenAllows[pid] = new screenAllow(machine, sid, device, level);
                            }
                            break;
                        case "always":
                            grantScreen(machine, sid, device, level);
                            break;
                        case "deny":
                            screenAllows.Remove(pid);
                            break;
                    }
                    break;
                }
                case "screen.grant":
                    grantScreen(machine, sid, strOr(cmd.GetValueOrDefault("device")), strOr(cmd.GetValueOrDefault("level")));
                    break;
                case "screen.revoke":
                    revokeScreen(machine, sid, strOr(cmd.GetValueOrDefault("device")));
                    break;
            }
        }

        /// <summary>Lets a session use a Senju at level for the rest of its life. Operating moves the grant from the
        /// session that had it (the operator), which keeps viewing.</summary>
        void grantScreen(string machine, string sid, string device, string level)
        {
            if (!senjus.TryGetValue(device, out var s) || s.stopped || s.policy == "off" || !screenLevels.Contains(level))
            {
                return;
            }
            var me = new screenSession(machine, sid);
            if (level == "operate" && s.@operator != me)
            {
                if (s.@operator is { } op)
                {
                    var before = new screenGrantKey(device, op.machine, op.sessionID);
                    if (screenGrants.GetValueOrDefault(before) == "operate")
                    {
                        screenGrants[before] = "view";
                    }
                }
                s.@operator = me;
            }
            var key = new screenGrantKey(device, machine, sid);
            if (!covers(screenGrants.GetValueOrDefault(key, ""), level))
            {
                screenGrants[key] = level;
            }
            broadcastSenju();
        }

        /// <summary>Takes a session's grant of a Senju back, with the answers "allow" not spent yet.</summary>
        void revokeScreen(string machine, string sid, string device)
        {
            screenGrants.Remove(new screenGrantKey(device, machine, sid));
            foreach (var (pid, a) in screenAllows.ToArray())
            {
                if (a.machine == machine && a.sessionID == sid && a.device == device)
                {
                    screenAllows.Remove(pid);
                }
            }
            if (senjus.TryGetValue(device, out var s) && s.@operator == new screenSession(machine, sid))
            {
                s.@operator = null;
                broadcastSenju();
            }
        }

        /// <summary>Forgets the grants, the answers "allow" and the operators that match (device, machine, session).
        /// </summary>
        void forgetScreen(Func<string, string, string, bool> match)
        {
            foreach (var k in screenGrants.Keys.ToArray())
            {
                if (match(k.device, k.machine, k.sessionID))
                {
                    screenGrants.Remove(k);
                }
            }
            foreach (var (pid, a) in screenAllows.ToArray())
            {
                if (match(a.device, a.machine, a.sessionID))
                {
                    screenAllows.Remove(pid);
                }
            }
            bool changed = false;
            foreach (string id in senjuOrder)
            {
                var s = senjus[id];
                if (s.@operator is { } op && match(id, op.machine, op.sessionID))
                {
                    s.@operator = null;
                    changed = true;
                }
            }
            if (changed)
            {
                broadcastSenju();
            }
        }

        /// <summary>Forgets all that was recorded of a Senju (it stopped, was set off, or revoked).</summary>
        void forgetScreenDevice(string device) => forgetScreen((d, _, _) => d == device);

        /// <summary>Forgets all that was recorded of a working server's sessions, and the commands of its gasho-daemon
        /// waiting for an answer: its connection went, or a new one said hello.</summary>
        internal void forgetScreenMachine(string machine)
        {
            if (machine == "")
            {
                return;
            }
            forgetScreen((_, m, _) => m == machine);
            foreach (var (rid, r) in screenRequests.ToArray())
            {
                if (r.machine == machine)
                {
                    screenRequests.Remove(rid);
                }
            }
        }

        /// <summary>Forgets what was recorded of the sessions a working server no longer has.</summary>
        internal void forgetEndedScreenSessions(string machine)
        {
            var live = new HashSet<string>(StringComparer.Ordinal);
            foreach (var s in sessions(machine))
            {
                live.Add(strOr(get(s, "sessionId")));
            }
            forgetScreen((_, m, sid) => m == machine && !live.Contains(sid));
        }
    }

    internal const string stoppedReason = "Senju の止めるスイッチが入っています。人がスイッチを切るまで、画面は使えません。自分で試し直さず、人に知らせてください。";
    internal const string offlineReason = "Senju がつながっていません。Senju の機械で gasho-senju が動いているかを、人に確かめてもらってください。";
    internal const string policyReason = "この Senju は、端末の設定で、セッションに使わせないようになっています。";
    internal const string notAllowed = "Gasho サーバーに、人がこの命令を許した記録がありません。もう一度、人に聞いてください。";
    internal const string heldReason = "ほかのセッションが、この Senju を操作しています。操作の許可をこのセッションに移すかを、人に聞いてください。";

    internal static Dictionary<string, object?> screenResultMessage(string requestID, Dictionary<string, object?> result) =>
        obj(("type", "screen.result"), ("requestId", requestID), ("result", result));

    internal static Dictionary<string, object?> refusal(string kind, string reason) =>
        obj(("refused", obj(("kind", kind), ("reason", reason))));

    /// <summary>The level a command needs.</summary>
    internal static string screenLevelOf(string action) => action is "screenshot" or "zoom" ? "view" : "operate";

    /// <summary>A grant at level have lets a command that needs need go.</summary>
    internal static bool covers(string have, string need) => have == "operate" || (have == "view" && need == "view");

    /// <summary>The screens a Senju told, those that have what a screen must have.</summary>
    internal static List<object?> screensOf(object? v)
    {
        var output = new List<object?>();
        foreach (var x in array(v) ?? [])
        {
            if (output.Count == maxScreens)
            {
                break;
            }
            if (str(get(x, "id")) is not { } id || id == "" || jsLen(id) > 100 ||
                safeInteger(get(x, "width")) is not { } width || safeInteger(get(x, "height")) is not { } height ||
                width < 1 || height < 1 || width > 100_000 || height > 100_000)
            {
                continue;
            }
            var screen = obj(("id", id), ("width", width), ("height", height));
            if (str(get(x, "name")) is { Length: > 0 } name)
            {
                screen["name"] = jsSlice(name, 200);
            }
            if (isTrue(get(x, "primary")))
            {
                screen["primary"] = true;
            }
            if (finite(get(x, "scale")) is { } scale && scale > 0 && scale <= 16)
            {
                screen["scale"] = scale;
            }
            output.Add(screen);
        }
        return output;
    }

    /// <summary>A command as a gasho-senju of version is sent it: the fields its version knows, each checked; null when
    /// it cannot be read (a field of a wrong value, or one it must have missing).</summary>
    internal static Dictionary<string, object?>? senjuCommand(Dictionary<string, object?> cmd, string version)
    {
        string action = strOr(cmd.GetValueOrDefault("type"));
        var output = obj(("type", action));
        foreach (var (field, since) in screenCommandFields.GetValueOrDefault(action) ?? [])
        {
            if (!cmd.TryGetValue(field, out var v) || !senjuKnows(version, since))
            {
                continue;
            }
            if (!screenFieldOK(field, v))
            {
                return null;
            }
            output[field] = v;
        }
        foreach (string field in screenCommandRequired.GetValueOrDefault(action) ?? [])
        {
            if (!output.ContainsKey(field))
            {
                return null;
            }
        }
        return output;
    }

    /// <summary>A gasho-senju of version knows a field brought by since. One of no version ("") is sent every field
    /// (the browsers' SenjuInfo); one that told no version it can be read as knows the first ones only.</summary>
    internal static bool senjuKnows(string version, string since) => version == "" || beta.AtLeast(version, since);

    internal static bool screenFieldOK(string field, object? v)
    {
        bool between(long lo, long hi) => safeInteger(v) is { } n && n >= lo && n <= hi;
        bool text(int most) => str(v) is { } s && s != "" && jsLen(s) <= most;
        return field switch
        {
            "screen" or "modifiers" => text(100),
            "keys" => text(200),
            "text" => text(10_000),
            "x" or "y" or "toX" or "toY" => between(0, 100_000),
            "width" or "height" => between(1, 100_000),
            "dx" or "dy" => between(-1000, 1000),
            "count" => between(1, 100),
            "button" => oneOf(v, mouseButtons),
            "screenshot" => isBool(v),
            _ => false,
        };
    }

    /// <summary>A Senju's answer as gasho-daemon is told it: only the fields it knows (it drops a message with a field
    /// it does not know), each checked.</summary>
    internal static Dictionary<string, object?> screenResultOf(object? v)
    {
        var output = new Dictionary<string, object?>(StringComparer.Ordinal);
        if (get(v, "image") is var img && isObject(img))
        {
            if (str(get(img, "mime")) is { } mime && mime != "" && jsLen(mime) <= 100 && str(get(img, "data")) is { } data &&
                safeInteger(get(img, "width")) is { } width && safeInteger(get(img, "height")) is { } height && width > 0 && height > 0)
            {
                var image = obj(("mime", mime), ("data", data), ("width", width), ("height", height));
                if (str(get(img, "screen")) is { } screen && screen != "" && jsLen(screen) <= 100)
                {
                    image["screen"] = screen;
                }
                output["image"] = image;
            }
        }
        if (str(get(v, "text")) is { } t)
        {
            output["text"] = t;
        }
        if (get(v, "refused") is var r && isObject(r))
        {
            string kind = strOr(get(r, "kind"));
            if (!refusalKinds.Contains(kind))
            {
                kind = "failed";
            }
            string reason = jsSlice(strOr(get(r, "reason")), maxReason);
            if (reason == "")
            {
                reason = "Senju が命令を断りました。";
            }
            output["refused"] = obj(("kind", kind), ("reason", reason));
        }
        if (output.Count == 0)
        {
            return refusal("failed", "Senju の答えを読めませんでした。");
        }
        return output;
    }
}
