// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package timers runs gasho-hub's timers outside Laravel Go: Laravel Go's own Ticks start only inside App.Serve
// (startTicks is not exported, ticks.go:170), and gasho-hub serves the application behind its own http.Server. This
// package does not depend on Laravel Go.
//
// Each timer runs as the TypeScript gasho-hub's setInterval does: first one interval after the start, then every
// interval. A timer's runs never overlap: while one runs, the ticks it misses are dropped (time.Ticker).

namespace Gasho.Hub.Timers;

using Gasho.Hub.Db;

public static partial class timers
{
    /// <summary>The cause of a run's end when the server stopped before the run finished.</summary>
    public class ErrShutdown() : GoError("timers: the server stopped before the run finished");

    /// <summary>One repeating piece of work.</summary>
    public record struct Timer
    {
        /// <summary>What the logs call it.</summary>
        public string Name { get; set; }

        /// <summary>How often it runs.</summary>
        public TimeSpan Every { get; set; }

        /// <summary>Does the work, on the database ctx. ct ends (with ErrShutdown as its cause) when the shutdown's time
        /// is up.</summary>
        public Func<db.DB, CancellationToken, Task> Run { get; set; }
    }

    /// <summary>The timers once started.</summary>
    public sealed class Running
    {
        /// <summary>Starts no more runs and waits for the runs in progress until ct ends. Then it ends their ct with
        /// ErrShutdown, waits for them to return, and says so (throws).</summary>
        public Task Stop(CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");
    }

    /// <summary>Runs each timer until Stop. ctx is the database of every run (the application's).</summary>
    public static Running Start(db.DB ctx, slog.Logger logger, params Timer[] timers) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");
}
