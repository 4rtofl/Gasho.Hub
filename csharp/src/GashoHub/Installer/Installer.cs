// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package installer is `gasho-hub install`: what install.sh runs once it has downloaded a release, checked it and
// unpacked it (src/installer.rs of the Rust gasho-hub, as gasho-daemon's). It puts the release in its folder of the
// layout (versions/<version>/, flat, as the tarball has it), links ~/.local/bin/gasho-hub to `current`'s, writes the
// service's file (systemd, launchd) and, by what it finds installed:
//
//   - another version (the TypeScript gasho-hub 0.x, or a 1.x): takes over from it as an update does. It checks the
//     release on a copy of the database, keeps the database as it was (hub.db.before-<version>), writes trial.json
//     (from that version, to this one), switches `current`, has the service manager start this version, and waits
//     until its trial ends: confirmed (0), gone back to the version before by itself (1), or still not settled (2)
//   - this version: sets the service's file and the links right
//   - nothing: switches `current` to it and starts the service
//
// With GASHO_HUB_CHANNEL (beta or stable; https://gasho.4rtofl.org/hub/stable/install.sh sets stable), it leaves the
// release channel for the Gasho server to take in as it starts (channel.SetPending): this version then starts on it,
// and when it runs already, it is started again to take it in. Without it, the channel is kept as it is.
//
// Also here: `service install`, `service use` and `service print`.
//
// This file is go/internal/installer/installer.go.

namespace Gasho.Hub.Installer;

using System.Net.Sockets;
using System.Runtime.InteropServices;
using Gasho.Hub.App;
using Gasho.Hub.Channel;
using Gasho.Hub.Config;
using Gasho.Hub.Install;
using Gasho.Hub.SelfUpdate;
using Gasho.Hub.Service;
using Gasho.Hub.Version;
using Gasho.Hub.WebRelease;

public static partial class installer
{
    /// <summary>How `gasho-hub install` ends when the version it took over from came back.</summary>
    public const int ExitRolledBack = 1;

    /// <summary>How it ends when the trial had not ended.</summary>
    public const int ExitUnsettled = 2;

    // ---- putting a release in place ----

    /// <summary>Copies a file, a folder (with what is in it) or a link, keeping the mode of files.</summary>
    static void copyTree(string from, string to)
    {
        var st = new FileInfo(from);
        if (st.LinkTarget is { } target)
        {
            File.CreateSymbolicLink(to, target);
            return;
        }
        if (Directory.Exists(from))
        {
            mkdir(to);
            var names = Directory.EnumerateFileSystemEntries(from).Select(filepath.Base).ToList();
            names.Sort(utf8.Order);
            foreach (var name in names)
            {
                copyTree(filepath.Join(from, name), filepath.Join(to, name));
            }
            return;
        }
        byte[] data = File.ReadAllBytes(from);
        if (OperatingSystem.IsWindows())
        {
            File.WriteAllBytes(to, data);
            return;
        }
        var perm = File.GetUnixFileMode(from) & (UnixFileMode)0x1FF;
        service.WriteFileMode(to, data, perm);
        File.SetUnixFileMode(to, perm);
    }

    /// <summary>os.Mkdir(dir, 0o755): it fails when something is there already, or the folder above is not.</summary>
    static void mkdir(string dir)
    {
        if (Path.Exists(dir) || new FileInfo(dir).LinkTarget is not null)
        {
            throw new syscall.Errno(syscall.EEXIST);
        }
        if (!Directory.Exists(filepath.Dir(dir)))
        {
            throw new syscall.Errno(syscall.ENOENT);
        }
        service.MkdirAll(dir);
    }

    /// <summary>What Go's error of the file system says after its paths.</summary>
    static string errText(Exception e) => syscall.ErrorText(e);

    static bool fileError(Exception e) => service.fileError(e);

