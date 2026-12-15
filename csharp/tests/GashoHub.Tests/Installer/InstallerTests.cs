// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/installer/installer_test.go: src/installer.rs's tests of the Rust gasho-hub.

namespace Gasho.Hub.Tests.Installer;

using System.Runtime.Versioning;
using Gasho.Hub.Install;
using Gasho.Hub.Installer;
using Gasho.Hub.SelfUpdate;
using Gasho.Hub.Service;

[Collection(EnvCollection.Name)]
[UnsupportedOSPlatform("windows")]
public sealed class InstallerTests : IDisposable
{
    readonly T t = new();
    readonly string was = service.goos;

    public void Dispose()
    {
        service.goos = was;
        t.Dispose();
    }

    static void release(string dir, string says)
    {
        Directory.CreateDirectory(Path.Combine(dir, "web"));
        File.WriteAllText(Path.Combine(dir, "web/index.html"), "<!doctype html>");
        File.WriteAllText(Path.Combine(dir, "web/build.json"), "{\"build\":\"x\"}");
        File.WriteAllText(Path.Combine(dir, "gasho-hub"), "#!/bin/sh\necho " + says + "\n");
        File.SetUnixFileMode(Path.Combine(dir, "gasho-hub"), (UnixFileMode)0b111_101_101);
    }

