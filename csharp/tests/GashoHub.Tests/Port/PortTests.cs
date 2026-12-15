// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/port/port_test.go.

namespace Gasho.Hub.Tests.Port;

using System.Net;
using System.Net.Sockets;
using Gasho.Hub.Port;

public sealed class PortTests
{
    [Fact]
    public void TestAPortAnotherProgramHasIsNotTaken()
    {
        // Another program on 0.0.0.0, IPv4 alone: macOS lets [::] open beside it, which Listen must not.
        var other = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp);
        other.Bind(new IPEndPoint(IPAddress.Any, 0));
        other.Listen();
        int p = ((IPEndPoint)other.LocalEndPoint!).Port;
        try
        {
            foreach (var host in (string[])["0.0.0.0", "", "127.0.0.1"])
            {
                Assert.True(port.Answered(host, p) && port.InUse(host, p), $"\"{host}\": not in use");
                Assert.Throws<port.ErrInUse>(() => port.Listen(host, p));
            }
        }
        finally
        {
            other.Dispose();
        }
        using var l = port.Listen("0.0.0.0", p);
        Assert.True(port.InUse("127.0.0.1", p), "the port it has is not in use");
    }
}