    /// <summary>Puts the release unpacked in from in versions/&lt;version&gt;: copied into a hidden folder first and
    /// then renamed, so that a folder of `versions` is always a whole release. One there already is kept.</summary>
    public static string PlaceRelease(install.Layout l, string v, string from)
    {
        string dir = install.VersionDir(l, v);
        if (selfupdate.WholeRelease(dir))
        {
            return dir;
        }
        if (!selfupdate.WholeRelease(from))
        {
            throw new GoError($"{from} has no release of gasho-hub beside it ({install.Program}): run gasho-hub install from what install.sh unpacked");
        }
        try
        {
            service.MkdirAll(l.Versions);
        }
        catch (Exception e) when (fileError(e))
        {
            throw new GoError(l.Versions + ": " + errText(e), e);
        }
        string staged = selfupdate.StagingDir(l, v);
        try
        {
            try
            {
                mkdir(staged);
            }
            catch (Exception e) when (fileError(e))
            {
                throw new GoError(staged + ": " + errText(e), e);
            }
            // The release is gasho-hub alone; gasho-web serves the screen (4rtofl/Gasho.Epic#4).
            foreach (var name in (string[])[install.Program])
            {
                try
                {
                    copyTree(filepath.Join(from, name), filepath.Join(staged, name));
                }
                catch (Exception e) when (fileError(e))
                {
                    throw new GoError(filepath.Join(from, name) + ": " + errText(e), e);
                }
            }
            return selfupdate.FinishVersion(l, v, staged);
        }
        finally
        {
            removeAll(staged);
        }
    }

    /// <summary>os.RemoveAll, its error ignored.</summary>
    static void removeAll(string path)
    {
        try
        {
            if (new FileInfo(path).LinkTarget is null && Directory.Exists(path))
            {
                Directory.Delete(path, recursive: true);
            }
            else
            {
                File.Delete(path);
            }
        }
        catch (Exception e) when (fileError(e))
        {
        }
    }

    // ---- ~/.local/bin and PATH ----

    /// <summary>~/.local/bin.</summary>
    public static string BinDir(string home) => filepath.Join(home, ".local", "bin");

    /// <summary>Links ~/.local/bin/gasho-hub to `current`'s gasho-hub (made aside and renamed over the link before). A
    /// file there that is no link is left as it is: Taken is true then. It returns the link. An error of the file system
    /// is thrown as .NET's.</summary>
    public static (string Link, bool Taken) LinkBin(install.Layout l, string home)
    {
        string dir = BinDir(home);
        string link = filepath.Join(dir, install.Program);
        string target = install.BinaryIn(l.Current);
        var st = new FileInfo(link);
        if (st.LinkTarget is { } was)
        {
            if (was == target)
            {
                return (link, false);
            }
        }
        else if (Path.Exists(link))
        {
            return (link, true);
        }
        service.MkdirAll(dir);
        string tmp = filepath.Join(dir, $".{install.Program}.{Environment.ProcessId}");
        try
        {
            File.Delete(tmp);
        }
        catch (Exception e) when (fileError(e))
        {
        }
        File.CreateSymbolicLink(tmp, target);
        Rename(tmp, link);
        return (link, false);
    }

    /// <summary>os.Rename: rename(2), which replaces a link or a file at to at once.</summary>
    internal static void Rename(string from, string to)
    {
        if (rename(from, to) != 0)
        {
            throw new syscall.Errno(Marshal.GetLastPInvokeError());
        }
    }

    [LibraryImport("libc", EntryPoint = "rename", StringMarshalling = StringMarshalling.Utf8, SetLastError = true)]
    private static partial int rename(string from, string to);

    /// <summary>Whether dir is one of the folders of a PATH.</summary>
    public static bool OnPath(string dir, string path)
    {
        foreach (var d in strings.Split(path, ":"))
        {
            if (d != "" && filepath.Clean(d.TrimEnd('/')) == filepath.Clean(dir))
            {
                return true;
            }
        }
        return false;
    }

