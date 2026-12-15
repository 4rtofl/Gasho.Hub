// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/service/service_test.go: src/service.rs's tests of the Rust gasho-hub. The files and commands of both
// systems are checked on either, through goos. Beside them, the files are the Go one's byte for byte (testdata,
// recorded by csharp/scripts/record-service-files.sh), and the unit runs under scripts/fake-systemd, never the user's
// systemd.

namespace Gasho.Hub.Tests.Service;

using System.Runtime.Versioning;
using System.Text;
using System.Text.Json;
using Gasho.Hub.Install;
using Gasho.Hub.Service;

[Collection(EnvCollection.Name)]
[UnsupportedOSPlatform("windows")]
public sealed class ServiceTests : IDisposable
{
    readonly T t = new();
    readonly string was = service.goos;

    public void Dispose()
    {
        service.goos = was;
        t.Dispose();
    }

    static service.Input input(List<string> argv, string cwd) => new() { Argv = argv, Cwd = cwd, Path = "/opt/node 24/bin:/usr/bin", Home = "/home/u" };

    void on(string system) => service.goos = system;

    static void has(string text, string part) => Assert.True(text.Contains(part, StringComparison.Ordinal), $"no {part} in\n{text}");

    [Fact]
    public void TestTheSystemdUnitQuotesItsCommandEscapesPercentAndDollarAndNeverGivesUp()
    {
        List<string> argv = ["/opt/node 24/bin/node", "say \"hi\" \\ back 100% $1"];
        string unit = service.SystemdUnitText(input(argv, "/home/u/Gasho 100%"));
        has(unit, "\nWorkingDirectory=/home/u/Gasho 100%%\n");
        has(unit, "ExecStart=\"/opt/node 24/bin/node\" \"say \\\"hi\\\" \\\\ back 100%% $$1\" start");
        has(unit, "\nEnvironment=\"PATH=/opt/node 24/bin:/usr/bin\"\n");
        has(unit, "\nStartLimitIntervalSec=0\n");
        has(unit, "\nRestart=on-failure\n");
        // Read back as written.
        Assert.Equal([.. argv, "start"], service.Argv(unit));
    }

    [Fact]
    public void TestTheLaunchdAgentRunsStartWithItsPathsEscapedAndLogsInLibraryLogs()
    {
        string mac = "/Users/u/Gasho & <co>'s \"hub\"";
        List<string> argv = ["/bin/sh", mac + "/x"];
        var @in = input(argv, mac);
        @in.Home = "/Users/u";
        string plist = service.LaunchdPlist(@in);
        has(plist, "<string>local.gasho.hub</string>");
        has(plist, "<string>/Users/u/Gasho &amp; &lt;co&gt;'s &quot;hub&quot;/x</string>\n    <string>start</string>");
        has(plist, "<string>/Users/u/Library/Logs/gasho-hub.log</string>");
        has(plist, "<key>PATH</key>\n    <string>/opt/node 24/bin:/usr/bin</string>");
        Assert.Equal(["/bin/sh", mac + "/x", "start"], service.Argv(plist));
    }

    [Fact]
    public void TestTheFileRunsTheScriptOrNot()
    {
        var l = install.LayoutIn("/home/u/.local/share/gasho/hub");
        var argv = install.ManagedArgv("/usr/bin/node", l);
        foreach (var text in (string[])[service.SystemdUnitText(input(argv, "/home/u")), service.LaunchdPlist(input(argv, "/home/u"))])
        {
            Assert.True(service.RunsScript(text, l), $"does not run the script:\n{text}");
            Assert.False(service.RunsScript(text, install.LayoutIn("/elsewhere")), $"runs the script of another layout:\n{text}");
        }
        // The TypeScript gasho-hub's own file.
        List<string> ts = ["/usr/bin/node", "--disable-warning=ExperimentalWarning", l.Launcher];
        Assert.False(service.RunsScript(service.SystemdUnitText(input(ts, "/home/u")), l), "the TypeScript gasho-hub's file runs the script");
    }

    [Theory]
    [InlineData("/opt/node/bin/node", "/home/u/.npm/_npx/24d8/node_modules/.bin:/home/u/Gasho/node_modules/.bin:/opt/node/bin:/usr/bin:/usr/bin", "/opt/node/bin:/usr/bin")]
    [InlineData("/usr/bin/node", "", "/usr/bin")]
    [InlineData("node", "/usr/bin", "/usr/bin")]
    public void TestTheServicesPathHasNodeFirstAndNotTheFoldersNpmAdds(string node, string shell, string want)
    {
        Assert.Equal(want, service.Path(node, shell));
    }

