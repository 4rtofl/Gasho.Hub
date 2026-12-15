// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package websocket is what the Go gasho-hub has of github.com/coder/websocket (v1.8.15): a connection that reads and
// writes whole messages, with a read limit, the close handshake, and the checks of a request to open one, on ASP.NET
// Core's WebSockets. Its ways are coder/websocket's: a message over the read limit closes the connection with 1009
// ("read limited at N bytes"); a write whose ctx ends closes it; a close frame from the peer is answered and read as a
// CloseError; pings are answered as messages are read; no compression, no UTF-8 check of text messages.

namespace Gasho.Hub.WebSocket;

using System.Net.WebSockets;
using Microsoft.AspNetCore.Http;

public static class websocket
{
    /// <summary>The type of a message.</summary>
    public enum MessageType
    {
        MessageText = 1,
        MessageBinary = 2,
    }

    // Go's names: websocket.MessageText, websocket.MessageBinary.
    public const MessageType MessageText = MessageType.MessageText;
    public const MessageType MessageBinary = MessageType.MessageBinary;

    /// <summary>A close code (RFC 6455, 7.4.1), and the application's own (4000 and above).</summary>
    public enum StatusCode
    {
        StatusNormalClosure = 1000,
        StatusGoingAway = 1001,
        StatusProtocolError = 1002,
        StatusUnsupportedData = 1003,
        StatusNoStatusRcvd = 1005,
        StatusAbnormalClosure = 1006,
        StatusInvalidFramePayloadData = 1007,
        StatusPolicyViolation = 1008,
        StatusMessageTooBig = 1009,
        StatusMandatoryExtension = 1010,
        StatusInternalError = 1011,
        StatusServiceRestart = 1012,
        StatusTryAgainLater = 1013,
        StatusBadGateway = 1014,
    }

    public const StatusCode StatusNormalClosure = StatusCode.StatusNormalClosure;
    public const StatusCode StatusGoingAway = StatusCode.StatusGoingAway;
    public const StatusCode StatusPolicyViolation = StatusCode.StatusPolicyViolation;
    public const StatusCode StatusMessageTooBig = StatusCode.StatusMessageTooBig;
    public const StatusCode StatusInternalError = StatusCode.StatusInternalError;
    public const StatusCode StatusTryAgainLater = StatusCode.StatusTryAgainLater;

    /// <summary>The read limit of a connection that sets none.</summary>
    const long DefaultReadLimit = 32768;

    /// <summary>How long Close waits to write its close frame, then for the peer's.</summary>
    static readonly TimeSpan CloseWait = TimeSpan.FromSeconds(5);

    /// <summary>websocket.ErrMessageTooBig.</summary>
    public const string ErrMessageTooBig = "websocket: message too big";

    /// <summary>The close frame the peer sent, as Read returns it: websocket.CloseError.</summary>
    public class CloseError(StatusCode code, string reason)
        : GoError($"failed to get reader: received close frame: status = {Name(code)} and reason = \"{reason}\"")
    {
        public StatusCode Code { get; } = code;

        public string Reason { get; } = reason;
    }

    /// <summary>websocket.CloseStatus: the code of the close frame the peer sent, or -1 when err is not one.</summary>
    public static StatusCode CloseStatus(Exception? err) => errors.As<CloseError>(err)?.Code ?? (StatusCode)(-1);

    /// <summary>A code's name as Go's %v writes it (StatusCode's String).</summary>
    public static string Name(StatusCode code) => Enum.IsDefined(code) ? code.ToString() : $"StatusCode({(int)code})";

