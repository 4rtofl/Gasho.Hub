// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What package websocket does as coder/websocket does it, where .NET's WebSocket does otherwise (4rtofl/Gasho.Hub#217):
// the handshake, a close frame without a code, and text that is not UTF-8. A peer here writes and reads the frames as
// bytes, as a browser or gasho-daemon may send them.

namespace Gasho.Hub.Tests.WebSocket;

using System.Net.Sockets;
using System.Text;
using System.Threading.Channels;
using Gasho.Hub.WebSocket;

public sealed class WebSocketTests
{
    static CancellationToken ct => TestContext.Current.CancellationToken;

    /// <summary>A server that accepts a WebSocket on any path, and runs serve on each connection.</summary>
    static Task<TestServer> server(Func<websocket.Conn, Task> serve) => TestServer.Start(async context =>
    {
        if (await websocket.Verify(context) is not null)
        {
            return;
        }
        if (await websocket.Accept(context) is not { } conn)
        {
            return;
        }
        try
        {
            await serve(conn);
        }
        finally
        {
            conn.CloseNow();
        }
    });

    /// <summary>A server whose connections tell each message they read, and how reading ended.</summary>
    static async Task<(TestServer S, Channel<(websocket.MessageType Type, byte[] Data)> Read, TaskCompletionSource<Exception> Ended)> reading()
    {
        var read = Channel.CreateUnbounded<(websocket.MessageType, byte[])>();
        var ended = new TaskCompletionSource<Exception>(TaskCreationOptions.RunContinuationsAsynchronously);
        var s = await server(async conn =>
        {
            conn.SetReadLimit(1 << 20);
            try
            {
                while (true)
                {
                    read.Writer.TryWrite(await conn.Read(CancellationToken.None));
                }
            }
            catch (Exception e)
            {
                ended.TrySetResult(e);
            }
        });
        return (s, read, ended);
    }

    // The handshake is coder/websocket's: 101 with Upgrade, Connection and Sec-WebSocket-Accept, and no subprotocol or
    // extension, whatever the peer offers.
    [Fact]
    public async Task TestTheHandshakeIsCoderWebsockets()
    {
        await using var s = await server(conn => conn.Read(CancellationToken.None));
        using var p = await rawPeer.dial(s, "Sec-WebSocket-Protocol: chat\r\nSec-WebSocket-Extensions: permessage-deflate\r\n");
        var head = p.Response.Split("\r\n");
        Assert.Equal("HTTP/1.1 101 Switching Protocols", head[0]);
        var headers = head.Skip(1).Where(l => l != "").Select(l => l.Split(": ", 2)).ToDictionary(kv => kv[0].ToLowerInvariant(), kv => kv[1]);
        Assert.Equal("websocket", headers["upgrade"]);
        Assert.Equal("Upgrade", headers["connection"]);
        // RFC 6455's own example (1.3).
        Assert.Equal("s3pPLMBiTxaQ9kYGzzhZRbK+xOo=", headers["sec-websocket-accept"]);
        Assert.Equal("s3pPLMBiTxaQ9kYGzzhZRbK+xOo=", websocket.SecWebSocketAccept("dGhlIHNhbXBsZSBub25jZQ=="));
        Assert.False(headers.ContainsKey("sec-websocket-protocol"), p.Response);
        Assert.False(headers.ContainsKey("sec-websocket-extensions"), p.Response);
    }

    // A close frame without a code is read as 1005 (StatusNoStatusRcvd), as coder/websocket reads it, and answered with a
    // close frame without a code: .NET's WebSocket reads it as 1000, and writes 1005 in the close frame it answers with,
    // which a peer takes for a protocol error.
    [Fact]
    public async Task TestACloseWithoutACodeIsReadAs1005AndAnsweredWithoutOne()
    {
        var (s, _, ended) = await reading();
        await using var _s = s;
        using var p = await rawPeer.dial(s);
        await p.send(0x8, []);
        var (head, payload) = await p.next();
        Assert.Equal(0x88, head);
        Assert.Empty(payload);
        var e = await ended.Task.WaitAsync(TimeSpan.FromSeconds(5), ct);
        Assert.Equal(websocket.StatusNoStatusRcvd, websocket.CloseStatus(e));
        Assert.Equal("failed to get reader: received close frame: status = StatusNoStatusRcvd and reason = \"\"", e.Message);
    }

    // A close frame with a code is read with it, and answered with the same code and reason.
    [Fact]
    public async Task TestACloseWithACodeIsAnsweredWithIt()
    {
        var (s, _, ended) = await reading();
        await using var _s = s;
        using var p = await rawPeer.dial(s);
        byte[] close = [0x03, 0xE8, .. "bye"u8];
        await p.send(0x8, close);
        var (head, payload) = await p.next();
        Assert.Equal(0x88, head);
        Assert.Equal(close, payload);
        var e = await ended.Task.WaitAsync(TimeSpan.FromSeconds(5), ct);
        Assert.Equal(websocket.StatusNormalClosure, websocket.CloseStatus(e));
        Assert.Equal("bye", ((websocket.CloseError)e).Reason);
    }