    static List<string> words(List<service.Step> steps) => [.. steps.Select(s => string.Join(' ', s.Argv))];

    [Fact]
    public void TestTheCommandsThatLoadTheService()
    {
        on("linux");
        Assert.Equal(
            ["systemctl --user daemon-reload", "systemctl --user enable gasho-hub", "systemctl --user restart gasho-hub"],
            words(service.ActivateCommands("/f", 501, true)));
        Assert.Equal(2, service.ActivateCommands("/f", 501, false).Count);
        var mac = service.LaunchdReplaceCommands(service.LaunchdLabel, "/f", 501);
        Assert.Equal("launchctl bootout gui/501/local.gasho.hub", string.Join(' ', mac[0].Argv));
        Assert.True(mac[0].MayFail && mac[1].MayFail && !mac[2].MayFail, string.Join("; ", words(mac)));
        Assert.Equal(["sh", "gui/501", "/f"], mac[2].Argv[3..]);
        on("darwin");
        var got = service.ActivateCommands("/f", 501, true);
        Assert.Equal(words(mac), words(got));
        Assert.Equal(mac.Select(s => s.MayFail), got.Select(s => s.MayFail));
    }

    [Theory]
    [InlineData("linux")]
    [InlineData("darwin")]
    public void TestItRunsAsTheServiceOnlyWhenTheScriptStartedItUnderSystemdOrLaunchd(string system)
    {
        static Func<string, string?> env(params string[] pairs) => k =>
        {
            for (int i = 0; i < pairs.Length; i += 2)
            {
                if (pairs[i] == k)
                {
                    return pairs[i + 1];
                }
            }
            return null;
        };
        on(system);
        foreach (var (e, want) in new (Func<string, string?>, bool)[]
        {
            (env("GASHO_HUB_LAUNCHER", "1", "INVOCATION_ID", "x"), system == "linux"),
            (env("INVOCATION_ID", "x"), false),
            (env("GASHO_HUB_LAUNCHER", "1"), false),
            (env("GASHO_HUB_LAUNCHER", "1", "XPC_SERVICE_NAME", "local.gasho.hub"), system == "darwin"),
        })
        {
            Assert.Equal(want, service.RunAsServiceIn(e));
        }
    }

    [Fact]
    public void TestHomebrewsNodeIsNamedByALinkThatOutlivesItsVersion()
    {
        Assert.Equal(("/opt/homebrew", "node@24"), service.CellarNode("/opt/homebrew/Cellar/node@24/24.1.0/bin/node"));
        Assert.Null(service.CellarNode("/usr/bin/node"));
        static string? real(string f) => f is "/opt/homebrew/Cellar/node/24.1.0/bin/node" or "/opt/homebrew/bin/node" ? "R" : null;
        Assert.Equal("/opt/homebrew/bin/node", service.StableNode("/opt/homebrew/Cellar/node/24.1.0/bin/node", real));
        Assert.Equal("/usr/bin/node", service.StableNode("/usr/bin/node", real));
    }

    /// <summary>The cases recorded with the Go gasho-hub (csharp/scripts/record-service-files.go).</summary>
    public static TheoryData<string> Recorded()
    {
        var data = new TheoryData<string>();
        foreach (var c in recorded().RootElement.EnumerateArray())
        {
            data.Add(c.GetProperty("name").GetString()!);
        }
        return data;
    }

    static string testdata(string name) => Path.Combine(T.Root(), "csharp/tests/GashoHub.Tests/Service/testdata", name);

    static JsonDocument recorded() => JsonDocument.Parse(File.ReadAllBytes(testdata("cases.json")));

    static List<string> strings(JsonElement e) => [.. e.EnumerateArray().Select(w => w.GetString()!)];

    // The files are the Go gasho-hub's, byte for byte, and are read back as it reads them.
    [Theory]
    [MemberData(nameof(Recorded))]
    public void TestTheFilesAreTheGoOnesByteForByte(string name)
    {
        using var doc = recorded();
        var c = doc.RootElement.EnumerateArray().First(c => c.GetProperty("name").GetString() == name);
        var i = c.GetProperty("input");
        var @in = new service.Input
        {
            Argv = strings(i.GetProperty("Argv")),
            Cwd = i.GetProperty("Cwd").GetString()!,
            Path = i.GetProperty("Path").GetString()!,
            Home = i.GetProperty("Home").GetString()!,
        };
        string unit = service.SystemdUnitText(@in), plist = service.LaunchdPlist(@in);
        Assert.Equal(File.ReadAllBytes(testdata(name + ".service")), Encoding.UTF8.GetBytes(unit));
        Assert.Equal(File.ReadAllBytes(testdata(name + ".plist")), Encoding.UTF8.GetBytes(plist));
        Assert.Equal(strings(c.GetProperty("unit")), service.Argv(unit));
        Assert.Equal(strings(c.GetProperty("plist")), service.Argv(plist));
        on("linux");
        Assert.Equal(unit, service.Text(@in));
        on("darwin");
        Assert.Equal(plist, service.Text(@in));
        on("windows");
        Assert.Null(service.Text(@in));
    }

