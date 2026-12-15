// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package selfupdate updates the Gasho server from Gasho (hub.update): src/self_update.rs of the Rust gasho-hub, as
// gasho-daemon updates itself and as the TypeScript gasho-hub did (self-update.ts and launcher.ts of
// 4rtofl/Gasho.Legacy 3cbef57). Each version is installed in a folder of its own (install.Layout) and the service runs
// the one `current` links to. An update installs the new version beside the running one (from the releases, package
// release, or as it is when it is there already: that is how Gasho goes back to the version before, the TypeScript one
// too); runs it once to see that it starts and says its version; checks that it opens (migrating) a copy of the
// database (`check-db`); holds new commands and waits for those under way (their answers would be lost); copies the
// database aside (hub.db.before-<version>); writes the trial and switches `current`; and ends with UpdateExitCode, for
// the service manager (systemd: Restart=on-failure, launchd: KeepAlive) to start the new version. Until the switch
// nothing changes, so a failed update leaves the running version as it was.
//
// The new version is on trial until it has been up for a while and its checks passed (Confirm). One that ends before
// that is taken back at its next start, which it makes itself (StartOnTrial): `current` goes back to the version
// before, and it ends for the service to start that one. A Go (or Rust) version does this itself, before anything
// else; a TypeScript version has its launcher do it. Why a version on trial ended goes to last-error.json
// (RecordFailure), for the version before to show.
//
// The files (update.json, trial.json, rollback.json, last-error.json), the folders and the link are those of the
// TypeScript and the Rust gasho-hub: each goes back to the others, and each takes the others' trial.
//
// This file is go/internal/selfupdate/selfupdate.go; Updater.cs and Web.cs are updater.go and web.go.

namespace Gasho.Hub.SelfUpdate;

using System.Globalization;
using System.Text;
using Gasho.Hub.Auth;
using Gasho.Hub.Install;
using Gasho.Hub.Json;
using Gasho.Hub.Release;
using Gasho.Hub.Relay;
using Gasho.Hub.WebRelease;

public static partial class selfupdate
{
    /// <summary>How the Gasho server ends to be started again as another version (EX_TEMPFAIL: the service manager
    /// restarts it).</summary>
    public const int UpdateExitCode = 75;

    static readonly TimeSpan checkTimeout = TimeSpan.FromSeconds(60);

    // exitDelay: after the switch, time for the last step to reach the browsers before the process ends.
    static readonly TimeSpan exitDelay = TimeSpan.FromMilliseconds(500);

    /// <summary>How long a version started by an update is on trial (GASHO_HUB_PROBATION_MS).</summary>
    public const long TrialMs = 60_000;

    /// <summary>The longest trial.</summary>
    public const long TrialMaxMs = 3_600_000;

    /// <summary>How long an update waits for the commands under way, before it gives up and changes nothing.</summary>
    public static readonly TimeSpan Drain = TimeSpan.FromSeconds(120);

    /// <summary>How often the commands under way are looked at while an update waits for them.</summary>
    public static readonly TimeSpan DrainPoll = TimeSpan.FromMilliseconds(500);

    // rollbackShownMs is how long a version that went back by itself is told about.
    const long rollbackShownMs = 7L * 24 * 3_600_000;

    /// <summary>Why a version on trial ended, when it did not record it (it was killed, or ended without saying why).
    /// </summary>
    public const string EndedUnconfirmed = "起動したあと、確かめが済む前に止まりました。";

    /// <summary>Why new commands are refused while an update waits for those under way.</summary>
    public const string Holding = relay.Updating;

    /// <summary>The time in milliseconds.</summary>
    public static long NowMs() => auth.NowMs();

    /// <summary>How long a version started by an update is on trial: GASHO_HUB_PROBATION_MS when it is a number of
    /// milliseconds up to TrialMaxMs, else TrialMs.</summary>
    public static long TrialMsOf(string value, bool set)
    {
        if (!set)
        {
            return TrialMs;
        }
        double? n = parseFloat(strings.TrimSpace(value));
        if (n is not { } f || double.IsInfinity(f) || double.IsNaN(f))
        {
            return TrialMs;
        }
        long ms = (long)Math.Round(f, MidpointRounding.AwayFromZero);
        if (ms <= 0 || ms > TrialMaxMs)
        {
            return TrialMs;
        }
        return ms;
    }