    /// <summary>Checks a request to open a WebSocket as coder/websocket's Accept does, and answers one that is not
    /// (http.Error, with its status and message): null when it may be accepted, else the error it was answered with.
    /// </summary>
    public static async Task<string?> Verify(HttpContext context)
    {
        var r = context.Request;
        var w = context.Response;
        int code;
        string message;
        if (r.Protocol is not ("HTTP/1.1" or "HTTP/2" or "HTTP/2.0" or "HTTP/3" or "HTTP/3.0"))
        {
            (code, message) = (426, $"WebSocket protocol violation: handshake request must be at least HTTP/1.1: \"{r.Protocol}\"");
        }
        else if (!HasToken(r.Headers.Connection, "Upgrade"))
        {
            w.Headers.Connection = "Upgrade";
            w.Headers.Upgrade = "websocket";
            (code, message) = (426, $"WebSocket protocol violation: Connection header \"{First(r.Headers.Connection)}\" does not contain Upgrade");
        }
        else if (!HasToken(r.Headers.Upgrade, "websocket"))
        {
            w.Headers.Connection = "Upgrade";
            w.Headers.Upgrade = "websocket";
            (code, message) = (426, $"WebSocket protocol violation: Upgrade header \"{First(r.Headers.Upgrade)}\" does not contain websocket");
        }
        else if (r.Method != "GET")
        {
            (code, message) = (405, $"WebSocket protocol violation: handshake request method is not GET but \"{r.Method}\"");
        }
        else if (First(r.Headers.SecWebSocketVersion) != "13")
        {
            w.Headers.SecWebSocketVersion = "13";
            (code, message) = (400, $"unsupported WebSocket protocol version (only 13 is supported): \"{First(r.Headers.SecWebSocketVersion)}\"");
        }
        else if (r.Headers.SecWebSocketKey.Count == 0)
        {
            (code, message) = (400, "WebSocket protocol violation: missing Sec-WebSocket-Key");
        }
        else if (r.Headers.SecWebSocketKey.Count > 1)
        {
            (code, message) = (400, "WebSocket protocol violation: multiple Sec-WebSocket-Key headers");
        }
        else
        {
            string key = strings.TrimSpace(r.Headers.SecWebSocketKey[0] ?? "");
            byte[] decoded = new byte[24];
            if (Convert.TryFromBase64String(key, decoded, out int n) && n == 16)
            {
                return null;
            }
            (code, message) = (400, $"WebSocket protocol violation: invalid Sec-WebSocket-Key \"{key}\", must be a 16 byte base64 encoded string");
        }
        await http.Error(context, message, code);
        return message;
    }

    static string First(Microsoft.Extensions.Primitives.StringValues v) => v.Count > 0 ? v[0] ?? "" : "";

    static bool HasToken(Microsoft.Extensions.Primitives.StringValues values, string token)
    {
        foreach (var v in values)
        {
            foreach (var part in (v ?? "").Split(','))
            {
                if (string.Equals(part.Trim(), token, StringComparison.OrdinalIgnoreCase))
                {
                    return true;
                }
            }
        }
        return false;
    }

    /// <summary>Accepts a request checked by Verify: the connection, without compression or keep-alive pings.</summary>
    public static async Task<Conn> Accept(HttpContext context) => await Accept(context, TimeSpan.Zero);

    /// <summary>Accept, the connection pinged every keepAlive, and cut when it does not answer within keepAlive (no
    /// pings for zero): what the Go gasho-hub does with Conn.Ping, which .NET's WebSocket does not have.</summary>
    public static async Task<Conn> Accept(HttpContext context, TimeSpan keepAlive)
    {
        var socket = await context.WebSockets.AcceptWebSocketAsync(new WebSocketAcceptContext
        {
            KeepAliveInterval = keepAlive,
            KeepAliveTimeout = keepAlive > TimeSpan.Zero ? keepAlive : Timeout.InfiniteTimeSpan,
            DangerousEnableCompression = false,
        });
        return new Conn(socket);
    }

    /// <summary>A WebSocket connection: websocket.Conn. Read is for one reader at a time; Write may be called from any.
    /// </summary>
    public sealed class Conn
    {
        readonly System.Net.WebSockets.WebSocket socket;
        readonly SemaphoreSlim writing = new(1, 1);
        long readLimit = DefaultReadLimit;
        int closing;

        public Conn(System.Net.WebSockets.WebSocket socket) => this.socket = socket;

        /// <summary>The largest message Read takes; a larger one closes the connection with 1009.</summary>
        public void SetReadLimit(long n) => readLimit = n;