    [Fact]
    public void TestTheFileGoesInTheUsersConfigOrLaunchAgents()
    {
        t.Setenv("XDG_CONFIG_HOME", null);
        on("linux");
        Assert.Equal("/home/u/.config/systemd/user/gasho-hub.service", service.File("/home/u"));
        t.Setenv("XDG_CONFIG_HOME", "/cfg");
        Assert.Equal("/cfg/systemd/user/gasho-hub.service", service.File("/home/u"));
        on("darwin");
        Assert.Equal("/Users/u/Library/LaunchAgents/local.gasho.hub.plist", service.File("/Users/u"));
        Assert.Equal("launchctl bootstrap gui/501 /f", service.StartLater("/f", 501));
        Assert.Equal(["launchctl", "kickstart", "-k", "gui/501/local.gasho.hub"], service.RestartCommand(501));
        Assert.Equal("tail -n 100 /Users/u/Library/Logs/gasho-hub.log", service.LogHint("/Users/u"));
        on("linux");
        Assert.Equal("systemctl --user start gasho-hub", service.StartLater("/f", 501));
        Assert.Equal(["systemctl", "--user", "restart", "gasho-hub"], service.RestartCommand(501));
        Assert.Equal("journalctl --user -u gasho-hub -n 100", service.LogHint("/home/u"));
        on("windows");
        Assert.Null(service.File("/home/u"));
    }

    [Fact]
    public void TestTheFileIsWrittenWhenItChangesAndTheOneBeforeIsKept()
    {
        string file = Path.Combine(t.TempDir(), "systemd/user/gasho-hub.service");
        Assert.True(service.WriteFile(file, "one\n"));
        Assert.False(File.Exists(file + ".bak"));
        Assert.False(service.WriteFile(file, "one\n"));
        Assert.True(service.WriteFile(file, "two\n"));
        Assert.Equal("one\n", File.ReadAllText(file + ".bak"));
        Assert.Equal("two\n", File.ReadAllText(file));
        // 0o644, less the umask.
        Assert.Equal((UnixFileMode)0, File.GetUnixFileMode(file) & (UnixFileMode)0b001_011_011);
        // A folder where it goes: its error, without the path it repeats.
        string blocked = Path.Combine(t.TempDir(), "f");
        File.WriteAllText(blocked, "");
        Assert.Equal(blocked + "/x: not a directory", Assert.Throws<GoError>(() => service.WriteFile(Path.Combine(blocked, "x/gasho-hub.service"), "x")).Message);
    }

    [Fact]
    public void TestTheStepsRunAndTheFirstThatFailsSaysHow()
    {
        string dir = t.TempDir();
        string log = Path.Combine(dir, "log");
        service.RunSteps(
        [
            new service.Step { Argv = ["/bin/sh", "-c", "echo one >>\"$1\"; exit 3", "sh", log], MayFail = true },
            new service.Step { Argv = ["/bin/sh", "-c", "echo two >>\"$1\"", "sh", log] },
        ]);
        Assert.Equal("one\ntwo\n", File.ReadAllText(log));
        var e = Assert.Throws<GoError>(() => service.RunSteps(
        [
            new service.Step { Argv = ["/bin/sh", "-c", "exit 4"] },
            new service.Step { Argv = ["/bin/sh", "-c", "echo three >>\"$1\"", "sh", log] },
        ]));
        Assert.Equal("/bin/sh -c exit 4 failed: exit status: 4", e.Message);
        Assert.Equal("one\ntwo\n", File.ReadAllText(log));
        t.Setenv("PATH", dir);
        Assert.Equal(
            "gasho-hub-no-such-command --user failed: exec: \"gasho-hub-no-such-command\": executable file not found in $PATH",
            Assert.Throws<GoError>(() => service.RunSteps([new service.Step { Argv = ["gasho-hub-no-such-command", "--user"] }])).Message);
        Assert.Equal(
            dir + "/none failed: fork/exec " + dir + "/none: no such file or directory",
            Assert.Throws<GoError>(() => service.RunSteps([new service.Step { Argv = [dir + "/none"] }])).Message);
    }