    /// <summary>The shell's file that puts ~/.local/bin on PATH, and the line for it: by the name of the login shell
    /// ($SHELL).</summary>
    public static (string File, string Line) RCFor(string home, string shell, string zdotdir, bool macos)
    {
        const string export = "export PATH=\"$HOME/.local/bin:$PATH\"";
        switch (filepath.Base(shell))
        {
            case "zsh":
                return (filepath.Join(zdotdir != "" ? zdotdir : home, ".zshrc"), export);
            case "bash":
                // Terminal on macOS starts a login shell, which reads .bash_profile but not .bashrc.
                return (filepath.Join(home, macos ? ".bash_profile" : ".bashrc"), export);
            case "fish":
                return (filepath.Join(home, ".config/fish/conf.d/gasho-hub.fish"), "fish_add_path \"$HOME/.local/bin\"");
        }
        return (filepath.Join(home, ".profile"), export);
    }

    /// <summary>Marks the line `gasho-hub install` adds, so that it is added once.</summary>
    public const string RCMark = "# added by gasho-hub install";

    /// <summary>Adds line (with RCMark) at the end of file, unless it has it, and says whether it added it. An error of
    /// the file system is thrown as .NET's.</summary>
    public static bool AddLine(string file, string line)
    {
        string text = "";
        try
        {
            text = utf8.Decode(File.ReadAllBytes(file));
        }
        catch (Exception e) when (fileError(e))
        {
        }
        if (strings.Contains(text, RCMark))
        {
            return false;
        }
        service.MkdirAll(filepath.Dir(file));
        string gap = text != "" && !strings.HasSuffix(text, "\n") ? "\n" : "";
        var options = new FileStreamOptions { Mode = FileMode.Append, Access = FileAccess.Write };
        if (!OperatingSystem.IsWindows())
        {
            options.UnixCreateMode = service.Mode644;
        }
        using (var f = new FileStream(file, options))
        {
            f.Write(utf8.Encode(gap + "\n" + RCMark + "\n" + line + "\n"));
        }
        return true;
    }

    // ---- the trial ----

    /// <summary>How a trial ended.</summary>
    public record struct TrialEnd
    {
        /// <summary>Whether the version was confirmed.</summary>
        public bool Confirmed { get; set; }

        /// <summary>Why it went back (not Confirmed), when it was recorded.</summary>
        public string? Error { get; set; }
    }

    /// <summary>How the trial of to, switched to from from at since, stands by the files of the layout: confirmed when
    /// `current` is to and no trial of it is on record (the version confirmed removes it), gone back when the record of
    /// what went back by itself says so since the switch. Null while it is on trial.</summary>
    public static TrialEnd? TrialEndOf(install.Layout l, string from, string to, long since)
    {
        if (selfupdate.ReadRecord(l.RollbackFile) is { } back && back.From == to && back.To == from && back.At >= since)
        {
            return new TrialEnd { Error = back.Error };
        }
        bool onTrial = selfupdate.ReadTrial(l.TrialFile) is { } t && t.To == to;
        if (selfupdate.CurrentVersion(l) == to && !onTrial)
        {
            return new TrialEnd { Confirmed = true };
        }
        return null;
    }

    /// <summary>Waits until the trial ends (its end), or wait has gone by (null).</summary>
    public static async Task<TrialEnd?> WaitForTrial(install.Layout l, string from, string to, long since, TimeSpan wait)
    {
        var until = DateTime.UtcNow + wait;
        for (;;)
        {
            if (TrialEndOf(l, from, to, since) is { } end)
            {
                return end;
            }
            if (DateTime.UtcNow >= until)
            {
                return null;
            }
            await Task.Delay(TimeSpan.FromSeconds(1));
        }
    }

    /// <summary>How long to wait for the trial: the trial itself, and time for the service manager to start each version
    /// and for the version before to start again when it goes back.</summary>
    public static TimeSpan TrialWait(long trialMs) => TimeSpan.FromMilliseconds(Math.Max(trialMs, 0)) + TimeSpan.FromSeconds(120);