    /// <summary>strconv.ParseFloat(s, 64): a decimal number (1.5, 1e3, .5), or a hexadecimal one with its exponent
    /// (0x1p4), each with a sign; "inf", "infinity" and "nan" in any case; null for what Go refuses. A number too large
    /// is an infinity (ParseFloat's ErrRange: the default either way).</summary>
    static double? parseFloat(string s)
    {
        string t = s;
        bool negative = false;
        if (t.StartsWith('+') || t.StartsWith('-'))
        {
            negative = t[0] == '-';
            t = t[1..];
        }
        switch (t.ToLowerInvariant())
        {
            case "inf" or "infinity":
                return negative ? double.NegativeInfinity : double.PositiveInfinity;
            case "nan" when s == t:
                return double.NaN;
        }
        if (t.StartsWith("0x", StringComparison.OrdinalIgnoreCase))
        {
            double? hex = parseHex(t[2..]);
            return hex is { } h ? (negative ? -h : h) : null;
        }
        bool digits = false;
        foreach (char c in t)
        {
            if (c is >= '0' and <= '9')
            {
                digits = true;
            }
            else if (c is not ('.' or 'e' or 'E' or '+' or '-'))
            {
                return null;
            }
        }
        if (!digits || !double.TryParse(t, NumberStyles.AllowDecimalPoint | NumberStyles.AllowExponent, CultureInfo.InvariantCulture, out double v))
        {
            return null;
        }
        return negative ? -v : v;
    }

    /// <summary>The hexadecimal float after its 0x: digits, maybe a point, and its p exponent (which Go requires).
    /// Underscores may separate the digits, as after a base prefix Go lets them.</summary>
    static double? parseHex(string t)
    {
        int p = t.IndexOfAny(['p', 'P']);
        if (p < 0)
        {
            return null;
        }
        string mantissa = t[..p], exponent = t[(p + 1)..];
        if (!underscoresOK("0x" + mantissa))
        {
            return null;
        }
        mantissa = mantissa.Replace("_", "", StringComparison.Ordinal);
        double m = 0;
        int scale = 0;
        bool point = false, any = false;
        foreach (char c in mantissa)
        {
            if (c == '.')
            {
                if (point)
                {
                    return null;
                }
                point = true;
                continue;
            }
            int d = c switch
            {
                >= '0' and <= '9' => c - '0',
                >= 'a' and <= 'f' => c - 'a' + 10,
                >= 'A' and <= 'F' => c - 'A' + 10,
                _ => -1,
            };
            if (d < 0)
            {
                return null;
            }
            any = true;
            m = (m * 16) + d;
            if (point)
            {
                scale -= 4;
            }
        }
        if (!any || exponent == "" || !int.TryParse(exponent, NumberStyles.AllowLeadingSign, CultureInfo.InvariantCulture, out int e))
        {
            return null;
        }
        return m * Math.Pow(2, scale + e);
    }

