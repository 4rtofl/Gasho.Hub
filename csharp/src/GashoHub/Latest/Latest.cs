// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package latest is the latest published versions of gasho-daemon and of the Gasho server: latest.ts of the
// TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57), which asked npm, and src/latest.rs of the Rust one, which reads
// them from gasho.4rtofl.org (Gasho.Hub#4): <base>/latest.json is the latest release's manifest.json,
// {"version": "1.2.3", "platforms": {...}}, and is 404 while there are pre-releases only. Browsers show them beside
// what each working server and the Gasho server run, and offer the updates.
//
// The relay puts Check.Latest in snapshot.latest (absent with GASHO_LATEST_CHECK=off: Enabled) and passes each new
// state on to browsers (Subscribe). A browser's latest.check is Check.CheckNow(ctx, true) (Go's Check.Check: C# does
// not let a method have its class's name), which the relay is to call.
//
// They follow the release channel (package channel, Gasho.Epic#261): on Beta, <base>/latest.json; on Stable,
// <base>/stable/latest.json, the versions of Gasho.Epic's stable.json. A version older than the one running is never
// an update: on Stable, the state says Stable's versions as they are (the screen shows them), and HubAhead when the
// Gasho server runs a newer one than Stable's; the screen offers an update only to a newer version than the one
// running (docs/release-channel.md).
//
// go/internal/latest/latest.go.

namespace Gasho.Hub.Latest;

using System.Text;
using System.Threading.Channels;
using Gasho.Hub.Auth;
using Gasho.Hub.Channel;
using Gasho.Hub.Db;
using Gasho.Hub.Json;
using Gasho.Hub.Version;

public static partial class latest
{
    /// <summary>Where gasho-daemon's releases are (the same name and default as gasho-daemon's install.rs).</summary>
    public const string DaemonReleasesEnv = "GASHO_DAEMON_RELEASES";

    /// <summary>gasho-daemon's releases when GASHO_DAEMON_RELEASES is not set.</summary>
    public const string DefaultDaemonReleases = "https://gasho.4rtofl.org/daemon";

    /// <summary>Where the Gasho server's releases are.</summary>
    public const string HubReleasesEnv = "GASHO_HUB_RELEASES";

    /// <summary>The Gasho server's releases when GASHO_HUB_RELEASES is not set.</summary>
    public const string DefaultHubReleases = "https://gasho.4rtofl.org/hub";

    /// <summary>Set to "off", it turns the look-ups off.</summary>
    public const string CheckEnv = "GASHO_LATEST_CHECK";

    /// <summary>How often the versions are looked up (timers.rs's latest timer).</summary>
    public static readonly TimeSpan Interval = TimeSpan.FromMinutes(30);

    // minRecheckMs: a browser's "check now" does not look them up again sooner than this after the last time.
    const long minRecheckMs = 15_000;
    static readonly TimeSpan lookupTimeout = TimeSpan.FromSeconds(60);

    // jsonLimit: a latest.json is a few hundred bytes; past this it is not one.
    const int jsonLimit = 1024 * 1024;

    /// <summary>The application's HTTP client (Laravel Go's httpclient): redirects followed, no timeout of its own (each
    /// look-up has its own).</summary>
    static readonly HttpClient client = new(new SocketsHttpHandler { AllowAutoRedirect = true, MaxAutomaticRedirections = 10, UseCookies = false })
    {
        Timeout = Timeout.InfiniteTimeSpan,
    };

    /// <summary>Whether the versions are looked up: not with GASHO_LATEST_CHECK=off.</summary>
    public static bool Enabled() => os.Getenv(CheckEnv) != "off";

    /// <summary>x.y.z, each part 1 to 9 digits (latest.ts's VERSION_RE).</summary>
    public static bool IsVersion(string v)
    {
        string[] parts = v.Split('.');
        if (parts.Length != 3)
        {
            return false;
        }
        foreach (string p in parts)
        {
            if (p.Length is < 1 or > 9)
            {
                return false;
            }
            foreach (char c in p)
            {
                if (c is < '0' or > '9')
                {
                    return false;
                }
            }
        }
        return true;
    }

    /// <summary>-1, 0 or 1 as a is older than, the same as, or newer than b (x.y.z, each part a number; a part that is
    /// not counts as 0).</summary>
    public static int Compare(string a, string b)
    {
        string[] pa = a.Split('.'), pb = b.Split('.');
        for (int i = 0; i < 3; i++)
        {
            ulong x = part(pa, i), y = part(pb, i);
            if (x < y)
            {
                return -1;
            }
            if (x > y)
            {
                return 1;
            }
        }
        return 0;
    }

