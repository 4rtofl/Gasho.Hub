// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The update of this Gasho server from Gasho (Updater): whether it can be, the one under way, and this version's trial
// (go/internal/selfupdate/updater.go).

namespace Gasho.Hub.SelfUpdate;

using Gasho.Hub.HubLog;
using Gasho.Hub.Install;
using Gasho.Hub.Release;
using Gasho.Hub.Relay;
using Gasho.Hub.Service;
using Gasho.Hub.WebRelease;

public static partial class selfupdate
{
    /// <summary>How this gasho-hub was installed and runs, for updates from Gasho.</summary>
    public record struct Setup
    {
        public Setup()
        {
        }

        /// <summary>How it was installed.</summary>
        public install.Install Install { get; set; }

        /// <summary>Where the versions are.</summary>
        public install.Layout Layout { get; set; }

        /// <summary>Run as the service (service.RunAsService).</summary>
        public bool Service { get; set; }

        /// <summary>The service's file ("" when there is none): an update to a Go version checks that it runs the script
        /// that starts one.</summary>
        public string ServiceFile { get; set; } = "";
    }

    /// <summary>What the Updater works with.</summary>
    public record struct Options
    {
        public Options()
        {
        }

        /// <summary>How this gasho-hub was installed and runs.</summary>
        public Setup Setup { get; set; }

        /// <summary>The running version.</summary>
        public string Version { get; set; } = "";

        /// <summary>The Node.js a TypeScript version runs on.</summary>
        public string Node { get; set; } = "";

        /// <summary>Where the versions are downloaded from (install.ReleasesBase).</summary>
        public string Releases { get; set; } = "";

        /// <summary>hub.db.</summary>
        public string DBFile { get; set; } = "";

        /// <summary>Copies the database (NoDB when null).</summary>
        public CopyDB? CopyDB { get; set; }

        /// <summary>The commands under way that an update waits for.</summary>
        public Func<int>? InFlight { get; set; }

        /// <summary>Refuses new commands with why, or takes them again ("").</summary>
        public Action<string>? Hold { get; set; }

        /// <summary>Info changed (sent to the browsers).</summary>
        public Action? Changed { get; set; }

        /// <summary>Ends the process (with the code), for the service to start the new version.</summary>
        public Action<int>? Exit { get; set; }

        /// <summary>How long an update waits for the commands under way.</summary>
        public TimeSpan Drain { get; set; }

        /// <summary>How often the commands under way are looked at meanwhile.</summary>
        public TimeSpan Poll { get; set; }

        /// <summary>The time in milliseconds (NowMs when null).</summary>
        public Func<long>? Now { get; set; }

        /// <summary>Writes a line of the log (hublog.Log by default).</summary>
        public Action<string>? Log { get; set; }

        /// <summary>Where gasho-web's releases are (webrelease.ReleasesBase), for an update to a version that moves to
        /// gasho-web (Web.cs).</summary>
        public string WebReleases { get; set; } = "";

        /// <summary>What decides where the Gasho server and gasho-web listen (PortSettingFromEnv by default).</summary>
        public Func<PortSetting>? PortSetting { get; set; }

        /// <summary>The connected gasho-daemons that would not follow the Gasho server to its new port (null: none is
        /// asked about).</summary>
        public Func<CancellationToken, Task<List<relay.NotFollowing>>>? NotFollowing { get; set; }

        /// <summary>Gets gasho-web ready in web-release/ (l, base; webrelease.Prepare by default).</summary>
        public Func<install.Layout, string, CancellationToken, Task<webrelease.Prepared>>? PrepareWeb { get; set; }

        /// <summary>This Gasho server's port, which gasho-web must say it is on.</summary>
        public int HubPort { get; set; }

        /// <summary>Starts and stops gasho-web (on this machine by default).</summary>
        public WebControl? Web { get; set; }
    }

    sealed class state
    {
        public Dictionary<string, object?>? progress;
        public Dictionary<string, object?>? failed;
        public List<string> installed = [];
        public string previous = "";
        public Dictionary<string, object?>? rolledBack;

        // trial is this version's trial, when it was started by an update as the service and is not confirmed yet.
        public Trial trial = new();
        public bool hasTrial;
    }

    /// <summary>The update of this Gasho server from Gasho: whether it can be, the one under way, and this version's
    /// trial.</summary>
    public sealed partial class Updater
    {
        // o is what it works with, its defaults filled in (New); a test changes them.
        internal Options o;
        readonly Lock mu = new();
        readonly state s = new();