    /// <summary>strconv's underscoreOK: each underscore is between two digits, or between the base prefix and a digit.
    /// </summary>
    static bool underscoresOK(string s)
    {
        for (int i = 0; i < s.Length; i++)
        {
            if (s[i] != '_')
            {
                continue;
            }
            bool before = i > 0 && (Uri.IsHexDigit(s[i - 1]) || (i == 2 && s[1] is 'x' or 'X'));
            bool after = i + 1 < s.Length && Uri.IsHexDigit(s[i + 1]);
            if (!before || !after)
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>TrialMsOf GASHO_HUB_PROBATION_MS.</summary>
    public static long TrialMsFromEnv()
    {
        string? v = os.LookupEnv("GASHO_HUB_PROBATION_MS");
        return TrialMsOf(v ?? "", v is not null);
    }

    /// <summary>The last update that went through (update.json), or the last one that went back by itself
    /// (rollback.json).</summary>
    public record struct Record
    {
        public Record()
        {
        }

        /// <summary>The version it came from.</summary>
        public string From { get; set; } = "";

        /// <summary>The version it went to.</summary>
        public string To { get; set; } = "";

        /// <summary>When (Unix ms).</summary>
        public long At { get; set; }

        /// <summary>Why it went back, when it was recorded.</summary>
        public string? Error { get; set; }
    }

    /// <summary>An update on trial (trial.json): the version it came from and went to, and how many times the new one
    /// was started.</summary>
    public record struct Trial
    {
        public Trial()
        {
        }

        /// <summary>The version it came from.</summary>
        public string From { get; set; } = "";

        /// <summary>The version it went to.</summary>
        public string To { get; set; } = "";

        /// <summary>When it was switched (Unix ms).</summary>
        public long At { get; set; }

        /// <summary>How many times the new version was started.</summary>
        public long Starts { get; set; }
    }

    /// <summary>A JSON object with its keys in the order given (as JSON.stringify writes an object literal); a null
    /// value is left out.</summary>
    internal sealed class obj(params (string Key, object? Value)[] fields) : json.Marshaler
    {
        public byte[] MarshalJSON()
        {
            var b = new StringBuilder("{");
            bool first = true;
            foreach (var (key, value) in fields)
            {
                if (value is null)
                {
                    continue;
                }
                if (!first)
                {
                    b.Append(',');
                }
                first = false;
                b.Append(Encoding.UTF8.GetString(json.Marshal(key))).Append(':').Append(json.StringifyString(value));
            }
            return Encoding.UTF8.GetBytes(b.Append('}').ToString());
        }
    }

    internal static obj trialJSON(Trial t) => new(("from", t.From), ("to", t.To), ("at", t.At), ("starts", t.Starts));

    internal static Dictionary<string, object?>? readJSON(string file)
    {
        byte[] data;
        try
        {
            data = File.ReadAllBytes(file);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return null;
        }
        return json.TryUnmarshal(data, out object? v) && v is Dictionary<string, object?> m ? m : null;
    }

    // number is a number of a record as JSON has it (typeof x === "number"): whole milliseconds.
    static long? number(object? v) =>
        v is double n && !double.IsInfinity(n) && !double.IsNaN(n) ? (long)n : null;

    /// <summary>Reads update.json or rollback.json; null when it is not there or not one.</summary>
    public static Record? ReadRecord(string file)
    {
        var r = readJSON(file);
        if (r is null || r.GetValueOrDefault("from") is not string from || r.GetValueOrDefault("to") is not string to ||
            number(r.GetValueOrDefault("at")) is not { } at)
        {
            return null;
        }
        var rec = new Record { From = from, To = to, At = at };
        if (r.GetValueOrDefault("error") is string e)
        {
            rec.Error = e;
        }
        return rec;
    }

    /// <summary>Reads trial.json; null when it is not there or not one.</summary>
    public static Trial? ReadTrial(string file)
    {
        var t = readJSON(file);
        if (t is null || t.GetValueOrDefault("from") is not string from || t.GetValueOrDefault("to") is not string to ||
            !install.IsVersion(from) || !install.IsVersion(to))
        {
            return null;
        }
        return new Trial { From = from, To = to, At = number(t.GetValueOrDefault("at")) ?? 0, Starts = number(t.GetValueOrDefault("starts")) ?? 0 };
    }

    /// <summary>Writes a file aside and renames it over the file, so that it is never read half written
    /// (JSON.stringify(v, null, 2)).</summary>
    public static void WriteJSON(string file, object? value)
    {
        byte[] text = indent(json.Stringify(value));
        string tmp = $"{file}.{Environment.ProcessId}.tmp";
        writeFile(tmp, [.. text, (byte)'\n']);
        rename(tmp, file);
    }

    /// <summary>json.Indent(dst, compact, "", "  "): a value and a key on each line, an empty object or array as it is.
    /// </summary>
    static byte[] indent(byte[] compact)
    {
        var b = new List<byte>(compact.Length * 2);
        int depth = 0;
        bool inString = false, escaped = false, open = false;
        void newline()
        {
            b.Add((byte)'\n');
            for (int i = 0; i < depth; i++)
            {
                b.Add((byte)' ');
                b.Add((byte)' ');
            }
        }
        foreach (byte c in compact)
        {
            if (inString)
            {
                b.Add(c);
                if (escaped)
                {
                    escaped = false;
                }
                else if (c == '\\')
                {
                    escaped = true;
                }
                else if (c == '"')
                {
                    inString = false;
                }
                continue;
            }
            if (open)
            {
                // A value after { or [: on a line of its own, unless it closes them at once.
                open = false;
                if (c is (byte)'}' or (byte)']')
                {
                    depth--;
                    b.Add(c);
                    continue;
                }
                newline();
            }
            switch (c)
            {
                case (byte)'"':
                    inString = true;
                    b.Add(c);
                    break;
                case (byte)'{' or (byte)'[':
                    b.Add(c);
                    depth++;
                    open = true;
                    break;
                case (byte)',':
                    b.Add(c);
                    newline();
                    break;
                case (byte)':':
                    b.Add(c);
                    b.Add((byte)' ');
                    break;
                case (byte)'}' or (byte)']':
                    depth--;
                    newline();
                    b.Add(c);
                    break;
                default:
                    b.Add(c);
                    break;
            }
        }
        return [.. b];
    }

    // os.WriteFile(file, data, 0o644): Go's *PathError when it cannot be.
    static void writeFile(string file, byte[] data)
    {
        try
        {
            using var f = release.CreateFile(file, FileMode.Create, release.FileMode644);
            f.Write(data);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"open {file}: {syscall.ErrorText(e)}", e);
        }
    }

    // os.Rename: Go's *LinkError when it cannot be.
    static void rename(string from, string to)
    {
        try
        {
            webrelease.Rename(from, to);
        }
        catch (syscall.Errno e)
        {
            throw new GoError($"rename {from} {to}: {e.Message}", e);
        }
    }

    // errText is what a *PathError or *LinkError says after its paths; another error says its Message.
    static string errText(Exception e) => e is GoError { InnerException: syscall.Errno x } ? x.Message : syscall.ErrorText(e);

    // os.MkdirAll(dir, 0o755).
    internal static void mkdirAll(string dir) => release.MkdirAll(dir);

    // os.Remove: a file, a link or an empty folder; what is not there, or cannot be removed, is let be.
    internal static void remove(string path)
    {
        try
        {
            if (new FileInfo(path) is { LinkTarget: not null } or { Exists: true })
            {
                File.Delete(path);
            }
            else if (Directory.Exists(path))
            {
                Directory.Delete(path);
            }
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
        }
    }

    // os.RemoveAll: path and all in it (a link itself, not what it leads to); what cannot be removed is said.
    internal static void removeAll(string path)
    {
        var info = new FileInfo(path);
        if (info.LinkTarget is not null || info.Exists)
        {
            File.Delete(path);
        }
        else if (Directory.Exists(path))
        {
            Directory.Delete(path, recursive: true);
        }
    }

    // removeAll, its error let be (`_ = os.RemoveAll(path)`).
    internal static void removeAllQuietly(string path)
    {
        try
        {
            removeAll(path);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
        }
    }

    // exists: os.Lstat succeeds.
    internal static bool exists(string path) => new FileInfo(path) is { LinkTarget: not null } or { Exists: true } || Directory.Exists(path);

    /// <summary>Whether versions/&lt;version&gt; holds a version that can be started: gasho-hub that may be run, or the
    /// TypeScript one's cli.js. A folder that another process is still putting in place (or removing) is not one.
    /// </summary>
    public static bool Startable(install.Layout l, string version)
    {
        string dir = install.VersionDir(l, version);
        return install.Executable(install.BinaryIn(dir)) || install.IsFile(install.CLIIn(dir));
    }

    static GoError notStartable(install.Layout l, string version) =>
        new($"{install.VersionDir(l, version)} is not a whole version (no gasho-hub to run)");

    /// <summary>Points `current` at version, at once: the link is made aside and renamed over the old one. Refused
    /// unless the version is there whole (Startable), so that `current` never links to a folder half put in place or
    /// removed.</summary>
    public static void SwitchTo(install.Layout l, string version)
    {
        if (!Startable(l, version))
        {
            throw notStartable(l, version);
        }
        string tmp = $"{l.Current}.{Environment.ProcessId}";
        try
        {
            mkdirAll(l.Root);
            remove(tmp);
            File.CreateSymbolicLink(tmp, filepath.Join("versions", version));
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"symlink {filepath.Join("versions", version)} {tmp}: {syscall.ErrorText(e)}", e);
        }
        rename(tmp, l.Current);
    }