        /// <summary>The next message, whole. A close frame from the peer is answered and thrown as a CloseError; a
        /// message over the read limit closes the connection (1009) and throws.</summary>
        public async Task<(MessageType Type, byte[] Data)> Read(CancellationToken ct)
        {
            byte[] buffer = new byte[Math.Min(4096, readLimit + 1)];
            int n = 0;
            MessageType type = MessageText;
            while (true)
            {
                if (n == buffer.Length)
                {
                    Array.Resize(ref buffer, (int)Math.Min((long)buffer.Length * 2, readLimit + 1));
                }
                ValueWebSocketReceiveResult r;
                try
                {
                    r = await socket.ReceiveAsync(buffer.AsMemory(n), ct);
                }
                catch (Exception e) when (e is WebSocketException or OperationCanceledException or IOException)
                {
                    CloseNow();
                    throw new GoError("failed to get reader: " + e.Message, e);
                }
                if (r.MessageType == WebSocketMessageType.Close)
                {
                    var status = (StatusCode)(int)(socket.CloseStatus ?? (WebSocketCloseStatus)1005);
                    string reason = socket.CloseStatusDescription ?? "";
                    await Answer(status, reason);
                    throw new CloseError(status, reason);
                }
                type = r.MessageType == WebSocketMessageType.Binary ? MessageBinary : MessageText;
                n += r.Count;
                if (n > readLimit)
                {
                    string why = $"read limited at {readLimit + 1} bytes";
                    await CloseWith(StatusMessageTooBig, why);
                    throw new GoError($"{ErrMessageTooBig}: {why}");
                }
                if (r.EndOfMessage)
                {
                    return (type, n == buffer.Length ? buffer : buffer.AsSpan(0, n).ToArray());
                }
            }
        }

        /// <summary>Writes a message. When ct ends before it is written, the connection is closed, as coder/websocket
        /// closes it.</summary>
        public async Task Write(MessageType type, ReadOnlyMemory<byte> data, CancellationToken ct)
        {
            try
            {
                await writing.WaitAsync(ct);
            }
            catch (OperationCanceledException e)
            {
                CloseNow();
                throw new GoError("failed to write msg: " + e.Message, e);
            }
            try
            {
                await socket.SendAsync(data, type == MessageBinary ? WebSocketMessageType.Binary : WebSocketMessageType.Text, true, ct);
            }
            catch (Exception e) when (e is WebSocketException or OperationCanceledException or IOException or ObjectDisposedException)
            {
                CloseNow();
                throw new GoError("failed to write msg: " + e.Message, e);
            }
            finally
            {
                writing.Release();
            }
        }

        /// <summary>The close handshake: writes a close frame, waits for the peer's, then closes the connection.</summary>
        public async Task Close(StatusCode code, string reason)
        {
            if (Interlocked.Exchange(ref closing, 1) == 1)
            {
                return;
            }
            try
            {
                using var cts = new CancellationTokenSource(CloseWait * 2);
                await socket.CloseAsync((WebSocketCloseStatus)(int)code, reason, cts.Token);
            }
            catch (Exception e) when (e is WebSocketException or OperationCanceledException or IOException or ObjectDisposedException)
            {
            }
            finally
            {
                socket.Dispose();
            }
        }

        /// <summary>Closes the connection without the close handshake. What was written before it (a close frame) is still
        /// sent: the connection ends as a TCP connection is closed, not reset.</summary>
        public void CloseNow()
        {
            Interlocked.Exchange(ref closing, 1);
            socket.Dispose();
        }

        /// <summary>Answers the peer's close frame with the same code.</summary>
        async Task Answer(StatusCode code, string reason)
        {
            if (Interlocked.Exchange(ref closing, 1) == 1)
            {
                return;
            }
            try
            {
                using var cts = new CancellationTokenSource(CloseWait);
                var status = code == (StatusCode)1005 ? WebSocketCloseStatus.Empty : (WebSocketCloseStatus)(int)code;
                await socket.CloseOutputAsync(status, status == WebSocketCloseStatus.Empty ? null : reason, cts.Token);
            }
            catch (Exception e) when (e is WebSocketException or OperationCanceledException or IOException or ObjectDisposedException)
            {
            }
            finally
            {
                socket.Dispose();
            }
        }

        /// <summary>Writes a close frame and closes the connection, without waiting for the peer's.</summary>
        async Task CloseWith(StatusCode code, string reason)
        {
            if (Interlocked.Exchange(ref closing, 1) == 1)
            {
                return;
            }
            try
            {
                using var cts = new CancellationTokenSource(CloseWait);
                await socket.CloseOutputAsync((WebSocketCloseStatus)(int)code, reason, cts.Token);
            }
            catch (Exception e) when (e is WebSocketException or OperationCanceledException or IOException or ObjectDisposedException)
            {
            }
            finally
            {
                socket.Dispose();
            }
        }
    }
}
