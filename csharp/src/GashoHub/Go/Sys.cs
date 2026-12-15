// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the Go gasho-hub uses of Go's runtime and syscall: the system and the machine it was built for (runtime.GOOS,
// runtime.GOARCH), and the calls of the system that .NET has no API for (syscall.Access, syscall.Getuid), made to libc.
// The binary binds them at link time (DirectPInvoke, GashoHub.csproj), as a static one cannot load libc as it runs.

namespace Gasho.Hub.Go;

using System.Runtime.InteropServices;

/// <summary>Go's runtime.</summary>
public static class runtime
{
    /// <summary>runtime.GOOS: linux, darwin (macOS), windows, freebsd.</summary>
    public static readonly string GOOS = goos();

    /// <summary>runtime.GOARCH: amd64, arm64, 386, arm, riscv64, ...</summary>
    public static readonly string GOARCH = goarch(RuntimeInformation.ProcessArchitecture);

    static string goos()
    {
        if (OperatingSystem.IsLinux())
        {
            return "linux";
        }
        if (OperatingSystem.IsMacOS())
        {
            return "darwin";
        }
        if (OperatingSystem.IsWindows())
        {
            return "windows";
        }
        if (OperatingSystem.IsFreeBSD())
        {
            return "freebsd";
        }
        return RuntimeInformation.OSDescription.Split(' ')[0].ToLowerInvariant();
    }

    /// <summary>The architecture as Go names it.</summary>
    internal static string goarch(Architecture a) => a switch
    {
        Architecture.X64 => "amd64",
        Architecture.X86 => "386",
        Architecture.Arm64 => "arm64",
        Architecture.Arm or Architecture.Armv6 => "arm",
        Architecture.RiscV64 => "riscv64",
        Architecture.LoongArch64 => "loong64",
        Architecture.S390x => "s390x",
        Architecture.Ppc64le => "ppc64le",
        Architecture.Wasm => "wasm",
        _ => a.ToString().ToLowerInvariant(),
    };
}

/// <summary>Go's syscall, as the Go gasho-hub uses it.</summary>
public static partial class syscall
{
    // The numbers of the errors that are the same on Linux and macOS.
    public const int EPERM = 1;
    public const int ENOENT = 2;
    public const int EACCES = 13;
    public const int EEXIST = 17;
    public const int ENOTDIR = 20;
    public const int EISDIR = 21;
    public const int EINVAL = 22;

    /// <summary>syscall.Errno: an error of the system, its Message as Go's table says it ("no such file or directory").
    /// </summary>
    public sealed class Errno(int code) : GoError(Text(code))
    {
        /// <summary>The error's number.</summary>
        public int Code { get; } = code;
    }

    /// <summary>syscall.Access: whether this process may use path as mode asks (1: X_OK, 2: W_OK, 4: R_OK; 0: that it is
    /// there), by its real user and group, through links. Errno says why not.</summary>
    public static void Access(string path, uint mode)
    {
        if (access(path, (int)mode) != 0)
        {
            throw new Errno(Marshal.GetLastPInvokeError());
        }
    }

    /// <summary>syscall.Getuid (os.Getuid): this process's real user id.</summary>
    public static int Getuid() => (int)getuid();

    /// <summary>What Go's error of the file system (*os.PathError, *os.LinkError, *os.SyscallError) says after its path:
    /// the text of its errno, as Errno has it, for .NET's error of it. Another error says its Message. .NET keeps no
    /// errno in some: ENOTDIR of opening a file is a DirectoryNotFoundException, as ENOENT is, and says no such file or
    /// directory; a folder opened as a file is an UnauthorizedAccessException, and says permission denied.</summary>
    public static string ErrorText(Exception e)
    {
        switch (e)
        {
            case Errno x:
                return x.Message;
            case FileNotFoundException or DirectoryNotFoundException:
                return Text(ENOENT);
            case UnauthorizedAccessException:
                // EACCES, EPERM or EBADF: .NET keeps which in the error inside.
                return e.InnerException is IOException { HResult: > 0 and < 4096 } inner ? Text(inner.HResult) : Text(EACCES);
            case PathTooLongException:
                return Text(OperatingSystem.IsMacOS() ? 63 : 36);
            case IOException { HResult: > 0 and < 4096 }:
                // .NET's error of an errno it has no type for has the errno as HResult.
                return Text(e.HResult);
            case System.ComponentModel.Win32Exception w:
                return Text(w.NativeErrorCode);
        }
        return e.Message;
    }

    /// <summary>The text of errno code, as Go's table for this system says it; strerror's (in lower case) for one that
    /// the Go gasho-hub never meets.</summary>
    public static string Text(int code)
    {
        string? text = code switch
        {
            EPERM => "operation not permitted",
            ENOENT => "no such file or directory",
            3 => "no such process",
            4 => "interrupted system call",
            5 => "input/output error",
            7 => "argument list too long",
            8 => "exec format error",
            9 => "bad file descriptor",
            10 => "no child processes",
            12 => "cannot allocate memory",
            EACCES => "permission denied",
            14 => "bad address",
            15 => "block device required",
            EEXIST => "file exists",
            ENOTDIR => "not a directory",
            EISDIR => "is a directory",
            EINVAL => "invalid argument",
            23 => "too many open files in system",
            24 => "too many open files",
            25 => "inappropriate ioctl for device",
            26 => "text file busy",
            27 => "file too large",
            28 => "no space left on device",
            29 => "illegal seek",
            30 => "read-only file system",
            31 => "too many links",
            32 => "broken pipe",
            _ => null,
        };
        text ??= OperatingSystem.IsMacOS()
            ? code switch
            {
                6 => "device not configured",
                11 => "resource deadlock avoided",
                16 => "resource busy",
                18 => "cross-device link",
                19 => "operation not supported by device",
                35 => "resource temporarily unavailable",
                62 => "too many levels of symbolic links",
                63 => "file name too long",
                66 => "directory not empty",
                _ => null,
            }
            : code switch
            {
                6 => "no such device or address",
                11 => "resource temporarily unavailable",
                16 => "device or resource busy",
                18 => "invalid cross-device link",
                19 => "no such device",
                36 => "file name too long",
                39 => "directory not empty",
                40 => "too many levels of symbolic links",
                _ => null,
            };
        if (text is not null)
        {
            return text;
        }
        string s = Marshal.GetPInvokeErrorMessage(code);
        return s.Length > 0 ? char.ToLowerInvariant(s[0]) + s[1..] : "errno " + code;
    }

    [LibraryImport("libc", EntryPoint = "access", StringMarshalling = StringMarshalling.Utf8, SetLastError = true)]
    private static partial int access(string path, int mode);

    [LibraryImport("libc", EntryPoint = "getuid")]
    private static partial uint getuid();
}
