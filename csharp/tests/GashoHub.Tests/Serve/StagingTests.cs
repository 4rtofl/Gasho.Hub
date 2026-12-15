// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/serve/staging_test.go.

namespace Gasho.Hub.Tests.Serve;

using Gasho.Hub.Json;
using Gasho.Hub.Relay;
using Gasho.Hub.Serve;
using Microsoft.AspNetCore.Http;

public sealed class StagingTests
{
    sealed class idleOf(relay.Idle i) : serve.IdleSource
    {
        public Task<relay.Idle> Idle(CancellationToken ct) => Task.FromResult(i);
    }

    static async Task<(int Code, string Kind, string Body)> get(RequestDelegate h, string method, string path)
    {
        var w = await httptest.Serve(h, httptest.NewRequest(method, path));
        return (w.Code, w.Header.ContentType.ToString(), w.Text);
    }

    // GET /staging/idle is there only with GASHO_STAGING=1 (4rtofl/Gasho.Epic#614); without it, a 404, and every other
    // path is answered as before.
    [Fact]
    public async Task TestStagingIdleIsThereOnlyInTheStagingStage()
    {
        RequestDelegate next = c =>
        {
            c.Response.StatusCode = StatusCodes.Status418ImATeapot;
            return Task.CompletedTask;
        };
        var at = new DateTimeOffset(2026, 12, 11, 3, 4, 5, 678, TimeSpan.Zero);

        var on = serve.Staging(true, new idleOf(new relay.Idle { LastUserInputAt = at.ToUnixTimeMilliseconds(), BusySessions = 2 }), next);
        var (code, kind, body) = await get(on, "GET", "/staging/idle");
        var got = json.Unmarshal(body) as Dictionary<string, object?>;
        Assert.True(got is not null && code == 200 && kind == "application/json", $"{code} {kind} {body}");
        Assert.True((string?)got["lastUserInputAt"] == "2026-12-11T03:04:05.678Z" && got["busySessions"] is 2.0, body);
        // No one yet: null.
        (_, _, body) = await get(serve.Staging(true, new idleOf(new relay.Idle()), next), "GET", "/staging/idle");
        Assert.Equal("{\"busySessions\":0,\"lastUserInputAt\":null}\n", body);
        Assert.Equal(StatusCodes.Status405MethodNotAllowed, (await get(on, "POST", "/staging/idle")).Code);
        Assert.Equal(StatusCodes.Status418ImATeapot, (await get(on, "GET", "/staging/other")).Code);

        var off = serve.Staging(false, new idleOf(new relay.Idle { BusySessions = 1 }), next);
        Assert.Equal(StatusCodes.Status404NotFound, (await get(off, "GET", "/staging/idle")).Code);
        Assert.Equal(StatusCodes.Status418ImATeapot, (await get(off, "GET", "/")).Code);
    }
}