    static ulong part(string[] parts, int i)
    {
        if (i >= parts.Length)
        {
            return 0;
        }
        ulong n = 0;
        foreach (Rune r in parts[i].EnumerateRunes())
        {
            if (r.Value is < '0' or > '9')
            {
                return 0;
            }
            n = unchecked((n * 10) + (ulong)(r.Value - '0'));
        }
        return n;
    }

    /// <summary>Where a channel's latest.json is under base: base itself for Beta, &lt;base&gt;/stable for Stable.
    /// </summary>
    public static string ChannelBase(string @base, channel.Channel ch)
    {
        @base = @base.TrimEnd('/');
        return ch == channel.Stable ? @base + "/stable" : @base;
    }

    /// <summary>The version a latest.json says. It fails when it is not JSON or says no version.</summary>
    public static string ParseLatest(byte[] text)
    {
        object? v;
        try
        {
            v = json.Unmarshal(text);
        }
        catch (json.Error e)
        {
            throw new GoError($"latest.json が JSON ではありません：{e.Message}", e);
        }
        if (v is Dictionary<string, object?> m && m.GetValueOrDefault("version") is string s && IsVersion(s))
        {
            return s;
        }
        throw errors.New("latest.json に版がありません。");
    }

    /// <summary>Reads &lt;base&gt;/latest.json with the application's HTTP client.</summary>
    public static async Task<string> FetchLatest(string @base, CancellationToken ct)
    {
        string url = @base.TrimEnd('/') + "/latest.json";
        int status;
        byte[] body;
        using (var timeout = CancellationTokenSource.CreateLinkedTokenSource(ct))
        {
            timeout.CancelAfter(lookupTimeout);
            try
            {
                using var req = new HttpRequestMessage(HttpMethod.Get, url);
                req.Headers.TryAddWithoutValidation("User-Agent", "gasho-hub/" + version.Version);
                req.Headers.TryAddWithoutValidation("Accept", "application/json");
                using var res = await client.SendAsync(req, HttpCompletionOption.ResponseHeadersRead, timeout.Token).ConfigureAwait(false);
                status = (int)res.StatusCode;
                body = await readLimited(res, jsonLimit + 1, timeout.Token).ConfigureAwait(false);
            }
            catch (Exception e) when (!ct.IsCancellationRequested)
            {
                string why = e is OperationCanceledException ? "context deadline exceeded" : e.Message;
                throw new GoError($"{url} を読めませんでした：{why}", e);
            }
        }
        switch (status)
        {
            case 200:
                break;
            case 404:
                return "";
            default:
                throw new GoError($"{url} を読めませんでした：HTTP {status}");
        }
        if (body.Length > jsonLimit)
        {
            throw new GoError($"{url} を読めませんでした：大きすぎます");
        }
        try
        {
            return ParseLatest(body);
        }
        catch (GoError e)
        {
            throw new GoError($"{url}: {e.Message}", e);
        }
    }

    static async Task<byte[]> readLimited(HttpResponseMessage res, int limit, CancellationToken ct)
    {
        using var stream = await res.Content.ReadAsStreamAsync(ct).ConfigureAwait(false);
        using var buffer = new MemoryStream();
        byte[] chunk = new byte[16 * 1024];
        while (buffer.Length < limit)
        {
            int n = await stream.ReadAsync(chunk.AsMemory(0, (int)Math.Min(chunk.Length, limit - buffer.Length)), ct).ConfigureAwait(false);
            if (n == 0)
            {
                break;
            }
            buffer.Write(chunk, 0, n);
        }
        return buffer.ToArray();
    }

    static string @base(string env, string def) => os.Getenv(env) is { Length: > 0 } b ? b : def;

    /// <summary>Which program's version.</summary>
    public enum Which
    {
        /// <summary>gasho-daemon's.</summary>
        Daemon,

        /// <summary>The Gasho server's.</summary>
        Hub,
    }

    // Go's names: latest.Daemon, latest.Hub.
    public const Which Daemon = Which.Daemon;
    public const Which Hub = Which.Hub;

    /// <summary>Looks a version of a channel up: the version, "" while none is published (404), or why it could not be
    /// read.</summary>
    public delegate Task<string> Lookup(Which which, channel.Channel ch, CancellationToken ct);

