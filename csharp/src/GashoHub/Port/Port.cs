// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package port is how gasho-hub takes its port, and tells that another program has it (another Gasho server: the
// version being replaced, still running; or gasho-web, which serves the screen on 7740), as go/internal/port does.
//
// Listening is not enough to tell it: on macOS, gasho-hub listening on 0.0.0.0 opens [::] for IPv4 and IPv6 at once,
// and the system lets it open beside a program that has 0.0.0.0 for IPv4 alone; both would then take connections on the
// port. So, before it listens, gasho-hub asks whether anything answers there (Answered), and takes the port only when
// nothing does. It keeps listening on IPv6 too (Tailscale's IPv6 addresses).

namespace Gasho.Hub.Port;

using System.Net;
using System.Net.Sockets;

public static class port
{
    /// <summary>The error of a port another program listens on: port.ErrInUse, with the address ("port in use:
    /// 0.0.0.0:7742").</summary>
    public class ErrInUse(string address) : GoError("port in use: " + address);

    /// <summary>How long a probe waits for an answer; one on this machine answers (or is refused) at once.</summary>
    static readonly TimeSpan DialTimeout = TimeSpan.FromMilliseconds(500);

    /// <summary>The addresses that tell whether something listens on host's port: the loopback addresses for a host that
    /// is every address (0.0.0.0, ::, "") or a loopback one, else host itself.</summary>
    static string[] Probes(string host) => host switch
    {
        "" or "0.0.0.0" or "::" or "127.0.0.1" or "::1" or "localhost" => ["127.0.0.1", "::1"],
        _ => [host],
    };

    /// <summary>net.JoinHostPort.</summary>
    public static string JoinHostPort(string host, int port) =>
        (host.Contains(':', StringComparison.Ordinal) ? "[" + host + "]" : host) + ":" + port.ToString(System.Globalization.CultureInfo.InvariantCulture);

    /// <summary>Whether a program answers on host's port (a connection is taken there).</summary>
    public static bool Answered(string host, int port)
    {
        foreach (var p in Probes(host))
        {
            try
            {
                using var c = new TcpClient(p.Contains(':', StringComparison.Ordinal) ? AddressFamily.InterNetworkV6 : AddressFamily.InterNetwork);
                using var cts = new CancellationTokenSource(DialTimeout);
                c.ConnectAsync(p, port, cts.Token).AsTask().GetAwaiter().GetResult();
                return true;
            }
            catch (Exception e) when (e is SocketException or OperationCanceledException or ArgumentException)
            {
            }
        }
        return false;
    }

    /// <summary>Takes host:port, unless another program has it (ErrInUse). The socket listens, as Go's
    /// net.Listen("tcp") does: on every address of both families for "" , 0.0.0.0 and ::.</summary>
    public static Socket Listen(string host, int port)
    {
        string address = JoinHostPort(host, port);
        if (Answered(host, port))
        {
            throw new ErrInUse(address);
        }
        var endpoint = Endpoint(host, port);
        var s = new Socket(endpoint.AddressFamily, SocketType.Stream, ProtocolType.Tcp);
        try
        {
            if (endpoint.AddressFamily == AddressFamily.InterNetworkV6)
            {
                s.DualMode = endpoint.Address.Equals(IPAddress.IPv6Any);
            }
            s.Bind(endpoint);
            s.Listen(512);
        }
        catch (SocketException e) when (e.SocketErrorCode == SocketError.AddressAlreadyInUse)
        {
            s.Dispose();
            throw new ErrInUse(address);
        }
        catch
        {
            s.Dispose();
            throw;
        }
        return s;
    }

    /// <summary>The address Go's net.Listen("tcp", host:port) listens on: every address (IPv6 and IPv4) for "", 0.0.0.0
    /// and ::; else host's.</summary>
    static IPEndPoint Endpoint(string host, int port)
    {
        if (host is "" or "0.0.0.0" or "::")
        {
            return Socket.OSSupportsIPv6 ? new IPEndPoint(IPAddress.IPv6Any, port) : new IPEndPoint(IPAddress.Any, port);
        }
        if (IPAddress.TryParse(host, out var ip))
        {
            return new IPEndPoint(ip, port);
        }
        var addresses = Dns.GetHostAddresses(host);
        var chosen = addresses.FirstOrDefault(a => a.AddressFamily == AddressFamily.InterNetwork) ?? addresses.First();
        return new IPEndPoint(chosen, port);
    }

    /// <summary>Whether another program has host:port: it answers there, or the port cannot be listened on.</summary>
    public static bool InUse(string host, int port)
    {
        try
        {
            Listen(host, port).Dispose();
            return false;
        }
        catch (ErrInUse)
        {
            return true;
        }
        catch (SocketException)
        {
            return false;
        }
    }
}
