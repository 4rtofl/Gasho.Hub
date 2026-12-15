// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What packages webrelease and selfupdate use of Go's os/exec, os and syscall that Go/ has not: a command run as
// exec.Command runs it (found in PATH, stdin from nothing, the environment given or this process's), the signals sent
// to one, and a link renamed over another (os.Rename). The Go gasho-hub has them from Go itself.

namespace Gasho.Hub.WebRelease;

using System.ComponentModel;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Text;

public static partial class webrelease
{
    /// <summary>What a command said and how it ended.</summary>
    internal sealed class Ran
    {
        /// <summary>Its exit code.</summary>
        public int ExitCode { get; init; }

        /// <summary>It ran past its time and was killed.</summary>
        public bool TimedOut { get; init; }

        /// <summary>Its standard output.</summary>
        public byte[] Stdout { get; init; } = [];

        /// <summary>Its standard error.</summary>
        public byte[] Stderr { get; init; } = [];

        /// <summary>Both, as they were written (CombinedOutput).</summary>
        public byte[] Combined { get; init; } = [];

        /// <summary>Go's *exec.ExitError, or null when it ended well: "exit status 1".</summary>
        public string? Err => ExitCode == 0 ? null : "exit status " + ExitCode.ToString(System.Globalization.CultureInfo.InvariantCulture);
    }

    /// <summary>Text a program wrote, as Go's strings.ToValidUTF8(s, "�") has it.</summary>
    internal static string Text(byte[] said) => Encoding.UTF8.GetString(said);

    /// <summary>exec.LookPath: a name with a slash as it is; else the first file of PATH by that name that may be run.
    /// </summary>
    internal static string LookPath(string name)
    {
        if (name.Contains('/', StringComparison.Ordinal))
        {
            return name;
        }
        foreach (string dir in os.Getenv("PATH").Split(':'))
        {
            // Go refuses a program found through the current folder (exec.ErrDot).
            if (dir == "" || !dir.StartsWith('/'))
            {
                continue;
            }
            string path = filepath.Join(dir, name);
            if (!File.Exists(path))
            {
                continue;
            }
            try
            {
                syscall.Access(path, 1);
                return path;
            }
            catch (syscall.Errno)
            {
            }
        }
        throw new GoError($"exec: \"{name}\": executable file not found in $PATH");
    }

    /// <summary>A command as exec.Command makes it: stdin from nothing, the environment env ("NAME=value"; null: this
    /// process's).</summary>
    internal static ProcessStartInfo Command(IReadOnlyList<string> argv, string dir, IEnumerable<string>? env)
    {
        var psi = new ProcessStartInfo(LookPath(argv[0]))
        {
            UseShellExecute = false,
            RedirectStandardInput = true,
            RedirectStandardOutput = true,
            RedirectStandardError = true,
        };
        if (dir != "")
        {
            psi.WorkingDirectory = dir;
        }
        foreach (string a in argv.Skip(1))
        {
            psi.ArgumentList.Add(a);
        }
        if (env is not null)
        {
            psi.Environment.Clear();
            foreach (string kv in env)
            {
                var (name, value, _) = strings.Cut(kv, "=");
                psi.Environment[name] = value;
            }
        }
        return psi;
    }

    /// <summary>Starts a command (stdin closed at once); Go's error when it cannot be.</summary>
    internal static Process Start(ProcessStartInfo psi)
    {
        Process p;
        try
        {
            p = Process.Start(psi)!;
        }
        catch (Win32Exception e)
        {
            throw new GoError($"fork/exec {psi.FileName}: {syscall.Text(e.NativeErrorCode)}", e);
        }
        p.StandardInput.Close();
        return p;
    }

    /// <summary>Runs argv in dir until it ends, or kills it once timeout is past (TimedOut); what it said is read
    /// whole. A start that fails throws Go's error; ct ending kills it and throws.</summary>
    internal static async Task<Ran> Run(IReadOnlyList<string> argv, string dir, IEnumerable<string>? env, TimeSpan timeout, CancellationToken ct)
    {
        using var p = Start(Command(argv, dir, env));
        var stdout = new MemoryStream();
        var stderr = new MemoryStream();
        var combined = new MemoryStream();
        var gate = new Lock();
        async Task copy(Stream from, MemoryStream to)
        {
            byte[] buf = new byte[16 * 1024];
            int n;
            while ((n = await from.ReadAsync(buf).ConfigureAwait(false)) > 0)
            {
                lock (gate)
                {
                    to.Write(buf, 0, n);
                    combined.Write(buf, 0, n);
                }
            }
        }
        var reading = Task.WhenAll(copy(p.StandardOutput.BaseStream, stdout), copy(p.StandardError.BaseStream, stderr));
        using var timer = CancellationTokenSource.CreateLinkedTokenSource(ct);
        timer.CancelAfter(timeout);
        try
        {
            await p.WaitForExitAsync(timer.Token).ConfigureAwait(false);
        }
        catch (OperationCanceledException)
        {
            try
            {
                p.Kill();
            }
            catch (InvalidOperationException)
            {
            }
            ct.ThrowIfCancellationRequested();
            return new Ran { ExitCode = -1, TimedOut = true };
        }
        await reading.ConfigureAwait(false);
        lock (gate)
        {
            return new Ran { ExitCode = p.ExitCode, Stdout = stdout.ToArray(), Stderr = stderr.ToArray(), Combined = combined.ToArray() };
        }
    }

    /// <summary>syscall.Kill: sends sig to the process pid; false when it cannot (it ended).</summary>
    internal static bool Signal(int pid, int sig) => kill(pid, sig) == 0;

    /// <summary>SIGTERM.</summary>
    internal const int SIGTERM = 15;

    /// <summary>os.Rename: from is renamed to to at once, in place of what is there (a link to a folder too, which .NET's
    /// File.Move refuses). Throws syscall.Errno: Go's message without the paths (*os.LinkError's Err).</summary>
    internal static void Rename(string from, string to)
    {
        if (rename(from, to) != 0)
        {
            throw new syscall.Errno(Marshal.GetLastPInvokeError());
        }
    }

    [LibraryImport("libc", EntryPoint = "rename", StringMarshalling = StringMarshalling.Utf8, SetLastError = true)]
    private static partial int rename(string from, string to);

    [LibraryImport("libc", EntryPoint = "kill", SetLastError = true)]
    private static partial int kill(int pid, int sig);
}