    /// <summary>What is installed, as `gasho-hub install` finds it: nothing (""), this version (This), or another
    /// version (Other), which `current` links to and which is there to go back to.</summary>
    public record struct Found
    {
        /// <summary>This version is installed.</summary>
        public bool This { get; set; }

        /// <summary>Another version is ("" for none).</summary>
        public string Other { get; set; }
    }

    /// <summary>What is installed in l, for version v.</summary>
    public static Found FoundIn(install.Layout l, string v)
    {
        string c = selfupdate.CurrentVersion(l);
        if (c == v)
        {
            return new Found { This = true, Other = "" };
        }
        if (c != "" && install.ProgramIn(install.VersionDir(l, c), "node") is not null)
        {
            return new Found { Other = c };
        }
        return new Found { Other = "" };
    }

    // ---- the commands ----

    static GoError noService() => new($"no service for {osName()}; run the Gasho server with: gasho-hub start");

    /// <summary>The system as the Rust gasho-hub names it (std::env::consts::OS).</summary>
    static string osName() => runtime.GOOS == "darwin" ? "macos" : runtime.GOOS;

    /// <summary>The service's file that runs gasho-hub as how says.</summary>
    public static string ServiceText(install.Install how, install.Layout l)
    {
        string home = install.HomeDir();
        string node = service.Node();
        return service.Text(new service.Input
        {
            Argv = install.ServiceArgv(how, node, l),
            Cwd = home,
            Path = service.Path(node, os.Getenv("PATH")),
            Home = home,
        }) ?? throw noService();
    }

    static string serviceFile() => service.File(install.HomeDir()) ?? throw noService();

    /// <summary>Copies hub.db, opened read only (never migrated: the running Gasho server keeps it), into a file, with
    /// SQLite's VACUUM INTO. Close ends it.</summary>
    public static (selfupdate.CopyDB Copy, Action Close) DatabaseCopier(string dbFile)
    {
        var ro = app.ReadOnly(dbFile);
        return ((to, ct) => app.CopyFrom(ro, to, ct), ro.Dispose);
    }

    /// <summary>DatabaseCopier when the database is there, else one that copies nothing.</summary>
    static (selfupdate.CopyDB Copy, Action Close) copierFor(string dbFile)
    {
        if (!Path.Exists(dbFile))
        {
            return (selfupdate.NoDB, () => { });
        }
        return DatabaseCopier(dbFile);
    }

    static string localHost(string host) => host switch
    {
        "0.0.0.0" or "" => "127.0.0.1",
        "::" => "::1",
        _ => host,
    };