    [Fact]
    public void TestWhichFindsTheFirstNameOnPathThatMayBeRun()
    {
        string a = t.TempDir(), b = t.TempDir();
        File.WriteAllText(Path.Combine(a, "node"), "");
        File.WriteAllText(Path.Combine(b, "node"), "#!/bin/sh\n");
        File.SetUnixFileMode(Path.Combine(b, "node"), (UnixFileMode)0b111_101_101);
        t.Setenv("PATH", ":" + a + ":" + b);
        Assert.Equal(Path.Combine(b, "node"), service.Which("node"));
        Assert.Equal(Path.Combine(b, "node"), service.Node());
        Assert.Equal("", service.Which("gasho-hub-no-such-command"));
        t.Setenv("PATH", a);
        Assert.Equal("node", service.Node());
    }

    /// <summary>The major version of the node on PATH; 0 when there is none.</summary>
    static int nodeMajor()
    {
        var output = new StringBuilder();
        if (service.Which("node") == "" || service.Run(["node", "--version"], show: false, output) is not null)
        {
            return 0;
        }
        var digits = output.ToString().TrimStart('v').Split('.')[0];
        return int.TryParse(digits, System.Globalization.CultureInfo.InvariantCulture, out int n) ? n : 0;
    }

    // The unit, as `gasho-hub install` writes it, is run by scripts/fake-systemd (as systemd reads it: ExecStart and
    // Environment quoted, $$ and %%) through the commands that load it: its program starts with INVOCATION_ID set and
    // runs as the service. The user's own systemd is never asked.
    [Fact]
    public void TestTheUnitRunsUnderTheStandInForSystemd()
    {
        if (!OperatingSystem.IsLinux())
        {
            Assert.Skip("scripts/fake-systemd stands in for Linux's systemd");
        }
        // On CI (the csharp job sets Node.js 24 up), never passed over: a job without it fails here.
        if (nodeMajor() < 24 && os.Getenv("CI") == "")
        {
            Assert.Skip("scripts/fake-systemd runs on Node.js 24 or later");
        }
        Assert.True(nodeMajor() >= 24, "scripts/fake-systemd runs on Node.js 24 or later: the CI job has none");
        string tmp = t.TempDir();
        string home = Path.Combine(tmp, "home 100% $HOME");
        string state = Path.Combine(tmp, "state");
        Directory.CreateDirectory(home);
        Directory.CreateDirectory(state);
        t.Setenv("XDG_CONFIG_HOME", Path.Combine(tmp, "config"));
        t.Setenv("FAKE_SYSTEMD_DIR", state);
        string fake = Path.Combine(T.Root(), "scripts/fake-systemd");
        t.Setenv("PATH", fake + ":" + os.Getenv("PATH"));
        // Never the user's own systemctl.
        Assert.Equal(Path.Combine(fake, "systemctl"), service.Which("systemctl"));
        on("linux");
        // The program: says how it was started, then ends with 0 (no restart).
        string said = Path.Combine(tmp, "said");
        string program = Path.Combine(tmp, "gasho hub \"x\"");
        File.WriteAllText(program, "#!/bin/sh\nprintf '%s|%s|%s|%s\\n' \"$*\" \"$INVOCATION_ID\" \"$PWD\" \"$PATH\" >\"$GASHO_TEST_SAID\"\n");
        File.SetUnixFileMode(program, (UnixFileMode)0b111_101_101);
        t.Setenv("GASHO_TEST_SAID", said);
        string file = service.File(home)!;
        string text = service.SystemdUnitText(new service.Input { Argv = [program, "50% $1"], Cwd = home, Path = "/opt/x 1:/usr/bin:/bin", Home = home });
        Assert.True(service.WriteFile(file, text));
        try
        {
            service.RunSteps(service.ActivateCommands(file, service.UID(), true));
            var until = DateTime.UtcNow + TimeSpan.FromSeconds(20);
            while (!File.Exists(said) && DateTime.UtcNow < until)
            {
                Thread.Sleep(100);
            }
            var parts = File.ReadAllText(said).TrimEnd('\n').Split('|');
            Assert.Equal("50% $1 start", parts[0]);
            Assert.StartsWith("fake-", parts[1], StringComparison.Ordinal);
            Assert.Equal(filepath.EvalSymlinks(home), parts[2]);
            Assert.Equal("/opt/x 1:/usr/bin:/bin", parts[3]);
            Assert.True(service.RunAsServiceIn(k => k switch
            {
                "GASHO_HUB_LAUNCHER" => "1",
                "INVOCATION_ID" => parts[1],
                _ => null,
            }));
        }
        finally
        {
            Assert.Null(service.Run([Path.Combine(fake, "systemctl"), "--user", "stop", "gasho-hub"], show: false, null));
        }
    }
}
