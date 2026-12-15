// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package hublog writes gasho-hub's log: a line each on standard error, as the Go gasho-hub writes it
// (go/internal/hublog). The service (systemd, launchd) adds the time. Go's Logf(format, args...) is Log($"...") here,
// each value written as Go's %v writes it (fmt.V).

namespace Gasho.Hub.HubLog;

using System.Text;

public static class hublog
{
    static readonly Lock OutLock = new();
    static TextWriter output = Console.Error;

    /// <summary>Writes a line of the log.</summary>
    public static void Log(string line)
    {
        lock (OutLock)
        {
            output.Write("[gasho-hub] " + line + "\n");
            output.Flush();
        }
    }

    /// <summary>Writes the lines of Log to w instead of standard error, until restore is called (the result is
    /// disposed): a test reads what gasho-hub logged.</summary>
    public static IDisposable WriteTo(TextWriter w)
    {
        lock (OutLock)
        {
            var before = output;
            output = w;
            return new Restore(() =>
            {
                lock (OutLock)
                {
                    output = before;
                }
            });
        }
    }

    sealed class Restore(Action restore) : IDisposable
    {
        public void Dispose() => restore();
    }

    /// <summary>A logger for code that takes one (package timers), writing to standard error.</summary>
    public static slog.Logger Slog() => slog.New(NewHandler(Console.Error));

    /// <summary>Writes to w what goes wrong (warnings and errors), a line each, in gasho-hub's own form: the message, then
    /// its attributes as key=value. What only says that all went well (info, debug) is not written.</summary>
    public static slog.Handler NewHandler(TextWriter w) => new handler(w);

    sealed class handler(TextWriter w) : slog.Handler
    {
        readonly Lock mu = new();

        public bool Enabled(slog.Level level) => level >= slog.Level.Warn;

        public void Handle(slog.Level level, string message, IReadOnlyList<KeyValuePair<string, object?>> attrs)
        {
            var b = new StringBuilder("[gasho-hub] ");
            b.Append(message);
            foreach (var (k, v) in attrs)
            {
                b.Append(' ').Append(k).Append('=').Append(fmt.V(v));
            }
            b.Append('\n');
            lock (mu)
            {
                w.Write(b.ToString());
                w.Flush();
            }
        }
    }
}
