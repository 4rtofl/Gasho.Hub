// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/hubself/hubself_test.go.

namespace Gasho.Hub.Tests.HubSelf;

using Gasho.Hub.HubSelf;
using Microsoft.AspNetCore.Http;

public sealed class HubSelfTests
{
    [Fact]
    public void TestTheMarkIsRandomAndAskedWithOnly()
    {
        Assert.True(hubself.Mark().Length == 64 && hubself.Mark() != "", hubself.Mark());
        var r = new DefaultHttpContext().Request;
        r.Method = "GET";
        r.Path = hubself.HealthPath;
        Assert.False(hubself.Asks(r), "asked with no mark");
        r.Headers[hubself.Header] = hubself.Mark();
        Assert.True(hubself.Asks(r), "not asked with the mark");
        r.Headers[hubself.Header] = hubself.Mark() + "0";
        Assert.False(hubself.Asks(r), "asked with another mark");
    }
}
