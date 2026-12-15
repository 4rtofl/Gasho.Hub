// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the tests of package selfupdate share (go/internal/selfupdate/selfupdate_test.go): versions made up in a layout
// in a temporary folder (a release is a script that answers `version` and `check-db`), one to download served by a
// small HTTP server here, and gasho-web as the tests see it.

namespace Gasho.Hub.Tests.SelfUpdate;

using System.Diagnostics;
using System.Runtime.CompilerServices;
using System.Runtime.Versioning;
using System.Security.Cryptography;
using System.Text;
using System.Threading.Channels;
using Gasho.Hub.Go;
using Gasho.Hub.Install;
using Gasho.Hub.Json;
using Gasho.Hub.SelfUpdate;
using Gasho.Hub.Service;
using Microsoft.AspNetCore.Http;

[UnsupportedOSPlatform("windows")]
static class su
{
    internal const UnixFileMode m755 = (UnixFileMode)0b111_101_101;
    internal const UnixFileMode m644 = (UnixFileMode)0b110_100_100;

    /// <summary>os.WriteFile(file, text, mode).</summary>
    internal static void write(string file, string text, UnixFileMode mode = m644)
    {
        File.WriteAllText(file, text);
        File.SetUnixFileMode(file, mode);
    }

    /// <summary>os.MkdirAll(dir, 0o755).</summary>
    internal static void mkdir(string dir) => Directory.CreateDirectory(dir);