    /// <summary>The look-ups of gasho.4rtofl.org (or what GASHO_DAEMON_RELEASES and GASHO_HUB_RELEASES say), read as it
    /// is made.</summary>
    public static Lookup ReleasesLookup()
    {
        string daemon = @base(DaemonReleasesEnv, DefaultDaemonReleases);
        string hub = @base(HubReleasesEnv, DefaultHubReleases);
        return (which, ch, ct) => which == Daemon ? FetchLatest(ChannelBase(daemon, ch), ct) : FetchLatest(ChannelBase(hub, ch), ct);
    }

    /// <summary>The latest versions as browsers get them (LatestVersions in @gasho/protocol).</summary>
    public record struct State : json.Marshaler
    {
        public State()
        {
        }

        /// <summary>The channel the versions are of ("beta" or "stable"); absent (null) until the first look-up.
        /// </summary>
        public channel.Channel? Channel { get; set; }

        /// <summary>Whether a look-up is under way (json: checking, left out when false).</summary>
        public bool Checking { get; set; }

        /// <summary>When they were last looked up (Unix ms; json: checkedAt, left out when 0).</summary>
        public long CheckedAt { get; set; }

        /// <summary>gasho-daemon's latest version (json: daemon, left out when "").</summary>
        public string Daemon { get; set; } = "";

        /// <summary>Why gasho-daemon's could not be read (json: error, left out when "").</summary>
        public string Error { get; set; } = "";

        /// <summary>The Gasho server's latest version (json: hub, left out when "").</summary>
        public string Hub { get; set; } = "";

        /// <summary>On Stable, the Gasho server runs a newer version than Stable's (Hub); it stays as it is until Stable
        /// catches up.</summary>
        public bool HubAhead { get; set; }

        /// <summary>Why the Gasho server's could not be read (json: hubError, left out when "").</summary>
        public string HubError { get; set; } = "";

        /// <summary>Go's struct with its tags: the keys in its order, each left out when empty (omitempty).</summary>
        public readonly byte[] MarshalJSON()
        {
            var w = new StringBuilder("{");
            void add(string key, object value)
            {
                if (w.Length > 1)
                {
                    w.Append(',');
                }
                w.Append('"').Append(key).Append("\":").Append(Encoding.UTF8.GetString(json.Marshal(value)));
            }
            if (Channel is { Value: { Length: > 0 } c })
            {
                add("channel", c);
            }
            if (Checking)
            {
                add("checking", true);
            }
            if (CheckedAt != 0)
            {
                add("checkedAt", CheckedAt);
            }
            if (Daemon is { Length: > 0 })
            {
                add("daemon", Daemon);
            }
            if (Error is { Length: > 0 })
            {
                add("error", Error);
            }
            if (Hub is { Length: > 0 })
            {
                add("hub", Hub);
            }
            if (HubAhead)
            {
                add("hubAhead", true);
            }
            if (HubError is { Length: > 0 })
            {
                add("hubError", HubError);
            }
            return Encoding.UTF8.GetBytes(w.Append('}').ToString());
        }
    }

    /// <summary>The latest versions, kept and looked up again.</summary>
    public sealed class Check
    {
        readonly Lookup lookup;

        // channelOf is the channel to look up (channel.Get by default).
        Func<db.DB, channel.Channel> channelOf;

        // running is the Gasho server's version (version.Version by default).
        internal string running;

        readonly Lock mu = new();
        State state = new();
        bool again;
        readonly HashSet<Channel<json.RawMessage>> watchers = [];

        internal Check(Lookup lookup)
        {
            this.lookup = lookup;
            channelOf = ctx =>
            {
                try
                {
                    return channel.Get(ctx);
                }
                catch (Exception)
                {
                    return channel.Default;
                }
            };
            running = version.Version;
        }

        /// <summary>Looks up the channel channelOf says (on the look-up's database ctx), as if the Gasho server ran
        /// running ("": version.Version).</summary>
        public Check WithChannel(Func<db.DB, channel.Channel> channelOf, string running)
        {
            this.channelOf = channelOf;
            if (running != "")
            {
                this.running = running;
            }
            return this;
        }

        /// <summary>What is known now.</summary>
        public State State()
        {
            lock (mu)
            {
                return state;
            }
        }

        /// <summary>What is known now, in JSON: snapshot.latest.</summary>
        public json.RawMessage Latest() => new(json.Marshal(State()));

        /// <summary>Gives a channel that gets each new state (Latest), and the function that stops it. A receiver that
        /// falls behind gets the newest state in place of the one it had not read.</summary>
        public (ChannelReader<json.RawMessage> States, Action Stop) Subscribe()
        {
            // Full: the oldest makes way.
            var ch = Channel.CreateBounded<json.RawMessage>(new BoundedChannelOptions(16) { FullMode = BoundedChannelFullMode.DropOldest });
            lock (mu)
            {
                watchers.Add(ch);
            }
            return (ch.Reader, () =>
            {
                lock (mu)
                {
                    watchers.Remove(ch);
                }
            });
        }