    static List<string> names(string dir)
    {
        var n = Directory.EnumerateFileSystemEntries(dir).Select(Path.GetFileName).Select(x => x!).ToList();
        n.Sort(utf8.Order);
        return n;
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#213")]
    public void TestAReleaseIsPutInItsFolderWholeAndOneThereIsKept()
    {
        string tmp = t.TempDir();
        var l = install.LayoutIn(Path.Combine(tmp, "hub"));
        string unpacked = Path.Combine(tmp, "unpacked");
        release(unpacked, "1.0.0");
        string dir = installer.PlaceRelease(l, "1.0.0", unpacked);
        Assert.True(selfupdate.WholeRelease(dir), "not whole");
        Assert.Equal(["1.0.0"], names(l.Versions));
        // The mode of gasho-hub is kept.
        Assert.True(install.Executable(install.BinaryIn(dir)), "gasho-hub may not be run");
        // Not whole: refused, and nothing is left.
        string half = Path.Combine(tmp, "half");
        Directory.CreateDirectory(half);
        File.WriteAllText(Path.Combine(half, "gasho-hub"), "");
        Assert.Throws<GoError>(() => installer.PlaceRelease(l, "1.0.1", half));
        Assert.Single(names(l.Versions));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#213")]
    public void TestWhatIsInstalledAndHowATrialEnds()
    {
        var l = install.LayoutIn(Path.Combine(t.TempDir(), "hub"));
        Assert.Equal(new installer.Found { Other = "" }, installer.FoundIn(l, "1.0.0"));
        // The TypeScript one.
        string ts = install.CLIIn(install.VersionDir(l, "0.28.1"));
        Directory.CreateDirectory(Path.GetDirectoryName(ts)!);
        File.WriteAllText(ts, "");
        selfupdate.SwitchTo(l, "0.28.1");
        Assert.Equal(new installer.Found { Other = "0.28.1" }, installer.FoundIn(l, "1.0.0"));
        release(install.VersionDir(l, "1.0.0"), "1.0.0");
        selfupdate.BeginTrial(l, "0.28.1", "1.0.0", 100);
        Assert.Equal(new installer.Found { This = true, Other = "" }, installer.FoundIn(l, "1.0.0"));
        Assert.Null(installer.TrialEndOf(l, "0.28.1", "1.0.0", 100));
        // Gone back.
        selfupdate.SwitchTo(l, "0.28.1");
        File.WriteAllText(l.RollbackFile, "{\"from\":\"1.0.0\",\"to\":\"0.28.1\",\"error\":\"boom\",\"at\":150}");
        var end = installer.TrialEndOf(l, "0.28.1", "1.0.0", 100);
        Assert.Equal(new installer.TrialEnd { Error = "boom" }, end);
        // One that went back before this switch does not count; a confirmed trial is gone from the record.
        Assert.Null(installer.TrialEndOf(l, "0.28.1", "1.0.0", 200));
        selfupdate.SwitchTo(l, "1.0.0");
        File.Delete(l.TrialFile);
        Assert.Equal(new installer.TrialEnd { Confirmed = true }, installer.TrialEndOf(l, "0.28.1", "1.0.0", 200));
    }

    [Fact]
    public void TestTheLinkInLocalBinAndTheLineForPath()
    {
        string tmp = t.TempDir();
        var l = install.LayoutIn(Path.Combine(tmp, "hub"));
        string home = Path.Combine(tmp, "home");
        var (link, taken) = installer.LinkBin(l, home);
        Assert.Equal(Path.Combine(home, ".local/bin/gasho-hub"), link);
        Assert.False(taken);
        Assert.Equal(Path.Combine(l.Current, "gasho-hub"), new FileInfo(link).LinkTarget);
        // Again: the same link.
        Assert.Equal((link, false), installer.LinkBin(l, home));
        Assert.True(installer.OnPath(Path.Combine(home, ".local/bin"), "/usr/bin:" + home + "/.local/bin/"), "not on PATH");
        var (rc, line) = installer.RCFor(home, "/bin/zsh", "", false);
        Assert.Equal(Path.Combine(home, ".zshrc"), rc);
        Assert.True(installer.AddLine(rc, line));
        Assert.False(installer.AddLine(rc, line));
        Assert.Equal(Path.Combine(home, ".bash_profile"), installer.RCFor(home, "/bin/bash", "", true).File);
        Assert.Equal(Path.Combine(home, ".config/fish/conf.d/gasho-hub.fish"), installer.RCFor(home, "/usr/bin/fish", "", false).File);
        // A file there that is no link is left as it is.
        File.Delete(link);
        File.WriteAllText(link, "mine");
        Assert.True(installer.LinkBin(l, home).Taken);
    }

    [Theory]
    [InlineData("", null)]
    [InlineData("beta", "beta")]
    [InlineData("stable", "stable")]
    public void TestGashoHubChannelIsBetaStableOrNothing(string value, string? want)
    {
        Assert.Equal(want, installer.ChannelOf(value)?.Value);
        if (value == "")
        {
            Assert.Equal("GASHO_HUB_CHANNEL is neither beta nor stable: Stable", Assert.Throws<GoError>(() => installer.ChannelOf("Stable")).Message);
        }
    }

    // Beside the Go tests: the line is added after what the file has, the link moves to another `current`, and the
    // service's file is the one this install runs.
    [Fact]
    public void TestTheLineIsAddedOnceAfterWhatTheFileHas()
    {
        string home = t.TempDir();
        var (rc, line) = installer.RCFor(home, "/bin/sh", "", false);
        Assert.Equal(Path.Combine(home, ".profile"), rc);
        Assert.Equal("export PATH=\"$HOME/.local/bin:$PATH\"", line);
        Assert.Equal(Path.Combine(home, "z/.zshrc"), installer.RCFor(home, "zsh", Path.Combine(home, "z"), false).File);
        Assert.Equal(Path.Combine(home, ".bashrc"), installer.RCFor(home, "/bin/bash", "", false).File);
        Assert.Equal("fish_add_path \"$HOME/.local/bin\"", installer.RCFor(home, "fish", "", false).Line);
        File.WriteAllText(rc, "PS1=x");
        Assert.True(installer.AddLine(rc, line));
        Assert.Equal("PS1=x\n\n" + installer.RCMark + "\n" + line + "\n", File.ReadAllText(rc));
        string fish = installer.RCFor(home, "fish", "", false).File;
        Assert.True(installer.AddLine(fish, "x"));
        Assert.Equal("\n" + installer.RCMark + "\nx\n", File.ReadAllText(fish));
        Assert.False(installer.OnPath(Path.Combine(home, ".local/bin"), "/usr/bin::/bin"));
        Assert.Equal(TimeSpan.FromSeconds(180), installer.TrialWait(60_000));
        Assert.Equal(TimeSpan.FromSeconds(120), installer.TrialWait(-1));
    }

    [Fact]
    public void TestTheLinkMovesToAnotherCurrent()
    {
        string tmp = t.TempDir();
        string home = Path.Combine(tmp, "home");
        var (link, _) = installer.LinkBin(install.LayoutIn(Path.Combine(tmp, "a")), home);
        installer.LinkBin(install.LayoutIn(Path.Combine(tmp, "b")), home);
        Assert.Equal(Path.Combine(tmp, "b/current/gasho-hub"), new FileInfo(link).LinkTarget);
        Assert.Equal([".local"], names(home));
        Assert.Equal(["gasho-hub"], names(Path.Combine(home, ".local/bin")));
    }

    [Fact]
    public void TestTheServicesFileRunsThisInstall()
    {
        string tmp = t.TempDir();
        string bin = Path.Combine(tmp, "bin");
        Directory.CreateDirectory(bin);
        File.WriteAllText(Path.Combine(bin, "node"), "#!/bin/sh\n");
        File.SetUnixFileMode(Path.Combine(bin, "node"), (UnixFileMode)0b111_101_101);
        t.Setenv("HOME", "/home/u");
        t.Setenv("PATH", bin + ":/usr/bin");
        var l = install.LayoutIn("/home/u/.local/share/gasho/hub");
        service.goos = "linux";
        var managed = new service.Input { Argv = install.ManagedArgv(Path.Combine(bin, "node"), l), Cwd = "/home/u", Path = bin + ":/usr/bin", Home = "/home/u" };
        Assert.Equal(service.SystemdUnitText(managed), installer.ServiceText(install.Managed("1.0.0"), l));
        var repo = managed with { Argv = ["/src/go/bin/gasho-hub"] };
        Assert.Equal(service.SystemdUnitText(repo), installer.ServicePrint(install.Repo("/src/go/bin/gasho-hub"), l));
        service.goos = "darwin";
        Assert.Equal(service.LaunchdPlist(managed), installer.ServicePrint(install.Managed("1.0.0"), l));
        service.goos = "plan9";
        Assert.Equal(
            $"no service for {(runtime.GOOS == "darwin" ? "macos" : runtime.GOOS)}; run the Gasho server with: gasho-hub start",
            Assert.Throws<GoError>(() => installer.ServicePrint(install.Managed("1.0.0"), l)).Message);
    }
}