        internal Updater(Options o) => this.o = o;

        // The defaults New fills in.
        Action<string> log => o.Log!;
        Func<long> now => o.Now!;

        /// <summary>Where the versions are.</summary>
        public install.Layout Layout() => o.Setup.Layout;

        bool managed() => o.Setup.Install.Managed;

        /// <summary>Reads the versions installed beside this one, the one it replaced, its trial and what went back by
        /// itself.</summary>
        public void Load()
        {
            if (!managed())
            {
                return;
            }
            install.Layout l = Layout();
            string version = o.Version;
            var installed = InstalledVersions(l, o.Node);
            Trial? trial = ReadTrial(l.TrialFile);
            Record? record = ReadRecord(l.UpdateFile);
            Record? back = ReadRecord(l.RollbackFile);
            long at = now();
            lock (mu)
            {
                // Only the service's process counts its starts (StartOnTrial); one started by hand is not on trial.
                s.hasTrial = trial is { } t && o.Setup.Service && t.To == version;
                s.trial = trial ?? new Trial();
                // On trial, the version to go back to is the one the trial came from; after it, the one the record names.
                string from = "";
                if (s.hasTrial)
                {
                    from = s.trial.From;
                }
                else if (record is { } r && r.To == version)
                {
                    from = r.From;
                }
                s.previous = installed.Contains(from) ? from : "";
                s.installed = installed;
                s.rolledBack = null;
                if (back is { } b && b.To == version && at - b.At < rollbackShownMs)
                {
                    var rb = new Dictionary<string, object?> { ["from"] = b.From, ["to"] = b.To, ["at"] = b.At };
                    if (b.Error is not null)
                    {
                        rb["error"] = b.Error;
                    }
                    s.rolledBack = rb;
                }
                if (s.hasTrial && s.progress is null)
                {
                    s.progress = progress(version, "trial", s.trial.At);
                }
            }
        }

        /// <summary>Whether this version is on trial (just started by an update).</summary>
        public bool OnTrial()
        {
            lock (mu)
            {
                return s.hasTrial;
            }
        }

        /// <summary>HubUpdateInfo of @gasho/protocol.</summary>
        public Dictionary<string, object?> Info()
        {
            if (!managed())
            {
                return RepoInfo();
            }
            if (!o.Setup.Service)
            {
                return new Dictionary<string, object?>
                {
                    ["canUpdate"] = false,
                    ["reason"] = "常駐させずに動かしているので、Gasho からは更新できません。Gasho サーバーのマシンでこのコマンドを実行すると、常駐させて Gasho から更新できるようになります。",
                    ["command"] = install.InstallCommand(),
                };
            }
            lock (mu)
            {
                var info = new Dictionary<string, object?> { ["canUpdate"] = true };
                var installed = s.installed.Where(v => v != o.Version).Cast<object?>().ToList();
                if (installed.Count > 0)
                {
                    info["installed"] = installed;
                }
                if (s.previous != "")
                {
                    info["previous"] = s.previous;
                }
                if (s.progress is not null)
                {
                    info["progress"] = s.progress;
                }
                if (s.failed is not null)
                {
                    info["failed"] = s.failed;
                }
                if (s.rolledBack is not null)
                {
                    info["rolledBack"] = s.rolledBack;
                }
                return info;
            }
        }

        /// <summary>Begins an update to version (or back to it); the result (a CommandResult) says whether it has begun.
        /// </summary>
        public Dictionary<string, object?> Start(string version)
        {
            var info = Info();
            if (info.GetValueOrDefault("canUpdate") is not true)
            {
                return failure(info.GetValueOrDefault("reason") as string ?? "Gasho からは更新できません。");
            }
            if (!install.IsVersion(version))
            {
                return failure("版の指定が正しくありません。");
            }
            if (version == o.Version)
            {
                return failure($"すでに {version} で動いています。");
            }
            lock (mu)
            {
                if (s.progress is { } p && p["step"] as string != "trial")
                {
                    return failure($"{fmt.V(p["version"])} に更新している途中です。");
                }
                s.failed = null;
            }
            // At once, as the TypeScript one does before its first await: a second start is refused meanwhile.
            step(version, "install");
            _ = Task.Run(() => run(version), CancellationToken.None);
            return new Dictionary<string, object?> { ["ok"] = true };
        }

        void step(string version, string step)
        {
            lock (mu)
            {
                s.progress = progress(version, step, now());
            }
            log($"update to {version}: {stepLog(step)}");
            changed();
        }