    /// <summary>The version `current` links to; "" when it links to none.</summary>
    public static string CurrentVersion(install.Layout l)
    {
        string? target;
        try
        {
            target = new FileInfo(l.Current).LinkTarget;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return "";
        }
        if (target is null)
        {
            return "";
        }
        string version = filepath.Base(target);
        return install.IsVersion(version) ? version : "";
    }

    /// <summary>Orders x.y.z versions by their numbers.</summary>
    public static int CompareVersions(string a, string b)
    {
        static ulong[] parts(string s) => [.. s.Split('.').Select(p => strconv.ParseUint(p, 64) ?? 0)];
        ulong[] pa = parts(a), pb = parts(b);
        for (int i = 0; i < pa.Length && i < pb.Length; i++)
        {
            if (pa[i] != pb[i])
            {
                return pa[i] < pb[i] ? -1 : 1;
            }
        }
        return pa.Length - pb.Length;
    }

    // os.ReadDir: the names in dir, sorted; none when it cannot be read.
    internal static List<string> readDir(string dir)
    {
        List<string> names;
        try
        {
            names = [.. Directory.EnumerateFileSystemEntries(dir).Select(Path.GetFileName).OfType<string>()];
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return [];
        }
        names.Sort(StringComparer.Ordinal);
        return names;
    }

