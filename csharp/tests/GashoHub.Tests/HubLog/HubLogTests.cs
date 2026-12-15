// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/hublog/hublog_test.go.

namespace Gasho.Hub.Tests.HubLog;

using Gasho.Hub.HubLog;

public sealed class HubLogTests
{
    [Fact]
    public void TestTheHandlerWritesOnlyWhatGoesWrongInGashoHubsForm()
    {
        var output = new StringWriter();
        var log = slog.New(hublog.NewHandler(output)).With("timer", "prune");
        log.Info("timer ran");
        log.Warn("timer cut short", "error", errors.New("shutting down"));
        log.Error("timer failed", "error", errors.New("disk full"));
        string want = "[gasho-hub] timer cut short timer=prune error=shutting down\n" +
            "[gasho-hub] timer failed timer=prune error=disk full\n";
        Assert.Equal(want, output.ToString());
    }
}
