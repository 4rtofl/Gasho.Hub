// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/timers/timers_test.go. The logs are written by hublog's handler (Warn and above), as gasho-hub writes
// them; the runs are given no database (null), as they do not use one.

namespace Gasho.Hub.Tests.Timers;

using System.Diagnostics;
using Gasho.Hub.HubLog;
using Gasho.Hub.Timers;

public sealed class TimersTests
{
    static (slog.Logger, StringWriter) logger()
    {
        var output = new StringWriter();
        return (slog.New(hublog.NewHandler(TextWriter.Synchronized(output))), output);
    }

    static Task sleep(int ms) => Task.Delay(ms, TestContext.Current.CancellationToken);

    [Fact]
    public async Task TestTheFirstRunIsOneIntervalAfterTheStartAndRunsDoNotOverlap()
    {
        var (log, _) = logger();
        int runs = 0, running = 0, overlapped = 0;
        long started = Stopwatch.GetTimestamp();
        long first = 0;
        var r = timers.Start(null!, log, new timers.Timer
        {
            Name = "t",
            Every = TimeSpan.FromMilliseconds(50),
            Run = async (_, _) =>
            {
                if (Interlocked.Increment(ref running) > 1)
                {
                    Volatile.Write(ref overlapped, 1);
                }
                try
                {
                    if (Interlocked.Increment(ref runs) == 1)
                    {
                        Interlocked.Exchange(ref first, Stopwatch.GetElapsedTime(started).Ticks);
                    }
                    await Task.Delay(120);
                }
                finally
                {
                    Interlocked.Decrement(ref running);
                }
            },
        });
        await sleep(400);
        await r.Stop(TestContext.Current.CancellationToken);
        var d = TimeSpan.FromTicks(Interlocked.Read(ref first));
        Assert.True(d >= TimeSpan.FromMilliseconds(50), $"the first run came {d} after the start");
        int n = Volatile.Read(ref runs);
        Assert.True(n is >= 2 and <= 4, $"{n} runs in 400 ms of runs of 120 ms every 50 ms");
        Assert.True(Volatile.Read(ref overlapped) == 0, "runs overlapped");
    }

    [Fact]
    public async Task TestAPanicIsLoggedAsAFailureAndTheTimerGoesOn()
    {
        var (log, output) = logger();
        int runs = 0;
        var r = timers.Start(null!, log, new timers.Timer
        {
            Name = "p",
            Every = TimeSpan.FromMilliseconds(20),
            Run = (_, _) => Interlocked.Increment(ref runs) == 1 ? throw new InvalidOperationException("boom") : Task.CompletedTask,
        });
        await sleep(150);
        await r.Stop(TestContext.Current.CancellationToken);
        Assert.True(Volatile.Read(ref runs) >= 2, $"{runs} runs");
        string logged = output.ToString();
        Assert.True(logged.Contains("timer failed", StringComparison.Ordinal) && logged.Contains("panic: boom", StringComparison.Ordinal), $"log: {logged}");
    }

    [Fact]
    public async Task TestStopWaitsForTheRunInProgressAndStartsNoMore()
    {
        var (log, _) = logger();
        int runs = 0, done = 0;
        var inRun = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var r = timers.Start(null!, log, new timers.Timer
        {
            Name = "w",
            Every = TimeSpan.FromMilliseconds(20),
            Run = async (_, _) =>
            {
                Interlocked.Increment(ref runs);
                inRun.TrySetResult();
                await Task.Delay(100);
                Interlocked.Increment(ref done);
            },
        });
        await inRun.Task.WaitAsync(TestContext.Current.CancellationToken);
        await r.Stop(TestContext.Current.CancellationToken);
        Assert.True(Volatile.Read(ref runs) == Volatile.Read(ref done), $"Stop returned while a run was in progress ({runs} started, {done} done)");
        int n = Volatile.Read(ref runs);
        await sleep(80);
        Assert.True(Volatile.Read(ref runs) == n, "a run started after Stop");
    }

    // The run's token has no cause: that it ended, and that Stop says ErrShutdown and the run is logged as cut short,
    // are what Go's cause is.
    [Fact]
    public async Task TestStopCutsARunThatOutlastsItsTimeWithErrShutdown()
    {
        var (log, output) = logger();
        var inRun = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        bool ended = false;
        var r = timers.Start(null!, log, new timers.Timer
        {
            Name = "slow",
            Every = TimeSpan.FromMilliseconds(10),
            Run = async (_, ct) =>
            {
                inRun.TrySetResult();
                try
                {
                    await Task.Delay(Timeout.Infinite, ct);
                }
                finally
                {
                    Volatile.Write(ref ended, ct.IsCancellationRequested);
                }
            },
        });
        await inRun.Task.WaitAsync(TestContext.Current.CancellationToken);
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(TestContext.Current.CancellationToken);
        deadline.CancelAfter(50);
        long started = Stopwatch.GetTimestamp();
        await Assert.ThrowsAsync<timers.ErrShutdown>(() => r.Stop(deadline.Token));
        var d = Stopwatch.GetElapsedTime(started);
        Assert.True(d <= TimeSpan.FromSeconds(1), $"Stop took {d}");
        Assert.True(Volatile.Read(ref ended), "the run's token did not end");
        Assert.True(output.ToString().Contains("timer cut short", StringComparison.Ordinal), $"log: {output}");
    }

    [Fact]
    public async Task TestWithNothingRunningStopIsAtOnce()
    {
        var (log, _) = logger();
        var r = timers.Start(null!, log, new timers.Timer { Name = "idle", Every = TimeSpan.FromHours(1), Run = (_, _) => Task.CompletedTask });
        long started = Stopwatch.GetTimestamp();
        await r.Stop(TestContext.Current.CancellationToken);
        var d = Stopwatch.GetElapsedTime(started);
        Assert.True(d <= TimeSpan.FromMilliseconds(100), $"Stop took {d}");
    }
}