        void changed() => o.Changed?.Invoke();

        void hold(string why) => o.Hold?.Invoke(why);

        // What an update has done that is to be undone when it fails.
        sealed class attempt
        {
            public bool held;
            public string unchecked_ = "";
            public bool web;
        }

        async Task run(string version)
        {
            var a = new attempt();
            Exception? err = null;
            try
            {
                await tryUpdate(version, a, CancellationToken.None).ConfigureAwait(false);
            }
            catch (Exception e)
            {
                // Any error, as Go's tryUpdate returns it.
                err = e;
            }
            if (err is null)
            {
                return;
            }
            log($"update to {version} failed: {err.Message}");
            if (a.held)
            {
                hold("");
            }
            // gasho-web got ready for a version that is not switched to is not kept.
            if (a.web)
            {
                try
                {
                    webrelease.Remove(Layout());
                }
                catch (Exception e) when (e is IOException or UnauthorizedAccessException)
                {
                }
            }
            // A version installed now that did not pass its checks is not kept, nor offered as installed.
            if (a.unchecked_ != "")
            {
                removeAllQuietly(a.unchecked_);
                var installed = InstalledVersions(Layout(), o.Node);
                lock (mu)
                {
                    s.installed = installed;
                }
            }
            long at = now();
            lock (mu)
            {
                s.progress = null;
                if (s.hasTrial)
                {
                    s.progress = progress(o.Version, "trial", s.trial.At);
                }
                s.failed = new Dictionary<string, object?> { ["version"] = version, ["error"] = err.Message, ["at"] = at };
            }
            changed();
        }

        async Task tryUpdate(string version, attempt a, CancellationToken ct)
        {
            install.Layout l = Layout();
            string node = o.Node;
            release.Manifest? manifest = await manifestOf(version, ct).ConfigureAwait(false);
            bool gashoWeb = manifest is { GashoWeb: true };
            PortSetting setting = new();
            if (gashoWeb)
            {
                setting = await readyToMove(ct).ConfigureAwait(false);
            }
            var (dir, isNew) = await InstallVersionOf(l, version, node, o.Releases, manifest, ct).ConfigureAwait(false);
            if (isNew)
            {
                a.unchecked_ = dir;
            }
            // A service's file of the TypeScript form runs its launcher alone: a Go version would neither start nor go back.
            if (install.Executable(install.BinaryIn(dir)))
            {
                checkServiceStartsBinary(version);
            }
            step(version, "check");
            await CheckVersionOf(dir, version, node, o.DBFile, l.Root, o.CopyDB!, !gashoWeb, ct).ConfigureAwait(false);
            if (gashoWeb)
            {
                a.web = true;
                try
                {
                    await o.PrepareWeb!(l, o.WebReleases, ct).ConfigureAwait(false);
                }
                catch (Exception e)
                {
                    throw new GoError($"画面を受け持つ gasho-web を用意できなかったので、更新をやめました（Gasho サーバーは {o.Version} のまま、画面もこれまでどおり動いています）：{e.Message}", e);
                }
            }
            a.unchecked_ = "";
            EnsureLauncher(l, dir);
            Load();
            step(version, "drain");
            hold(Holding);
            a.held = true;
            await drain().ConfigureAwait(false);
            // A gasho-daemon may have connected meanwhile.
            if (gashoWeb && setting.Moves())
            {
                await readyToMove(ct).ConfigureAwait(false);
            }
            // Back to a version that serves the screen itself, on gasho-web's port: gasho-web gives it up first.
            bool back = ServesScreen(dir);
            if (back)
            {
                try
                {
                    await o.Web!.Stop(ct).ConfigureAwait(false);
                }
                catch (Exception e)
                {
                    await restartWeb(ct).ConfigureAwait(false);
                    throw new GoError($"gasho-web を止められなかったので、{version} に戻るのをやめました：{e.Message}", e);
                }
            }
            try
            {
                // The database as it was before the new version touched it, to go back by hand if ever needed.
                if (File.Exists(o.DBFile) || Directory.Exists(o.DBFile))
                {
                    string copy = DBCopyBefore(o.DBFile, version);
                    RemoveDB(copy);
                    o.CopyDB!(copy, ct);
                }
                // A version still on trial is replaced as if it had been confirmed: it is the one the new version came from.
                BeginTrial(l, o.Version, version, now());
            }
            catch (Exception)
            {
                if (back)
                {
                    await restartWeb(ct).ConfigureAwait(false);
                }
                throw;
            }
            lock (mu)
            {
                s.hasTrial = false;
            }
            step(version, "restart");
            await Task.Delay(exitDelay, CancellationToken.None).ConfigureAwait(false);
            o.Exit?.Invoke(UpdateExitCode);
        }

