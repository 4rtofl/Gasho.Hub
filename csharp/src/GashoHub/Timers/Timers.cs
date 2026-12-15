// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package timers runs gasho-hub's timers outside Laravel Go: Laravel Go's own Ticks start only inside App.Serve
// (startTicks is not exported, ticks.go:170), and gasho-hub serves the application behind its own http.Server. This
// package does not depend on Laravel Go.
//
// Each timer runs as the TypeScript gasho-hub's setInterval does: first one interval after the start, then every
// interval. A timer's runs never overlap: while one runs, the ticks it misses are dropped (time.Ticker).
//
// go/internal/timers/timers.go. A run's context is a CancellationToken, which has no cause: Running says ErrShutdown
// itself (Stop throws it, and the run is logged as cut short). A GoError a run throws is the error it returns; any
// other exception is what Go's runs panic with ("panic: " and its message), but OperationCanceledException, which is
// ctx.Err() ("context canceled" when the run's own token ended).

namespace Gasho.Hub.Timers;

using System.Diagnostics;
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
        internal readonly CancellationTokenSource stop = new();
        internal readonly CancellationTokenSource cut = new();
        internal readonly List<Task> running = [];

        /// <summary>Whether the runs were cut with ErrShutdown (Go's context.Cause of the runs).</summary>
        internal volatile bool shutdown;

        /// <summary>Starts no more runs and waits for the runs in progress until ct ends. Then it ends their ct with
        /// ErrShutdown, waits for them to return, and says so (throws).</summary>
        public async Task Stop(CancellationToken ct)
        {
            stop.Cancel();
            var done = Task.WhenAll(running);
            if (await Task.WhenAny(done, Task.Delay(Timeout.Infinite, ct)).ConfigureAwait(false) == done)
            {
                cut.Cancel();
                return;
            }
            shutdown = true;
            cut.Cancel();
            await done.ConfigureAwait(false);
            throw new ErrShutdown();
        }
    }

    /// <summary>Runs each timer until Stop. ctx is the database of every run (the application's).</summary>
    public static Running Start(db.DB ctx, slog.Logger logger, params Timer[] timers)
    {
        var r = new Running();
        foreach (var t in timers)
        {
            r.running.Add(Task.Run(async () =>
            {
                using var ticker = new PeriodicTimer(t.Every);
                while (true)
                {
                    try
                    {
                        await ticker.WaitForNextTickAsync(r.stop.Token).ConfigureAwait(false);
                    }
                    catch (OperationCanceledException)
                    {
                        return;
                    }
                    // A tick and Stop at once: Stop wins.
                    if (r.stop.IsCancellationRequested)
                    {
                        return;
                    }
                    await once(ctx, r, logger, t).ConfigureAwait(false);
                }
            }));
        }
        return r;
    }

    /// <summary>Runs a timer one time, and logs how it ended. A panic is logged as a failure, and the timer goes on.
    /// </summary>
    static async Task once(db.DB ctx, Running r, slog.Logger logger, Timer t)
    {
        long started = Stopwatch.GetTimestamp();
        logger.Info("timer started", "timer", t.Name);
        GoError? err = null;
        try
        {
            await t.Run(ctx, r.cut.Token).ConfigureAwait(false);
        }
        catch (GoError e)
        {
            err = e;
        }
        catch (OperationCanceledException e)
        {
            err = new GoError(r.cut.IsCancellationRequested ? "context canceled" : e.Message);
        }
        catch (Exception e)
        {
            err = new GoError("panic: " + e.Message);
        }
        if (err is null)
        {
            logger.Info("timer ran", "timer", t.Name, "took", Stopwatch.GetElapsedTime(started));
        }
        else if (r.shutdown)
        {
            logger.Warn("timer cut short", "timer", t.Name, "error", err);
        }
        else
        {
            logger.Error("timer failed", "timer", t.Name, "error", err);
        }
    }
}
