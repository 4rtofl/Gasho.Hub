// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What Go/Sys.cs and filepath.EvalSymlinks (Go/Go.cs) give, as Go's runtime, syscall and path/filepath give it.

namespace Gasho.Hub.Tests.Go;

using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Runtime.Versioning;

[UnsupportedOSPlatform("windows")]
public sealed class SysTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    [Fact]
    public void TestTheSystemAndTheMachineAreNamedAsGoNamesThem()
    {
        if (OperatingSystem.IsLinux())
        {
            Assert.Equal("linux", runtime.GOOS);
        }
        if (OperatingSystem.IsMacOS())
        {
            Assert.Equal("darwin", runtime.GOOS);
        }
        Assert.Equal("amd64", runtime.goarch(Architecture.X64));
        Assert.Equal("arm64", runtime.goarch(Architecture.Arm64));
        Assert.Equal("386", runtime.goarch(Architecture.X86));
        Assert.Equal(runtime.goarch(RuntimeInformation.ProcessArchitecture), runtime.GOARCH);
    }

    [Fact]
    public void TestAccessSaysWhetherAFileMayBeRunAndWhyNot()
    {
        string dir = t.TempDir();
        string run = Path.Combine(dir, "run");
        File.WriteAllText(run, "#!/bin/sh\n");
        File.SetUnixFileMode(run, (UnixFileMode)0b111_101_101);
        syscall.Access(run, 1);
        string plain = Path.Combine(dir, "plain");
        File.WriteAllText(plain, "");
        File.SetUnixFileMode(plain, (UnixFileMode)0b110_100_100);
        var e = Assert.Throws<syscall.Errno>(() => syscall.Access(plain, 1));
        Assert.Equal(syscall.EACCES, e.Code);
        Assert.Equal("permission denied", e.Message);
        e = Assert.Throws<syscall.Errno>(() => syscall.Access(Path.Combine(dir, "none"), 1));
        Assert.Equal("no such file or directory", e.Message);
        // Through a link.
        string link = Path.Combine(dir, "link");
        File.CreateSymbolicLink(link, "run");
        syscall.Access(link, 1);
    }

    [Fact]
    public void TestTheUserIdIsIdsOne()
    {
        var id = Process.Start(new ProcessStartInfo("id", "-u") { RedirectStandardOutput = true })!;
        string uid = id.StandardOutput.ReadToEnd().Trim();
        id.WaitForExit();
        Assert.Equal(uid, syscall.Getuid().ToString(System.Globalization.CultureInfo.InvariantCulture));
    }

    [Fact]
    public void TestTheErrorsOfTheFileSystemSayTheirErrnoAsGoDoes()
    {
        string dir = t.TempDir();
        string file = Path.Combine(dir, "f");
        File.WriteAllText(file, "");
        string text(Action a) => syscall.ErrorText(Assert.ThrowsAny<Exception>(a));
        Assert.Equal("no such file or directory", text(() => File.ReadAllText(Path.Combine(dir, "none"))));
        Assert.Equal("no such file or directory", text(() => Directory.GetFiles(Path.Combine(dir, "none"))));
        Assert.Equal("file exists", text(() => File.CreateSymbolicLink(file, "x")));
        // ENOTDIR of an open is .NET's DirectoryNotFoundException, as ENOENT is: it says no such file or directory.
        Assert.Equal("no such file or directory", text(() => File.WriteAllText(Path.Combine(file, "x"), "")));
        // A folder opened as a file is .NET's UnauthorizedAccessException, with no errno.
        Assert.Equal("permission denied", text(() => File.ReadAllText(dir)));
        Assert.Equal("operation not permitted", syscall.ErrorText(new syscall.Errno(syscall.EPERM)));
        Assert.Equal("text", syscall.ErrorText(new GoError("text")));
    }

    [Fact]
    public void TestLinksAreFollowedAsGoFollowsThem()
    {
        string tmp = filepath.EvalSymlinks(t.TempDir());
        Directory.CreateDirectory(Path.Combine(tmp, "a/b"));
        File.WriteAllText(Path.Combine(tmp, "a/b/f"), "");
        File.CreateSymbolicLink(Path.Combine(tmp, "rel"), "a/b");
        File.CreateSymbolicLink(Path.Combine(tmp, "abs"), Path.Combine(tmp, "a"));
        Directory.CreateDirectory(Path.Combine(tmp, "c"));
        File.CreateSymbolicLink(Path.Combine(tmp, "c/up"), "../rel");
        File.CreateSymbolicLink(Path.Combine(tmp, "loop"), "loop");
        File.CreateSymbolicLink(Path.Combine(tmp, "gone"), "none");

        foreach (var (path, want) in new (string, string)[]
        {
            ("rel/f", "a/b/f"),
            ("abs/b/f", "a/b/f"),
            ("c/up/f", "a/b/f"),
            ("c/up/../b/./f", "a/b/f"),
            ("a//b/", "a/b"),
            ("rel", "a/b"),
        })
        {
            Assert.Equal(tmp + "/" + want, filepath.EvalSymlinks(tmp + "/" + path));
        }
        Assert.Equal("/", filepath.EvalSymlinks("/"));
        // A relative path stays relative.
        string rel = Path.GetRelativePath(Directory.GetCurrentDirectory(), tmp);
        if (!rel.StartsWith('/'))
        {
            Assert.Equal(filepath.Clean(rel + "/a/b/f"), filepath.EvalSymlinks(rel + "/rel/f"));
        }

        Assert.Equal("lstat " + tmp + "/none: no such file or directory", Assert.Throws<GoError>(() => filepath.EvalSymlinks(tmp + "/none/x")).Message);
        Assert.Equal("lstat " + tmp + "/none: no such file or directory", Assert.Throws<GoError>(() => filepath.EvalSymlinks(tmp + "/gone")).Message);
        Assert.Equal("not a directory", Assert.Throws<syscall.Errno>(() => filepath.EvalSymlinks(tmp + "/a/b/f/x")).Message);
        Assert.Equal("EvalSymlinks: too many links", Assert.Throws<GoError>(() => filepath.EvalSymlinks(tmp + "/loop")).Message);
    }
}