        // restartWeb starts gasho-web again after an update that stopped it did not go through.
        async Task restartWeb(CancellationToken ct)
        {
            try
            {
                await o.Web!.Ensure(ct).ConfigureAwait(false);
            }
            catch (Exception e)
            {
                log($"could not start gasho-web again: {e.Message}");
            }
        }

        // manifestOf is the manifest of a newer 1.x version to update to, which says whether it moves to gasho-web; null
        // for a version this one goes back to, or one InstallVersion refuses (it says why). One installed already is not
        // looked up: it moves to gasho-web when it has no screen beside it (every release before those had one).
        async Task<release.Manifest?> manifestOf(string version, CancellationToken ct)
        {
            if (strings.Cut(version, ".").Before != "1" || CompareVersions(version, o.Version) <= 0)
            {
                return null;
            }
            string dir = install.VersionDir(Layout(), version);
            if (install.Executable(install.BinaryIn(dir)))
            {
                return new release.Manifest { Version = version, GashoWeb = !ServesScreen(dir), Platforms = [] };
            }
            return await release.FetchManifest(o.Releases, version, ct).ConfigureAwait(false);
        }

        void checkServiceStartsBinary(string version)
        {
            string file = o.Setup.ServiceFile;
            if (file != "")
            {
                try
                {
                    if (service.RunsScript(File.ReadAllText(file), Layout()))
                    {
                        return;
                    }
                }
                catch (Exception e) when (e is IOException or UnauthorizedAccessException)
                {
                }
            }
            string shown = file == "" ? "不明" : file;
            throw new GoError($"Gasho サーバー {version} は TS 版の launcher では起動できないので、このマシンの常駐の設定（{shown}）では動きません。Gasho サーバーのマシンで {install.InstallCommand()} を実行してから、もう一度更新してください。");
        }

        // drain waits until no command is under way; it gives up after a while (nothing has changed yet).
        async Task drain()
        {
            Func<int> inFlight = o.InFlight ?? (() => 0);
            DateTime until = DateTime.UtcNow + o.Drain;
            for (int n = inFlight(); n > 0; n = inFlight())
            {
                if (DateTime.UtcNow >= until)
                {
                    throw new GoError($"処理中の命令（セッションへの送信、起動、プラグインの追加など）が {n} 件、終わらなかったので、更新をやめました。終わってから、もう一度更新してください。");
                }
                await Task.Delay(o.Poll, CancellationToken.None).ConfigureAwait(false);
            }
        }

        /// <summary>Ends this version's trial once it has been up for a while and its checks passed: the record for going
        /// back, and the versions and copies of the database no longer needed.</summary>
        public void Confirm()
        {
            Trial trial;
            lock (mu)
            {
                if (!s.hasTrial)
                {
                    return;
                }
                trial = s.trial;
            }
            install.Layout l = Layout();
            // The version that went back last: its copy of the database (taken before it migrated it) stays.
            string rolledBack = ReadRecord(l.RollbackFile) is { } r ? r.From : "";
            var record = new obj(("from", trial.From), ("to", o.Version), ("at", now()));
            try
            {
                WriteJSON(l.UpdateFile, record);
            }
            catch (GoError e)
            {
                log($"could not write {l.UpdateFile}: {e.Message}");
            }
            // Not the trial of a version an update under way has just switched to.
            if (ReadTrial(l.TrialFile) is { } t && t.To == o.Version)
            {
                remove(l.TrialFile);
            }
            remove(l.RollbackFile);
            remove(l.LastErrorFile);
            lock (mu)
            {
                s.hasTrial = false;
                if (s.progress is { } p && p["step"] as string == "trial")
                {
                    s.progress = null;
                }
            }
            log($"{o.Version} started well; it is no longer on trial");
            Load();
            Prune();
            pruneDBCopies(rolledBack);
            changed();
        }

        /// <summary>Writes, on trial, why this version is ending: its next start goes back to the version before, with
        /// it.</summary>
        public void RecordFailure(string message)
        {
            if (OnTrial())
            {
                selfupdate.RecordFailure(Layout(), o.Version, message, now());
            }
        }