    /// <summary>Makes a release in dir: its gasho-hub says says to `version`, and fails `check-db` when dbFails.
    /// </summary>
    internal static void releaseIn(string dir, string says, bool dbFails, bool web)
    {
        mkdir(dir);
        if (web)
        {
            mkdir(Path.Combine(dir, "web"));
            write(Path.Combine(dir, "web/index.html"), "<!doctype html>");
            write(Path.Combine(dir, "web/build.json"), @"{""build"":""hub-" + says + @"""}");
        }
        string db = @"[ -f ""$2"" ] || exit 3; echo ok";
        if (dbFails)
        {
            db = "echo 'no such column: x' >&2; exit 1";
        }
        write(Path.Combine(dir, "gasho-hub"), $"#!/bin/sh\ncase \"$1\" in version) echo {says} ;; check-db) {db} ;; esac\n", m755);
    }

    /// <summary>Makes the TypeScript gasho-hub's package in a folder of `versions`: cli.js, launcher.js and the
    /// screen.</summary>
    internal static void tsVersionIn(string dir)
    {
        string lib = Path.Combine(install.TSPackageIn(dir), "lib");
        mkdir(lib);
        write(Path.Combine(lib, "cli.js"), "");
        write(Path.Combine(lib, "launcher.js"), "// the launcher\n");
        string web = Path.Combine(install.TSPackageIn(dir), "web");
        mkdir(web);
        write(Path.Combine(web, "index.html"), "");
    }

    internal sealed record setup(string root, string db, string serviceFile, install.Layout layout);

    internal static setup newSetup(T t)
    {
        string root = t.TempDir();
        // gasho-web's service and layout are looked for here, never in the home of who runs the tests.
        t.Setenv("HOME", Path.Combine(root, "home"));
        t.Setenv("XDG_CONFIG_HOME", Path.Combine(root, "home", ".config"));
        t.Setenv("XDG_DATA_HOME", Path.Combine(root, "home", ".local", "share"));
        t.Setenv("GASHO_WEB_HOME", "");
        var layout = install.LayoutIn(Path.Combine(root, "hub"));
        string db = Path.Combine(root, "hub.db");
        write(db, "the database");
        // The service's file of `gasho-hub install`.
        string serviceFile = Path.Combine(root, "gasho-hub.service");
        string text = service.SystemdUnitText(new service.Input
        {
            Argv = install.ManagedArgv("/usr/bin/node", layout),
            Cwd = "/home/u",
            Path = "/usr/bin",
            Home = "/home/u",
        });
        write(serviceFile, text);
        return new setup(root, db, serviceFile, layout);
    }

    /// <summary>gasho-web as the tests see it: what was asked of it, and what it answers.</summary>
    internal sealed class fakeWeb : selfupdate.WebControl
    {
        readonly Lock mu = new();
        readonly List<string> asked = [];

        internal readonly Dictionary<string, Exception> failing = [];

        Exception? @do(string what)
        {
            lock (mu)
            {
                asked.Add(what);
                return failing.GetValueOrDefault(what);
            }
        }

        public Task Ensure(CancellationToken ct) => @do("ensure") is { } e ? Task.FromException(e) : Task.CompletedTask;

        public Task Stop(CancellationToken ct) => @do("stop") is { } e ? Task.FromException(e) : Task.CompletedTask;

        public Task<bool> Answers(CancellationToken ct) => Task.FromResult(@do("answers") is null);

        internal List<string> calls()
        {
            lock (mu)
            {
                return [.. asked];
            }
        }
    }

    internal sealed class updating
    {
        internal readonly fakeWeb web = new();
        internal selfupdate.Updater u = null!;
        readonly Lock mu = new();
        internal readonly List<Dictionary<string, object?>> states = [];
        readonly List<string> holds = [];
        internal readonly Channel<int> exited = Channel.CreateUnbounded<int>();

        /// <summary>Waits until the update ends: the code when it ended the process, -1 when it failed.</summary>
        internal int settled()
        {
            var until = DateTime.UtcNow + TimeSpan.FromSeconds(20);
            while (DateTime.UtcNow < until)
            {
                if (exited.Reader.TryRead(out int code))
                {
                    return code;
                }
                var info = u.Info();
                if (info.GetValueOrDefault("failed") is not null && info.GetValueOrDefault("progress") is null)
                {
                    return -1;
                }
                Thread.Sleep(10);
            }
            Assert.Fail("the update did not end");
            return 0;
        }

        internal void hold(string why)
        {
            lock (mu)
            {
                holds.Add(why);
            }
        }

        internal void changed()
        {
            var info = u.Info();
            lock (mu)
            {
                states.Add(info);
            }
        }

        internal List<string> steps()
        {
            lock (mu)
            {
                var @out = new List<string>();
                foreach (var s in states)
                {
                    if (s.GetValueOrDefault("progress") is Dictionary<string, object?> p)
                    {
                        @out.Add((string)p["step"]!);
                    }
                }
                return @out;
            }
        }

        internal List<string> held()
        {
            lock (mu)
            {
                return [.. holds];
            }
        }
    }

    internal sealed class opts
    {
        internal string version = "1.0.0";
        internal install.Install? install;
        internal bool service = true;
        internal string releases = "http://127.0.0.1:9/hub";
        internal Func<int>? inFlight;
        internal Func<long>? now;
        internal string node = "node";
    }

    internal static updating newRun(setup s, opts o)
    {
        var r = new updating();
        var how = o.install ?? install.Managed(o.version);
        r.u = selfupdate.New(new selfupdate.Options
        {
            Setup = new selfupdate.Setup { Install = how, Layout = s.layout, Service = o.service, ServiceFile = s.serviceFile },
            Version = o.version,
            Node = o.node,
            Releases = o.releases,
            DBFile = s.db,
            CopyDB = (to, _) => write(to, "a copy"),
            InFlight = o.inFlight,
            Hold = r.hold,
            Changed = r.changed,
            Exit = code => r.exited.Writer.TryWrite(code),
            Drain = TimeSpan.FromMilliseconds(50),
            Poll = TimeSpan.FromMilliseconds(10),
            Now = o.now,
            Log = _ => { },
            Web = r.web,
        });
        return r;
    }

    /// <summary>The names in dir, sorted.</summary>
    internal static List<string> names(string dir)
    {
        if (!Directory.Exists(dir))
        {
            return [];
        }
        var n = Directory.EnumerateFileSystemEntries(dir).Select(e => Path.GetFileName(e)).ToList();
        n.Sort(StringComparer.Ordinal);
        return n;
    }

    internal static bool exists(string file) => new FileInfo(file).LinkTarget is not null || File.Exists(file) || Directory.Exists(file);

    /// <summary>v as JSON reads it back, to compare with a literal: JSON with its keys sorted.</summary>
    internal static string asJSON(object? v) => json.StringifyString(json.Unmarshal(json.Marshal(v)));

    internal static string literal(string text) => json.StringifyString(json.Unmarshal(text));

    /// <summary>Runs argv: what it said, or the test fails.</summary>
    internal static void run(params string[] argv)
    {
        var psi = new ProcessStartInfo(argv[0]) { RedirectStandardOutput = true, RedirectStandardError = true };
        foreach (string a in argv[1..])
        {
            psi.ArgumentList.Add(a);
        }
        using var p = Process.Start(psi)!;
        string said = p.StandardOutput.ReadToEnd() + p.StandardError.ReadToEnd();
        p.WaitForExit();
        Assert.True(p.ExitCode == 0, $"{string.Join(' ', argv)}: exit status {p.ExitCode}: {said}");
    }

    /// <summary>A tarball of what dir has of names, as pack.ts makes it.</summary>
    internal static byte[] tarOf(T t, string dir, params string[] names)
    {
        string @out = Path.Combine(t.TempDir(), "t.tar.gz");
        run(["tar", "-czf", @out, "-C", dir, .. names]);
        return File.ReadAllBytes(@out);
    }

    internal static byte[] tarball(T t, string says)
    {
        string dir = t.TempDir();
        releaseIn(dir, says, false, true);
        return tarOf(t, dir, "gasho-hub", "web");
    }

    internal static string sha256(byte[] b) => Convert.ToHexStringLower(SHA256.HashData(b));

    /// <summary>Serves a release of version as gasho.4rtofl.org/hub/ serves it (the tarball through a redirect, unless
    /// web: gashoWeb in its manifest), and counts how many times the tarball was asked for. The server is stopped as the
    /// test ends (servers).</summary>
    internal static async Task<(string Releases, StrongBox<long> Asked)> serveRelease(List<TestServer> servers, string version, byte[] tarball, string sha, bool web)
    {
        if (sha == "")
        {
            sha = sha256(tarball);
        }
        string file = "gasho-hub-" + install.Machine() + ".tar.gz";
        string moves = web ? @"""gashoWeb"":true," : "";
        string manifest = $@"{{""version"":""{version}"",{moves}""platforms"":{{""{install.Machine()}"":{{""file"":""{file}"",""sha256"":""{sha}"",""size"":{tarball.Length}}}}}}}";
        var asked = new StrongBox<long>();
        var srv = await TestServer.Start(async c =>
        {
            string path = c.Request.Path.Value ?? "";
            if (path == "/hub/" + version + "/manifest.json")
            {
                await c.Response.Body.WriteAsync(Encoding.UTF8.GetBytes(manifest));
            }
            else if (path == "/hub/" + version + "/" + file && !web)
            {
                c.Response.StatusCode = StatusCodes.Status302Found;
                c.Response.Headers.Location = "/assets/" + file;
            }
            else if (path == "/assets/" + file || (web && path == "/hub/" + version + "/" + file))
            {
                Interlocked.Increment(ref asked.Value);
                await c.Response.Body.WriteAsync(tarball);
            }
            else
            {
                c.Response.StatusCode = StatusCodes.Status404NotFound;
            }
        });
        servers.Add(srv);
        return (srv.URL + "/hub", asked);
    }
}