    // Each message is read with its type and its bytes as they came: text that is not UTF-8 too, which .NET's WebSocket
    // would close the connection for (coder/websocket leaves it to the reader: the relay closes it with 1007). A message
    // in frames is read whole, of the type of its first, with the pings among them answered.
    [Fact]
    public async Task TestMessagesAreReadWithTheirTypeAsTheyCame()
    {
        var (s, read, ended) = await reading();
        await using var _s = s;
        using var p = await rawPeer.dial(s);
        async Task<(websocket.MessageType, string)> next()
        {
            var (type, data) = await read.Reader.ReadAsync(ct).AsTask().WaitAsync(TimeSpan.FromSeconds(5), ct);
            return (type, Convert.ToHexString(data));
        }

        await p.send(0x1, [0xFF, 0x61]);
        Assert.Equal((websocket.MessageText, "FF61"), await next());
        await p.send(0x2, [0x01, 0x02]);
        Assert.Equal((websocket.MessageBinary, "0102"), await next());
        await p.send(0x1, "héllo"u8.ToArray());
        Assert.Equal((websocket.MessageText, Convert.ToHexString("héllo"u8)), await next());
        await p.send(0x1, []);
        Assert.Equal((websocket.MessageText, ""), await next());

        await p.send(0x1, "ab"u8.ToArray(), fin: false);
        await p.send(0x9, "ping"u8.ToArray());
        await p.send(0x0, [0xC3], fin: false);
        await p.send(0x0, [0xA9]);
        var (head, payload) = await p.next();
        Assert.Equal(0x8A, head);
        Assert.Equal("ping"u8.ToArray(), payload);
        Assert.Equal((websocket.MessageText, Convert.ToHexString("abé"u8)), await next());
        await p.send(0x2, [0x03], fin: false);
        await p.send(0x0, [0x04]);
        Assert.Equal((websocket.MessageBinary, "0304"), await next());

        // A message of more than 125 bytes has a longer header.
        var big = new byte[70_000];
        new Random(7).NextBytes(big);
        await p.send(0x1, big);
        Assert.Equal((websocket.MessageText, Convert.ToHexString(big)), await next());
        await p.send(0x2, big[..300]);
        Assert.Equal((websocket.MessageBinary, Convert.ToHexString(big[..300])), await next());

        await p.send(0x8, [0x03, 0xE8]);
        Assert.Equal(0x88, (await p.next()).Head);
        Assert.Equal(websocket.StatusNormalClosure, websocket.CloseStatus(await ended.Task.WaitAsync(TimeSpan.FromSeconds(5), ct)));
    }
}

/// <summary>A WebSocket peer that writes its frames as bytes (masked, as a client's are) and reads the server's.</summary>
sealed class rawPeer : IDisposable
{
    readonly TcpClient tcp;
    readonly NetworkStream stream;

    rawPeer(TcpClient tcp)
    {
        this.tcp = tcp;
        stream = tcp.GetStream();
    }

    /// <summary>The head of the server's answer to the handshake, up to the empty line.</summary>
    internal string Response { get; private set; } = "";

    static CancellationToken ct => TestContext.Current.CancellationToken;

    /// <summary>Opens a WebSocket to s with RFC 6455's example key, and the headers given ("Name: value\r\n" each).
    /// </summary>
    internal static async Task<rawPeer> dial(TestServer s, string headers = "")
    {
        var url = new Uri(s.URL);
        var tcp = new TcpClient();
        await tcp.ConnectAsync(url.Host, url.Port, ct);
        var p = new rawPeer(tcp);
        string request = $"GET /ws HTTP/1.1\r\nHost: {url.Authority}\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
            $"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n{headers}\r\n";
        await p.stream.WriteAsync(Encoding.ASCII.GetBytes(request), ct);
        var head = new List<byte>();
        var one = new byte[1];
        while (head.Count < 4 || !head[^4..].SequenceEqual("\r\n\r\n"u8.ToArray()))
        {
            await p.stream.ReadExactlyAsync(one, ct);
            head.Add(one[0]);
        }
        p.Response = Encoding.ASCII.GetString([.. head]);
        return p;
    }

    /// <summary>Writes a frame of the opcode, masked.</summary>
    internal async Task send(int opcode, byte[] payload, bool fin = true)
    {
        var frame = new List<byte> { (byte)((fin ? 0x80 : 0) | opcode) };
        if (payload.Length < 126)
        {
            frame.Add((byte)(0x80 | payload.Length));
        }
        else if (payload.Length <= ushort.MaxValue)
        {
            frame.AddRange([0x80 | 126, (byte)(payload.Length >> 8), (byte)payload.Length]);
        }
        else
        {
            frame.Add(0x80 | 127);
            for (int shift = 56; shift >= 0; shift -= 8)
            {
                frame.Add((byte)((long)payload.Length >> shift));
            }
        }
        byte[] mask = [0x37, 0xFA, 0x21, 0x3D];
        frame.AddRange(mask);
        for (int i = 0; i < payload.Length; i++)
        {
            frame.Add((byte)(payload[i] ^ mask[i % 4]));
        }
        await stream.WriteAsync(frame.ToArray(), ct);
    }

    /// <summary>The server's next frame: its first byte (FIN and opcode), and its payload (a server's is not masked).
    /// </summary>
    internal async Task<(int Head, byte[] Payload)> next()
    {
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(ct);
        cts.CancelAfter(TimeSpan.FromSeconds(5));
        var h = new byte[2];
        await stream.ReadExactlyAsync(h, cts.Token);
        Assert.Equal(0, h[1] & 0x80);
        long length = h[1] & 0x7F;
        if (length >= 126)
        {
            var ext = new byte[length == 126 ? 2 : 8];
            await stream.ReadExactlyAsync(ext, cts.Token);
            length = 0;
            foreach (byte b in ext)
            {
                length = (length << 8) | b;
            }
        }
        var payload = new byte[length];
        await stream.ReadExactlyAsync(payload, cts.Token);
        return (h[0], payload);
    }

    public void Dispose() => tcp.Dispose();
}
