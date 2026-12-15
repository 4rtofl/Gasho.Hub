// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/origins/origins_test.go.

namespace Gasho.Hub.Tests.Origins;

using Gasho.Hub.Origins;

public sealed class OriginsTests
{
    [Fact]
    public void TestWhichPagesAreAllowed()
    {
        var p = new origins.Policy { WebPort = 7740, Extra = ["https://gasho.example:8443"] };
        foreach (var (origin, host, want) in new (string Origin, string Host, origins.Answer Want)[]
        {
            // gasho-hub's own, as before (the scheme is not looked at, as the TypeScript gasho-hub did not).
            ("http://192.168.1.5:7742", "192.168.1.5:7742", origins.Same),
            ("https://gasho.ts.net", "gasho.ts.net", origins.Same),
            ("http://Gasho.Local:7742", "gasho.local:7742", origins.Same),
            // gasho-web: the same host name, on its port.
            ("http://192.168.1.5:7740", "192.168.1.5:7742", origins.Allowed),
            ("https://192.168.1.5:7740", "192.168.1.5:7742", origins.Allowed),
            ("http://localhost:7740", "localhost:7742", origins.Allowed),
            ("http://[::1]:7740", "[::1]:7742", origins.Allowed),
            ("http://GASHO.local:7740", "gasho.local:7742", origins.Allowed),
            // gasho-web's port of another host name, another port, another scheme.
            ("http://localhost:7740", "127.0.0.1:7742", origins.Refused),
            ("http://192.168.1.5:8080", "192.168.1.5:7742", origins.Refused),
            ("http://192.168.1.5", "192.168.1.5:7742", origins.Refused),
            ("ftp://192.168.1.5:7740", "192.168.1.5:7742", origins.Refused),
            ("http://evil.example:7740", "192.168.1.5:7742", origins.Refused),
            // The one added.
            ("https://gasho.example:8443", "192.168.1.5:7742", origins.Allowed),
            ("https://GASHO.example:8443", "192.168.1.5:7742", origins.Allowed),
            ("http://gasho.example:8443", "192.168.1.5:7742", origins.Refused),
            // Not origins.
            ("null", "192.168.1.5:7742", origins.Refused),
            ("", "192.168.1.5:7742", origins.Refused),
        })
        {
            Assert.True(p.Check(origin, host) == want, $"{origin} to {host}: {p.Check(origin, host)}, want {want}");
        }
        // gasho-web on 80 or 443: the scheme's own port.
        Assert.Equal(origins.Allowed, new origins.Policy { WebPort = 443 }.Check("https://gasho.example", "gasho.example:7742"));
        // The zero value: gasho-hub's own only.
        Assert.True(new origins.Policy().Check("http://localhost:7740", "localhost:7742") == origins.Refused &&
            new origins.Policy().Check("http://localhost:7742", "localhost:7742") == origins.Same, "zero value");
    }

    [Fact]
    public void TestTheOriginsAddedAreReadAsABrowserSendsThem()
    {
        var got = origins.Parse(" https://Gasho.Example:8443 ,, http://a.example:80,https://b.example:443 ");
        Assert.Equal(["https://gasho.example:8443", "http://a.example", "https://b.example"], got);
        foreach (var bad in (string[])["gasho.example", "https://gasho.example/", "https://u@gasho.example", "https://gasho.example?x"])
        {
            Assert.ThrowsAny<GoError>(() => origins.Parse(bad));
        }
        Assert.Null(origins.Parse(""));
        Assert.ThrowsAny<GoError>(() => origins.ParsePort("x"));
        Assert.Equal(7740, origins.ParsePort("7740"));
    }
}
