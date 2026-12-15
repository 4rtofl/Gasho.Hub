// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/install/install_test.go: src/install.rs's tests of the Rust gasho-hub.

namespace Gasho.Hub.Tests.Install;

using System.Diagnostics;
using System.Runtime.Versioning;
using Gasho.Hub.Install;
using Gasho.Hub.Latest;

[Collection(EnvCollection.Name)]
[UnsupportedOSPlatform("windows")]
public sealed class InstallTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    [Fact]
    public void TestTheLayoutIsTheTypeScriptOnesAndAReleaseLiesFlatInItsFolder()
    {
        var l = install.LayoutIn("/h/.local/share/gasho/hub");
        foreach (var (got, want) in new (string, string)[]
        {
            (l.Current, "/h/.local/share/gasho/hub/current"),
            (l.Launcher, "/h/.local/share/gasho/hub/launcher.mjs"),
            (l.TrialFile, "/h/.local/share/gasho/hub/trial.json"),
            (l.UpdateFile, "/h/.local/share/gasho/hub/update.json"),
            (l.RollbackFile, "/h/.local/share/gasho/hub/rollback.json"),
            (l.LastErrorFile, "/h/.local/share/gasho/hub/last-error.json"),
            (install.CLIIn(install.VersionDir(l, "0.28.1")), "/h/.local/share/gasho/hub/versions/0.28.1/node_modules/@4rtofl/gasho-hub/lib/cli.js"),
            (install.BinaryIn(install.VersionDir(l, "1.0.0")), "/h/.local/share/gasho/hub/versions/1.0.0/gasho-hub"),
        })
        {
            Assert.Equal(want, got);
        }
    }

    [Fact]
    public void TestThisMachineIsNamedAsNodeNamesIt()
    {
        string m = install.Machine();
        switch (runtime.GOOS + "/" + runtime.GOARCH)
        {
            case "linux/amd64":
                Assert.Equal("linux-x64", m);
                break;
            case "darwin/arm64":
                Assert.Equal("darwin-arm64", m);
                break;
        }
        Assert.NotEqual("", m);
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#213")]
    public void TestHowItWasInstalledFromWhereItRuns()
    {
        var l = install.LayoutIn("/h/d");
        List<string> dirs = [l.Versions, "/real/d/versions"];
        Assert.Equal(install.Managed("1.0.0"), install.InstallOf(install.BinaryIn(install.VersionDir(l, "1.0.0")), dirs));
        Assert.Equal(install.Managed("1.0.1"), install.InstallOf("/real/d/versions/1.0.1/gasho-hub", dirs));
        foreach (var other in (string[])
        [
            filepath.Join(install.VersionDir(l, "1.0.0"), "web/gasho-hub"),
            filepath.Join(l.Versions, ".1.0.0-12-abc/gasho-hub"),
            "/tmp/gasho-hub.XXXX/gasho-hub",
            "/src/Gasho.Hub/go/bin/gasho-hub",
        ])
        {
            Assert.False(install.InstallOf(other, dirs).Managed, other);
        }
    }

    [Fact]
    public void TestTheScriptRunsCurrentsGashoHubElseTheTypeScriptLauncher()
    {
        string dir = t.TempDir();
        string root = Path.Combine(dir, "hub");
        var l = install.LayoutIn(root);
        Directory.CreateDirectory(install.VersionDir(l, "1.0.0"));
        File.CreateSymbolicLink(l.Current, "versions/1.0.0");
        string node = Path.Combine(dir, "node");
        File.WriteAllText(node, "#!/bin/sh\necho node \"$@\" \"$GASHO_HUB_HOME\" \"$GASHO_HUB_LAUNCHER\"\n");
        File.SetUnixFileMode(node, (UnixFileMode)0b111_101_101);
        string run()
        {
            List<string> argv = [.. install.ManagedArgv(node, l), "start"];
            var start = new ProcessStartInfo(argv[0]) { RedirectStandardOutput = true };
            foreach (var a in argv.Skip(1))
            {
                start.ArgumentList.Add(a);
            }
            using var p = Process.Start(start)!;
            string output = p.StandardOutput.ReadToEnd();
            p.WaitForExit();
            Assert.Equal(0, p.ExitCode);
            return output;
        }
        Assert.Equal("node --disable-warning=ExperimentalWarning " + root + "/launcher.mjs start " + root + " 1\n", run());
        string binary = install.BinaryIn(install.VersionDir(l, "1.0.0"));
        File.WriteAllText(binary, "#!/bin/sh\necho binary \"$@\" \"$GASHO_HUB_HOME\" \"$GASHO_HUB_LAUNCHER\"\n");
        File.SetUnixFileMode(binary, (UnixFileMode)0b110_100_100);
        // Not runnable: still the launcher.
        Assert.StartsWith("node ", run(), StringComparison.Ordinal);
        File.SetUnixFileMode(binary, (UnixFileMode)0b111_101_101);
        Assert.Equal("binary start " + root + " 1\n", run());
        Assert.Equal(["/src/go/bin/gasho-hub"], install.ServiceArgv(install.Repo("/src/go/bin/gasho-hub"), "node", l));
    }

    [Fact]
    public void TestReleasesComeFromGasho4rtoflOrgUnlessToldOtherwise()
    {
        if (os.LookupEnv(latest.HubReleasesEnv) is not null)
        {
            Assert.Skip(latest.HubReleasesEnv + " is set");
        }
        Assert.Equal("https://gasho.4rtofl.org/hub", install.ReleasesBase());
        Assert.Equal("curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh", install.InstallCommand());
        t.Setenv(latest.HubReleasesEnv, "http://127.0.0.1:1/hub//");
        Assert.Equal("http://127.0.0.1:1/hub", install.ReleasesBase());
    }

    // Beside the Go tests: what runs a version, the files of `versions` through links, and where the layout is.
    [Fact]
    public void TestWhatRunsAVersionAndWhereTheLayoutIs()
    {
        string dir = t.TempDir();
        var l = install.LayoutIn(Path.Combine(dir, "hub"));
        string v1 = install.VersionDir(l, "1.0.0"), ts = install.VersionDir(l, "0.28.1");
        Assert.Null(install.ProgramIn(v1, "node"));
        Directory.CreateDirectory(Path.GetDirectoryName(install.CLIIn(ts))!);
        File.WriteAllText(install.CLIIn(ts), "");
        Assert.Equal(["/n", install.CLIIn(ts)], install.ProgramIn(ts, "/n"));
        Assert.Equal(filepath.Join(install.TSPackageIn(ts), "web"), install.WebIn(ts));
        Assert.Equal(filepath.Join(install.TSPackageIn(ts), "lib/launcher.js"), install.TSLauncherIn(ts));
        Directory.CreateDirectory(v1);
        File.WriteAllText(install.BinaryIn(v1), "#!/bin/sh\n");
        Assert.True(install.IsFile(install.BinaryIn(v1)));
        Assert.False(install.Executable(install.BinaryIn(v1)));
        File.SetUnixFileMode(install.BinaryIn(v1), (UnixFileMode)0b111_101_101);
        Assert.Equal([install.BinaryIn(v1)], install.ProgramIn(v1, "node"));
        Assert.Equal(filepath.Join(v1, "web"), install.WebIn(v1));
        // Through links; a folder or a link to nothing is no file.
        File.CreateSymbolicLink(l.Current, "versions/1.0.0");
        Assert.True(install.Executable(install.BinaryIn(l.Current)));
        Assert.False(install.IsFile(v1));
        File.CreateSymbolicLink(Path.Combine(dir, "gone"), "none");
        Assert.False(install.IsFile(Path.Combine(dir, "gone")));
        Assert.False(install.Executable(Path.Combine(dir, "gone")));
        // The versions folder as configured and as its real path.
        Assert.Equal([l.Versions], install.VersionsDirs(l));
        File.CreateSymbolicLink(Path.Combine(dir, "link"), "hub");
        var linked = install.LayoutIn(Path.Combine(dir, "link"));
        Assert.Equal([linked.Versions, filepath.EvalSymlinks(l.Versions)], install.VersionsDirs(linked));

        t.Setenv("GASHO_HUB_HOME", null);
        t.Setenv("XDG_DATA_HOME", null);
        t.Setenv("HOME", "/home/x");
        Assert.Equal("/home/x/.local/share/gasho/hub", install.LayoutOf().Root);
        t.Setenv("XDG_DATA_HOME", "/data");
        Assert.Equal("/data/gasho/hub/versions", install.LayoutOf().Versions);
        t.Setenv("GASHO_HUB_HOME", "/opt/hub");
        Assert.Equal("/opt/hub/current", install.LayoutOf().Current);
        Assert.Equal("/home/x", install.HomeDir());
        Assert.NotEqual("", install.ThisProgram());
    }
}