        // emit tells the watchers of the state; mu is held.
        void emit()
        {
            var b = new json.RawMessage(json.Marshal(state));
            foreach (var ch in watchers)
            {
                ch.Writer.TryWrite(b);
            }
        }

        /// <summary>Looks the versions up now, in its own task; the timer looks them up again every Interval. ctx is
        /// the database the channel is read from.</summary>
        public void Start(db.DB ctx, CancellationToken ct) => _ = Task.Run(() => CheckNow(ctx, false, ct), CancellationToken.None);

        /// <summary>Looks the versions up again now, of the channel set: after the look-up under way, if one is.
        /// </summary>
        public Task ChannelChanged(db.DB ctx, CancellationToken ct)
        {
            lock (mu)
            {
                if (state.Checking)
                {
                    again = true;
                    return Task.CompletedTask;
                }
            }
            return CheckNow(ctx, false, ct);
        }

        /// <summary>Go's Check.Check: looks the versions up, unless a look-up is under way (or, when a browser asked, one
        /// was just done: what is known is said again).</summary>
        public async Task CheckNow(db.DB ctx, bool asked, CancellationToken ct)
        {
            lock (mu)
            {
                if (state.Checking)
                {
                    return;
                }
                if (asked && state.CheckedAt != 0 && auth.NowMs() - state.CheckedAt < minRecheckMs)
                {
                    emit();
                    return;
                }
                state.Checking = true;
                emit();
            }
            while (true)
            {
                await lookUp(ctx, ct).ConfigureAwait(false);
                lock (mu)
                {
                    bool again = this.again;
                    this.again = false;
                    if (!again)
                    {
                        emit();
                        return;
                    }
                    state.Checking = true;
                }
            }
        }

        async Task<(string Version, Exception? Err)> ask(Which which, channel.Channel ch, CancellationToken ct)
        {
            try
            {
                return (await lookup(which, ch, ct).ConfigureAwait(false), null);
            }
            catch (Exception e)
            {
                return ("", e);
            }
        }

        // lookUp looks the versions up and keeps them; state.Checking is set, and lookUp clears it.
        async Task lookUp(db.DB ctx, CancellationToken ct)
        {
            channel.Channel ch = channelOf(ctx);

            // Each on its own: the Gasho server's is not there until its first release (404).
            var daemon = Task.Run(() => ask(Daemon, ch, ct), CancellationToken.None);
            var (hv, herr) = await ask(Hub, ch, ct).ConfigureAwait(false);
            var d = await daemon.ConfigureAwait(false);

            lock (mu)
            {
                State before = state;
                // What was known of another channel is not kept.
                if (before.Channel != ch)
                {
                    before = new State();
                }
                var next = new State { Channel = ch, CheckedAt = auth.NowMs() };
                string stable = ch == channel.Stable ? "Stable の" : "";
                if (d.Err is not null)
                {
                    next.Daemon = before.Daemon;
                    next.Error = "最新の版を調べられませんでした：" + d.Err.Message;
                }
                else if (d.Version == "" && stable != "")
                {
                    next.Daemon = before.Daemon;
                    next.Error = "Stable の gasho-daemon の版は、まだ公開されていません。";
                }
                else if (d.Version == "")
                {
                    next.Daemon = before.Daemon;
                    next.Error = "gasho-daemon の版は、まだ公開されていません。";
                }
                else
                {
                    next.Daemon = d.Version;
                }
                if (herr is not null)
                {
                    next.Hub = before.Hub;
                    next.HubError = "Gasho サーバーの" + stable + "最新の版を調べられませんでした：" + herr.Message;
                }
                else if (hv == "" && stable != "")
                {
                    next.Hub = before.Hub;
                    next.HubError = "Stable の Gasho サーバーの版は、まだ公開されていません。";
                }
                else if (hv == "")
                {
                    next.Hub = before.Hub;
                    next.HubError = "Gasho サーバーの版は、まだ公開されていません。";
                }
                else
                {
                    next.Hub = hv;
                }
                next.HubAhead = ch == channel.Stable && next.Hub != "" && Compare(running, next.Hub) > 0;
                state = next;
            }
        }
    }

    /// <summary>Keeps the versions lookup finds, of the channel hub.db keeps (channel.Get, on the look-up's ctx).
    /// </summary>
    public static Check New(Lookup lookup) => new(lookup);
}