    /// <summary>The versions installed in `versions` (Go, Rust or TypeScript), oldest first.</summary>
    public static List<string> InstalledVersions(install.Layout l, string node)
    {
        var names = new List<string>();
        foreach (string n in readDir(l.Versions))
        {
            if (install.IsVersion(n) && install.ProgramIn(install.VersionDir(l, n), node) is not null)
            {
                names.Add(n);
            }
        }
        // sort.SliceStable.
        return [.. names.OrderBy(n => n, Comparer<string>.Create(CompareVersions))];
    }

    /// <summary>Starts the trial of to: written before `current` is switched, so that the new version's starts are
    /// counted.</summary>
    public static void BeginTrial(install.Layout l, string from, string to, long now)
    {
        if (!Startable(l, to))
        {
            throw notStartable(l, to);
        }
        try
        {
            mkdirAll(l.Root);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"mkdir {l.Root}: {syscall.ErrorText(e)}", e);
        }
        remove(l.LastErrorFile);
        WriteJSON(l.TrialFile, trialJSON(new Trial { From = from, To = to, At = now }));
        SwitchTo(l, to);
    }

    /// <summary>What gasho-hub `start`, as the service, does first.</summary>
    public enum PlanKind
    {
        /// <summary>No trial, or a trial of `current` that is not this version (started by hand): start.</summary>
        PlanStart,

        /// <summary>A trial of another version than `current` (a switch that did not finish, one done by hand): forget
        /// it, start.</summary>
        PlanDropTrial,

        /// <summary>The first start of this version on trial: count it, then start.</summary>
        PlanTry,

        /// <summary>This version on trial started before and ended without being confirmed: go back to the version
        /// before.</summary>
        PlanRollback,
    }

    // Go's names: selfupdate.PlanStart, selfupdate.PlanDropTrial, selfupdate.PlanTry, selfupdate.PlanRollback.
    public const PlanKind PlanStart = PlanKind.PlanStart;
    public const PlanKind PlanDropTrial = PlanKind.PlanDropTrial;
    public const PlanKind PlanTry = PlanKind.PlanTry;
    public const PlanKind PlanRollback = PlanKind.PlanRollback;

    /// <summary>What gasho-hub `start`, as the service, does first, by the trial on record (hasTrial) and the version
    /// `current` links to.</summary>
    public static PlanKind PlanStartOf(Trial trial, bool hasTrial, string current, string version)
    {
        if (!hasTrial)
        {
            return PlanStart;
        }
        if (trial.To != current)
        {
            return PlanDropTrial;
        }
        if (trial.To != version)
        {
            return PlanStart;
        }
        if (trial.Starts >= 1)
        {
            return PlanRollback;
        }
        return PlanTry;
    }

    /// <summary>What gasho-hub `start`, as the service, does before anything else (the TypeScript launcher's launch):
    /// counts its start when it is on trial, or takes it back when it started before and was not confirmed: `current`
    /// goes back to the version before, with why (rollback.json). It returns the version it went back to ("" when it did
    /// not); the process then ends with UpdateExitCode, for the service to start that one. Nothing here may fail the
    /// start: what cannot be read is no trial, and what cannot be written is logged.</summary>
    public static string StartOnTrial(install.Layout l, string version, Action<string> log, long now)
    {
        Trial? read = ReadTrial(l.TrialFile);
        Trial trial = read ?? new Trial();
        switch (PlanStartOf(trial, read is not null, CurrentVersion(l), version))
        {
            case PlanStart:
                return "";
            case PlanDropTrial:
                remove(l.TrialFile);
                return "";
            case PlanTry:
                trial.Starts++;
                try
                {
                    WriteJSON(l.TrialFile, trialJSON(trial));
                }
                catch (GoError e)
                {
                    log($"could not count the start on trial: {e.Message}");
                }
                return "";
        }
        string from = trial.From, to = trial.To;
        if (install.ProgramIn(install.VersionDir(l, from), "node") is null)
        {
            log($"{to} did not start well, but {from} is not installed any more; staying with {to}");
            remove(l.TrialFile);
            return "";
        }
        string why = EndedUnconfirmed;
        if (readJSON(l.LastErrorFile) is { } last && last.GetValueOrDefault("message") is string { Length: > 0 } m)
        {
            why = m;
        }
        try
        {
            SwitchTo(l, from);
        }
        catch (GoError e)
        {
            log($"{to} did not start well, but could not go back to {from}: {e.Message}");
            return "";
        }
        // The version before serves the screen itself, on gasho-web's port.
        if (ServesScreen(install.VersionDir(l, from)))
        {
            try
            {
                webrelease.Stop(CancellationToken.None).GetAwaiter().GetResult();
            }
            catch (GoError e)
            {
                log($"could not stop gasho-web for {from}: {e.Message}");
            }
        }
        var back = new obj(("from", to), ("to", from), ("error", why), ("at", now));
        try
        {
            WriteJSON(l.RollbackFile, back);
        }
        catch (GoError e)
        {
            log($"could not write {l.RollbackFile}: {e.Message}");
        }
        remove(l.TrialFile);
        remove(l.LastErrorFile);
        log($"{to} did not start well; went back to {from}: {why}");
        return from;
    }

    /// <summary>A stop of version on trial (SIGTERM, a restart of the machine, the port still held by the version
    /// before) is not a failure: its next start tries it again. By the trial on record, so that it holds from the moment
    /// StartOnTrial counted the start.</summary>
    public static void StoppedOnTrial(install.Layout l, string version)
    {
        if (ReadTrial(l.TrialFile) is not { } trial || trial.To != version || trial.Starts == 0)
        {
            return;
        }
        trial.Starts = 0;
        // When it cannot be written, the next start goes back: better than not starting at all.
        try
        {
            WriteJSON(l.TrialFile, trialJSON(trial));
        }
        catch (GoError)
        {
        }
    }

    /// <summary>Writes, on trial, why version is ending: its next start goes back to the version before, with it.
    /// </summary>
    public static void RecordFailure(install.Layout l, string version, string message, long now)
    {
        if (ReadTrial(l.TrialFile) is not { } trial || trial.To != version || trial.Starts == 0)
        {
            return;
        }
        // 2000 UTF-16 code units at most; a pair cut in two is written as U+FFFD, as Go's utf16.Decode reads it.
        if (message.Length > 2000)
        {
            message = message[..2000];
        }
        try
        {
            WriteJSON(l.LastErrorFile, new obj(("message", message), ("at", now)));
        }
        catch (GoError)
        {
        }
    }

    // base36 is Date.now().toString(36).
    internal static string base36(long n)
    {
        n = Math.Max(n, 0);
        if (n == 0)
        {
            return "0";
        }
        var b = new StringBuilder();
        while (n > 0)
        {
            b.Insert(0, "0123456789abcdefghijklmnopqrstuvwxyz"[(int)(n % 36)]);
            n /= 36;
        }
        return b.ToString();
    }

    /// <summary>A hidden folder of `versions` to put version together in, before it is renamed into place (Prune
    /// removes one an install left).</summary>
    public static string StagingDir(install.Layout l, string version) =>
        filepath.Join(l.Versions, $".{version}-{Environment.ProcessId}-{base36(NowMs())}");

    /// <summary>Whether dir holds a whole release: gasho-hub that may be run. Since 1.2.0 a release has no screen:
    /// gasho-web serves it (4rtofl/Gasho.Epic#4).</summary>
    public static bool WholeRelease(string dir) => install.Executable(install.BinaryIn(dir));

    /// <summary>Whether the version in dir serves the screen itself, on 7740 (the versions before 1.2.0, the TypeScript
    /// ones too): going back to it, gasho-web is stopped to free its port.</summary>
    public static bool ServesScreen(string dir) =>
        install.IsFile(filepath.Join(dir, install.Web, "index.html")) || install.IsFile(install.CLIIn(dir));

    /// <summary>Renames a release put together in staged (a hidden folder of `versions`) into versions/&lt;version&gt;,
    /// replacing a folder there that is not a whole install.</summary>
    public static string FinishVersion(install.Layout l, string version, string staged) => finishVersion(l, version, staged, false);

    // finishVersion is FinishVersion of a release that must have its screen (screen: a version before 1.2.0), or not.
    static string finishVersion(install.Layout l, string version, string staged, bool screen)
    {
        string dir = install.VersionDir(l, version);
        if (!WholeRelease(staged))
        {
            throw new GoError($"Gasho サーバー {version} の tarball に gasho-hub がありません。");
        }
        if (screen && !ServesScreen(staged))
        {
            throw new GoError($"Gasho サーバー {version} の tarball に、gasho-hub と web/index.html がそろっていません。");
        }
        removeAllQuietly(dir);
        try
        {
            webrelease.Rename(staged, dir);
        }
        catch (syscall.Errno e)
        {
            throw new GoError($"{dir}: {e.Message}", e);
        }
        return dir;
    }

    /// <summary>Installs version in its folder of `versions` from the releases at releases, unless it is there (then it
    /// is used as it is, the TypeScript one too). It returns its folder and whether it was installed now. The tarball is
    /// downloaded and unpacked beside the versions in hidden places (removed whatever happens), checked, and renamed into
    /// place, so that a folder of `versions` is always a whole install.</summary>
    public static Task<(string Dir, bool Installed)> InstallVersion(install.Layout l, string version, string node, string releases, CancellationToken ct) =>
        InstallVersionOf(l, version, node, releases, null, ct);

    /// <summary>InstallVersion with the release's manifest, when it was fetched already (null: fetched here).</summary>
    public static async Task<(string Dir, bool Installed)> InstallVersionOf(install.Layout l, string version, string node, string releases, release.Manifest? manifest, CancellationToken ct)
    {
        string dir = install.VersionDir(l, version);
        if (install.ProgramIn(dir, node) is not null)
        {
            return (dir, false);
        }
        if (strings.Cut(version, ".").Before != "1")
        {
            if (version.StartsWith("0.", StringComparison.Ordinal))
            {
                throw new GoError($"Gasho サーバー {version} は TS 版（npm の 0.x）で、このマシンに入っていないので、Gasho からは入れられません。TS 版へは、入っている版（前の版）にだけ戻せます。");
            }
            throw new GoError($"Gasho サーバー {version} は 1.x ではないので、この版からは更新できません。");
        }
        release.Manifest m = manifest ?? await release.FetchManifest(releases, version, ct).ConfigureAwait(false);
        string machine = install.Machine();
        if (!m.Platforms.TryGetValue(machine, out release.Asset asset))
        {
            throw new GoError($"Gasho サーバー {version} には、このマシン（{machine}）のものがありません。");
        }
        try
        {
            mkdirAll(l.Versions);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"{l.Versions}: {syscall.ErrorText(e)}", e);
        }
        string staged = StagingDir(l, version);
        string tarball = staged + ".tar.gz";
        try
        {
            await release.Download(release.AssetURL(releases, version, asset), asset, tarball, ct).ConfigureAwait(false);
            mkdir(staged);
            release.Unpack(tarball, staged);
            return (finishVersion(l, version, staged, !m.GashoWeb), true);
        }
        finally
        {
            removeAllQuietly(staged);
            remove(tarball);
        }
    }

    // os.Mkdir(dir, 0o755): refused when it is there.
    static void mkdir(string dir)
    {
        if (exists(dir))
        {
            throw new GoError($"{dir}: file exists");
        }
        try
        {
            release.MkdirAll(dir);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"{dir}: {syscall.ErrorText(e)}", e);
        }
    }

    // run runs a command for an update: its stdout, or the end of what it said.
    static async Task<string> run(List<string> argv, string cwd, TimeSpan timeout, CancellationToken ct)
    {
        var ran = await webrelease.Run(argv, cwd, null, timeout, ct).ConfigureAwait(false);
        if (ran.TimedOut)
        {
            throw errors.New("時間がかかりすぎたので止めました");
        }
        string output = webrelease.Text(ran.Stdout);
        if (ran.Err is null)
        {
            return output;
        }
        string text = webrelease.Text(ran.Stderr) + "\n" + output;
        string[] lines = strings.TrimSpace(text).Split('\n');
        string said = string.Join('\n', lines[Math.Max(0, lines.Length - 5)..]);
        if (said == "")
        {
            throw new GoError($"Command failed: {string.Join(' ', argv)} ({ran.Err})");
        }
        throw new GoError(said);
    }

    /// <summary>Copies the database to a file (a consistent copy while the Gasho server keeps it open).</summary>
    public delegate void CopyDB(string to, CancellationToken ct);

    /// <summary>The copy of a database that is not there: nothing.</summary>
    public static void NoDB(string to, CancellationToken ct)
    {
    }

    /// <summary>Checks an installed version before anything changes: it runs and says it is version (and a TypeScript
    /// version's launcher loads); and it opens (migrating) a copy of the database, when there is one. The error says why
    /// it does not pass, in words for the screen.</summary>
    public static Task CheckVersion(string dir, string version, string node, string dbFile, string scratch, CopyDB copyDB, CancellationToken ct) =>
        CheckVersionOf(dir, version, node, dbFile, scratch, copyDB, false, ct);

    /// <summary>CheckVersion of a version that must serve its screen (screen: one before 1.2.0, which an update goes
    /// back to), or of one that leaves it to gasho-web, whose screen is not looked for.</summary>
    public static async Task CheckVersionOf(string dir, string version, string node, string dbFile, string scratch, CopyDB copyDB, bool screen, CancellationToken ct)
    {
        List<string> argv = install.ProgramIn(dir, node) ?? [install.BinaryIn(dir)];
        List<string> with(params string[] args) => [.. argv, .. args];
        string output;
        try
        {
            output = await run(with("version"), dir, checkTimeout, ct).ConfigureAwait(false);
        }
        catch (GoError e)
        {
            throw new GoError($"入れた Gasho サーバー {version} が起動しませんでした：{e.Message}", e);
        }
        string[] lines = strings.TrimSpace(output).Split('\n');
        string said = strings.TrimSpace(lines[^1]);
        if (said != version)
        {
            if (said == "")
            {
                said = "不明な版";
            }
            throw new GoError($"入れた Gasho サーバーが {version} ではなく {said} でした。");
        }
        bool ts = !install.Executable(install.BinaryIn(dir));
        string web = install.WebIn(dir);
        var needed = new List<string>();
        if (screen)
        {
            needed.Add(filepath.Join(web, "index.html"));
            needed.Add(filepath.Join(web, "build.json"));
        }
        if (ts)
        {
            needed.Add(install.TSLauncherIn(dir));
        }
        foreach (string file in needed)
        {
            if (!File.Exists(file) && !Directory.Exists(file))
            {
                string shown = file;
                string rel = Path.GetRelativePath(dir, file);
                if (!rel.StartsWith("..", StringComparison.Ordinal))
                {
                    shown = rel;
                }
                throw new GoError($"入れた Gasho サーバー {version} に {shown} がありません。");
            }
        }
        if (ts)
        {
            try
            {
                await run([node, install.TSLauncherIn(dir), "--check"], dir, checkTimeout, ct).ConfigureAwait(false);
            }
            catch (GoError e)
            {
                throw new GoError($"入れた Gasho サーバー {version} の launcher が動きませんでした：{e.Message}", e);
            }
        }
        if (!File.Exists(dbFile) && !Directory.Exists(dbFile))
        {
            return;
        }
        try
        {
            mkdirAll(scratch);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new GoError($"{scratch}: {syscall.ErrorText(e)}", e);
        }
        string copy = filepath.Join(scratch, $".check-db-{Environment.ProcessId}-{base36(NowMs())}.db");
        try
        {
            copyDB(copy, ct);
            try
            {
                await run(with("check-db", copy), dir, checkTimeout, ct).ConfigureAwait(false);
            }
            catch (GoError e)
            {
                throw new GoError($"入れた Gasho サーバー {version} では、データベース（の写し）を開けませんでした：{e.Message}", e);
            }
        }
        finally
        {
            RemoveDB(copy);
        }
    }

    /// <summary>Removes a database file with its write-ahead log.</summary>
    public static void RemoveDB(string file)
    {
        foreach (string suffix in (string[])["", "-wal", "-shm"])
        {
            remove(file + suffix);
        }
    }

    /// <summary>The copy of the database kept before an update to version (to go back by hand if ever needed).
    /// </summary>
    public static string DBCopyBefore(string dbFile, string version) => dbFile + ".before-" + version;

    /// <summary>Puts the TypeScript launcher beside `current`, for a TypeScript version, from that version when it is
    /// not there (the service's script runs it; the TypeScript gasho-hub puts its own there once confirmed).</summary>
    public static void EnsureLauncher(install.Layout l, string dir)
    {
        if (!install.IsFile(install.CLIIn(dir)) || install.IsFile(l.Launcher))
        {
            return;
        }
        string tmp = $"{l.Launcher}.{Environment.ProcessId}.tmp";
        try
        {
            byte[] data;
            try
            {
                data = File.ReadAllBytes(install.TSLauncherIn(dir));
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                throw new GoError($"open {install.TSLauncherIn(dir)}: {syscall.ErrorText(e)}", e);
            }
            writeFile(tmp, data);
            rename(tmp, l.Launcher);
        }
        catch (GoError e)
        {
            throw new GoError($"{l.Launcher}: {errText(e)}", e);
        }
    }
}