    /// <summary>Whether the Gasho server answers on its port, waiting up to wait for it.</summary>
    static async Task<bool> waitListening(config.Config cfg, TimeSpan wait)
    {
        var until = DateTime.UtcNow + wait;
        string host = localHost(cfg.Host);
        for (;;)
        {
            try
            {
                // As net.DialTimeout: each address of a name, of either family.
                using var c = new TcpClient();
                using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(1));
                await c.ConnectAsync(host, cfg.Port, timeout.Token);
                return true;
            }
            catch (Exception e) when (e is SocketException or OperationCanceledException or ArgumentException)
            {
            }
            if (DateTime.UtcNow >= until)
            {
                return false;
            }
            await Task.Delay(TimeSpan.FromMilliseconds(500));
        }
    }

    static void linkAndPath(install.Layout l, string home)
    {
        string link;
        bool taken;
        try
        {
            (link, taken) = LinkBin(l, home);
        }
        catch (Exception e) when (fileError(e))
        {
            throw new GoError(BinDir(home) + ": " + errText(e), e);
        }
        if (taken)
        {
            say($"left {link} as it is (it is not a link); run {install.BinaryIn(l.Current)} instead");
        }
        else
        {
            say($"linked {link} to {install.BinaryIn(l.Current)}");
        }
        string bin = BinDir(home);
        if (!OnPath(bin, os.Getenv("PATH")))
        {
            var (rc, line) = RCFor(home, os.Getenv("SHELL"), os.Getenv("ZDOTDIR"), runtime.GOOS == "darwin");
            try
            {
                say(AddLine(rc, line) ? $"added {bin} to PATH in {rc}" : $"{rc} puts {bin} on PATH already");
            }
            catch (Exception e) when (fileError(e))
            {
                say($"could not add {bin} to PATH in {rc}: {errText(e)}");
            }
            say($"open a new shell to use gasho-hub (or run: {line})");
        }
    }

    /// <summary>Writes a line to the standard output, as fmt.Printf with "\n".</summary>
    static void say(string line) => Console.Out.Write(line + "\n");

    /// <summary>Copies the database there now (a Gasho server run before) to hub.db.before-&lt;version&gt;, before v
    /// migrates it.</summary>
    static void keepDB(string dbFile, string v, selfupdate.CopyDB copyDB, CancellationToken ct)
    {
        if (!Path.Exists(dbFile))
        {
            return;
        }
        string copy = selfupdate.DBCopyBefore(dbFile, v);
        selfupdate.RemoveDB(copy);
        copyDB(copy, ct);
        say($"kept the database as it is now in {copy}");
    }

    /// <summary>`install` (see the package's doc): run from what install.sh unpacked. It returns how it ends; an error
    /// when the release cannot be put in place or checked, or the service cannot be set up (nothing is switched then).
    /// </summary>
    public static async Task<int> Install(List<string> args, install.Layout l)
    {
        if (args.Count > 0)
        {
            throw new GoError($"unknown argument: {args[0]}\nusage: gasho-hub install");
        }
        var ct = CancellationToken.None;
        string v = version.Version;
        string file = serviceFile();
        string home = install.HomeDir();
        var cfg = config.FromEnv();
        var pending = ChannelOf(os.Getenv(channel.Env));
        string from = filepath.Dir(install.ThisProgram());
        var found = FoundIn(l, v);

        say($"installing gasho-hub {v} in {l.Versions}");
        string node = service.Node();
        string dir = PlaceRelease(l, v, from);
        var (copyDB, closeDB) = copierFor(cfg.DBFile);
        try
        {
            await selfupdate.CheckVersion(dir, v, node, cfg.DBFile, l.Root, copyDB, ct);
            linkAndPath(l, home);
            if (pending is { } p)
            {
                channel.SetPending(cfg.DBFile, p);
                say($"gasho-hub starts on the {p} channel");
            }
            string text = ServiceText(install.Managed(v), l);
            int uid = service.UID();
            int code = 0;
            if (found.This)
            {
                if (service.WriteFile(file, text))
                {
                    service.RunSteps(service.ActivateCommands(file, uid, true));
                    say($"gasho-hub {v} was installed already; restarted it with the service's file written again");
                }
                else if (pending is { } q)
                {
                    // Started again, to take the channel in.
                    service.RunSteps(service.ActivateCommands(file, uid, true));
                    say($"gasho-hub {v} was installed already; restarted it on the {q} channel");
                }
                else
                {
                    say($"gasho-hub {v} is installed already");
                }
            }
            else if (found.Other != "")
            {
                string before = found.Other;
                keepDB(cfg.DBFile, v, copyDB, ct);
                // The version before starts again through the script if it is a TypeScript one.
                selfupdate.EnsureLauncher(l, install.VersionDir(l, before));
                byte[]? old = null;
                try
                {
                    old = File.ReadAllBytes(file);
                }
                catch (Exception e) when (fileError(e))
                {
                }
                service.WriteFile(file, text);
                long since = selfupdate.NowMs();
                selfupdate.BeginTrial(l, before, v, since);
                say($"switching from gasho-hub {before} to {v}");
                try
                {
                    service.RunSteps(service.ActivateCommands(file, uid, true));
                }
                catch (GoError e)
                {
                    // Back as it was: the version before, and its service's file.
                    ignore(() => selfupdate.SwitchTo(l, before));
                    ignore(() => File.Delete(l.TrialFile));
                    if (old is not null)
                    {
                        ignore(() => service.WriteFileMode(file, old));
                    }
                    ignore(() => service.RunSteps(service.ActivateCommands(file, uid, true)));
                    throw new GoError($"could not restart the service, so gasho-hub {before} stays: {e.Message}", e);
                }
                long trialMs = selfupdate.TrialMsFromEnv();
                var wait = TrialWait(trialMs);
                say($"waiting for gasho-hub {v} to start and be confirmed (its trial takes {trialMs / 1000} s; up to {(long)wait.TotalSeconds} s)");
                var end = await WaitForTrial(l, before, v, since, wait);
                if (end is { Confirmed: true })
                {
                    say($"gasho-hub {v} runs and is confirmed");
                }
                else if (end is { } back)
                {
                    string why = back.Error ?? "no reason recorded";
                    say($"gasho-hub {v} did not start well, so it went back to {before}: {why}");
                    say($"see the log: {service.LogHint(home)}");
                    await waitListening(cfg, TimeSpan.FromSeconds(30));
                    code = ExitRolledBack;
                }
                else
                {
                    say($"gasho-hub {v} is not confirmed yet; it goes back to {before} by itself if it does not start well. See the log: {service.LogHint(home)}");
                    code = ExitUnsettled;
                }
            }
            else
            {
                // A database already there (a Gasho server run before, from a clone or by hand): kept as it is before
                // this version migrates it.
                keepDB(cfg.DBFile, v, copyDB, ct);
                service.WriteFile(file, text);
                try
                {
                    selfupdate.SwitchTo(l, v);
                }
                catch (Exception e) when (fileError(e) || e is GoError)
                {
                    throw new GoError(l.Current + ": " + errText(e), e);
                }
                bool start = !service.PortInUse(cfg.Host, cfg.Port);
                service.RunSteps(service.ActivateCommands(file, uid, start));
                if (start)
                {
                    say($"gasho-hub {v} runs as a service");
                    if (await waitListening(cfg, TimeSpan.FromSeconds(15)))
                    {
                        say($"it answers on port {cfg.Port}");
                    }
                }
                else
                {
                    say($"port {cfg.Port} is in use (the Gasho server running now?): the service is set up but not started.");
                    say($"stop that Gasho server, then: {service.StartLater(file, uid)}");
                }
            }
            service.LingerHint();
            return code;
        }
        finally
        {
            closeDB();
        }
    }

    /// <summary>Runs f, its error ignored (Go's `_ = f()`).</summary>
    static void ignore(Action f)
    {
        try
        {
            f();
        }
        catch (Exception e) when (fileError(e) || e is GoError)
        {
        }
    }

    /// <summary>The channel GASHO_HUB_CHANNEL names: null when it is empty (the channel is kept as it is); an error for
    /// one that names none.</summary>
    public static channel.Channel? ChannelOf(string value)
    {
        if (value == "")
        {
            return null;
        }
        return channel.Parse(value) ?? throw new GoError($"{channel.Env} is neither beta nor stable: {value}");
    }

    static bool systemdActive()
    {
        if (runtime.GOOS != "linux")
        {
            return false;
        }
        return service.Run(["systemctl", "--user", "is-active", "--quiet", "gasho-hub"], show: false, null) is null;
    }

    /// <summary>`service install`: it writes the service's file again for the version installed (`current`, as
    /// `gasho-hub install` set it up) or, built from a clone, for this program, and has the service manager enable it
    /// and (re)start the Gasho server with it, unless another Gasho server holds the port. It installs nothing:
    /// install.sh does.</summary>
    public static void ServiceInstall(install.Install i, install.Layout l)
    {
        string file = serviceFile();
        var how = i;
        if (i.Managed && selfupdate.CurrentVersion(l) is { Length: > 0 } c)
        {
            how = install.Managed(c);
        }
        string text = ServiceText(how, l);
        service.WriteFile(file, text);
        var cfg = config.FromEnv();
        int uid = service.UID();
        bool start = systemdActive() || !service.PortInUse(cfg.Host, cfg.Port);
        service.RunSteps(service.ActivateCommands(file, uid, start));
        string what = how.Managed ? $"gasho-hub {how.Version} runs as a service; Gasho can update it from now on" : "gasho-hub runs as a service (from this clone)";
        if (start)
        {
            say(what);
        }
        else
        {
            say($"port {cfg.Port} is in use (the Gasho server running now?): the service is set up but not started.");
            say($"stop that Gasho server, then: {service.StartLater(file, uid)}");
        }
        service.LingerHint();
    }

    /// <summary>`service print`: the service's file for this install.</summary>
    public static string ServicePrint(install.Install i, install.Layout l) => ServiceText(i, l);

    /// <summary>`service use &lt;version&gt;`: from a shell, it switches to another version (installing a 1.x when it is
    /// not there), on trial as an update is, and restarts the service. The way back when the screen cannot be opened. To
    /// a version that serves the screen itself (before 1.2.0), gasho-web is stopped first, as the update does.</summary>
    public static async Task ServiceUse(List<string> args, install.Layout l)
    {
        string v = args.Count > 0 ? args[0] : "";
        if (!install.IsVersion(v))
        {
            throw errors.New("usage: gasho-hub service use <x.y.z>");
        }
        string from = selfupdate.CurrentVersion(l);
        if (from == "")
        {
            throw new GoError($"no version is installed in {l.Versions} yet: install it with {install.InstallCommand()}");
        }
        if (from == v)
        {
            say($"{v} is in use already");
            return;
        }
        var ct = CancellationToken.None;
        var cfg = config.FromEnv();
        string node = service.Node();
        var (dir, isNew) = await selfupdate.InstallVersion(l, v, node, install.ReleasesBase(), ct);
        var (copyDB, closeDB) = copierFor(cfg.DBFile);
        try
        {
            try
            {
                if (install.Executable(install.BinaryIn(dir)))
                {
                    string file = serviceFile();
                    string text = "";
                    try
                    {
                        text = utf8.Decode(File.ReadAllBytes(file));
                    }
                    catch (Exception e) when (fileError(e))
                    {
                    }
                    if (!service.RunsScript(text, l))
                    {
                        throw new GoError($"{file} does not start a Go version: run {install.InstallCommand()} first");
                    }
                }
                await selfupdate.CheckVersion(dir, v, node, cfg.DBFile, l.Root, copyDB, ct);
            }
            catch (Exception)
            {
                if (isNew)
                {
                    removeAll(dir);
                }
                throw;
            }
            selfupdate.EnsureLauncher(l, dir);
            // A version that serves the screen itself, on gasho-web's port: gasho-web gives it up first.
            if (selfupdate.ServesScreen(dir))
            {
                try
                {
                    await webrelease.Stop(ct);
                }
                catch (GoError e)
                {
                    throw new GoError($"could not stop gasho-web, so {from} stays: {e.Message}", e);
                }
            }
            if (Path.Exists(cfg.DBFile))
            {
                string copy = selfupdate.DBCopyBefore(cfg.DBFile, v);
                selfupdate.RemoveDB(copy);
                copyDB(copy, ct);
            }
            selfupdate.BeginTrial(l, from, v, selfupdate.NowMs());
            say($"switched {from} -> {v} (on trial)");
            service.RunSteps([new service.Step { Argv = service.RestartCommand(service.UID()) }]);
        }
        finally
        {
            closeDB();
        }
    }
}