        /// <summary>On trial, a stop is not a failure: the next start tries this version again.</summary>
        public void StoppedOnTrial()
        {
            if (OnTrial())
            {
                selfupdate.StoppedOnTrial(Layout(), o.Version);
            }
        }

        /// <summary>Removes the folders of the versions no longer needed (all but the running one, the one to go back to
        /// and the one `current` links to) and what an update left half done, and returns the versions removed. The
        /// copies of the database are not touched here: a start after going back must keep the copy from before the
        /// version that migrated it (pruneDBCopies, at a confirm only).</summary>
        public List<string> Prune()
        {
            string previous;
            bool busy, hasTrial;
            Trial trial;
            lock (mu)
            {
                previous = s.previous;
                busy = s.progress is { } p && p["step"] as string != "trial";
                trial = s.trial;
                hasTrial = s.hasTrial;
            }
            var removed = new List<string>();
            if (!managed() || busy)
            {
                return removed;
            }
            install.Layout l = Layout();
            var keep = new List<string> { o.Version };
            if (previous != "")
            {
                keep.Add(previous);
            }
            if (hasTrial)
            {
                keep.Add(trial.From);
            }
            if (ReadRecord(l.UpdateFile) is { } r && r.To == o.Version)
            {
                keep.Add(r.From);
            }
            if (CurrentVersion(l) is { Length: > 0 } c)
            {
                keep.Add(c);
            }
            foreach (string name in readDir(l.Versions))
            {
                bool leftover = name.StartsWith('.');
                if (!leftover && (!install.IsVersion(name) || keep.Contains(name)))
                {
                    continue;
                }
                string path = filepath.Join(l.Versions, name);
                try
                {
                    removeAll(path);
                }
                catch (Exception e) when (e is IOException or UnauthorizedAccessException)
                {
                    log($"could not remove {path}: {e.Message}");
                    continue;
                }
                if (!leftover)
                {
                    removed.Add(name);
                }
            }
            if (removed.Count > 0)
            {
                log("removed the versions no longer used: " + string.Join(", ", removed));
                Load();
            }
            return removed;
        }

        // pruneDBCopies removes, at a confirm, the copies of the database (hub.db.before-<version>) but this version's and
        // keep's (the version that went back last).
        void pruneDBCopies(string keep)
        {
            if (!managed())
            {
                return;
            }
            // filepath.Split: the folder with its slash, and the name.
            int slash = o.DBFile.LastIndexOf('/');
            string dir = o.DBFile[..(slash + 1)], name = o.DBFile[(slash + 1)..];
            if (dir == "" || name == "")
            {
                return;
            }
            string prefix = name + ".before-";
            var kept = new List<string> { prefix + o.Version };
            if (keep != "")
            {
                kept.Add(prefix + keep);
            }
            foreach (string n in readDir(dir))
            {
                if (n.StartsWith(prefix, StringComparison.Ordinal) && !kept.Contains(n))
                {
                    remove(filepath.Join(dir, n));
                }
            }
        }
    }

    static Dictionary<string, object?> progress(string version, string step, long at) =>
        new() { ["version"] = version, ["step"] = step, ["at"] = at };

    static string stepLog(string step) => step switch
    {
        "install" => "installing",
        "check" => "checking",
        "drain" => "waiting for the commands under way",
        "restart" => "switched; ending so that the service starts it",
        _ => "on trial",
    };

    /// <summary>Makes the Updater.</summary>
    public static Updater New(Options o)
    {
        o.Log ??= hublog.Log;
        o.Now ??= NowMs;
        o.CopyDB ??= NoDB;
        o.PortSetting ??= PortSettingFromEnv;
        o.PrepareWeb ??= webrelease.Prepare;
        if (o.WebReleases == "")
        {
            o.WebReleases = webrelease.ReleasesBase();
        }
        o.Web ??= new webControl(o.Setup.Layout, o.HubPort, o.PortSetting, o.Log);
        return new Updater(o);
    }

    /// <summary>Why a gasho-hub built from a clone (or run from anywhere but the layout) cannot be updated from Gasho.
    /// </summary>
    public const string RepoReason = relay.RepoUpdateReason;

    /// <summary>What a gasho-hub built from a clone tells browsers of its update.</summary>
    public static Dictionary<string, object?> RepoInfo() => new() { ["canUpdate"] = false, ["reason"] = RepoReason };

    static Dictionary<string, object?> failure(string error) => new() { ["ok"] = false, ["error"] = error };
}
