// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package websocket is what the Go gasho-hub has of github.com/coder/websocket (v1.8.15): a connection that reads and
// writes whole messages, with a read limit, the close handshake, and the checks of a request to open one, on .NET's
// WebSocket over the connection Kestrel upgrades. Its ways are coder/websocket's: a message over the read limit closes
// the connection with 1009 ("read limited at N bytes"); a write whose ctx ends closes it; a close frame from the peer is
// answered and read as a CloseError (one without a code as 1005, answered without one); pings are answered as messages
// are read; no compression, no UTF-8 check of text messages.

namespace Gasho.Hub.WebSocket;

using System.Buffers.Binary;
using System.Collections.Concurrent;
using System.Net.WebSockets;
using System.Runtime.CompilerServices;
using System.Security.Cryptography;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Http.Features;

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
    public const StatusCode StatusNoStatusRcvd = StatusCode.StatusNoStatusRcvd;
    public const StatusCode StatusInvalidFramePayloadData = StatusCode.StatusInvalidFramePayloadData;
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
    public static async Task<Conn?> Accept(HttpContext context) => await Accept(context, TimeSpan.Zero);

    /// <summary>Accept, the connection pinged every keepAlive, and cut when it does not answer within keepAlive (no
    /// pings for zero): what the Go gasho-hub does with Conn.Ping, which .NET's WebSocket does not have. The handshake is
    /// coder/websocket's (101 with Upgrade, Connection and Sec-WebSocket-Accept, no subprotocol, no extension), on the
    /// connection Kestrel upgrades; a request that cannot be upgraded (not HTTP/1.1) is answered with 501, as
    /// coder/websocket answers one whose connection it cannot hijack (null).</summary>
    public static async Task<Conn?> Accept(HttpContext context, TimeSpan keepAlive)
    {
        var upgrade = context.Features.Get<IHttpUpgradeFeature>();
        if (upgrade is null || !upgrade.IsUpgradableRequest)
        {
            await http.Error(context, "Not Implemented", StatusCodes.Status501NotImplemented);
            return null;
        }
        var w = context.Response;
        w.Headers.Upgrade = "websocket";
        w.Headers.Connection = "Upgrade";
        w.Headers.SecWebSocketAccept = SecWebSocketAccept(First(context.Request.Headers.SecWebSocketKey));
        var frames = new PeerFrames(await upgrade.UpgradeAsync());
        var socket = System.Net.WebSockets.WebSocket.CreateFromStream(frames, new WebSocketCreationOptions
        {
            IsServer = true,
            KeepAliveInterval = keepAlive,
            KeepAliveTimeout = keepAlive > TimeSpan.Zero ? keepAlive : Timeout.InfiniteTimeSpan,
        });
        return new Conn(socket, frames);
    }

    /// <summary>The Sec-WebSocket-Accept of a Sec-WebSocket-Key (RFC 6455, 4.2.2).</summary>
    public static string SecWebSocketAccept(string key) =>
        Convert.ToBase64String(SHA1.HashData(System.Text.Encoding.ASCII.GetBytes(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")));

    /// <summary>The upgraded connection, as .NET's WebSocket reads and writes it, with the frames the peer sends (RFC 6455,
    /// 5.2) seen as they pass, for what .NET's WebSocket does otherwise than coder/websocket. It reads a close frame
    /// without a code as 1000, where coder/websocket reads 1005 (StatusNoStatusRcvd); and it writes 1005 in the close
    /// frame it is asked to send with it, where coder/websocket answers such a frame with one without a code
    /// (AnswerWithoutCode). It closes the connection on a text message that is not UTF-8, which coder/websocket leaves to
    /// its reader: so each text frame is passed to it as a binary one, and the type of each message is kept here, in
    /// order, for Read.</summary>
    internal sealed class PeerFrames(Stream inner) : Stream
    {
        // The header of the frame being read: its bytes so far, and how many it has (2 to 14 bytes).
        readonly byte[] head = new byte[14];
        int have;
        int need = 2;

        // The bytes of the frame's payload still to come.
        long payload;

        // The type of each message whose first frame has been read, which Read has not taken yet.
        readonly ConcurrentQueue<MessageType> types = new();

        // The length of the payload of the peer's close frame, once one is read; -1 before.
        int closeLength = -1;

        // Set by AnswerWithoutCode: the close frame written next has no code.
        int withoutCode;

        // A close frame from the server (not masked) with the code 1005 and no reason, as .NET's WebSocket writes it, and
        // the one without a code that coder/websocket writes in its place.
        static readonly byte[] close1005 = [0x88, 0x02, 0x03, 0xED];
        static readonly byte[] closeEmpty = [0x88, 0x00];

        /// <summary>The close frame asked of .NET's WebSocket next, with 1005, is written without a code.</summary>
        internal void AnswerWithoutCode() => Volatile.Write(ref withoutCode, 1);

        /// <summary>Whether the peer's close frame came without a code (an empty payload).</summary>
        internal bool CloseWithoutCode => Volatile.Read(ref closeLength) == 0;

        /// <summary>The type of the next message, in the order they came.</summary>
        internal MessageType NextType() => types.TryDequeue(out var t) ? t : MessageBinary;

        // A read is passed through as it is, and its bytes seen in place: nothing is copied, and nothing allocated
        // unless the read waits (then a pooled state machine).
        public override ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellationToken = default)
        {
            var read = inner.ReadAsync(buffer, cancellationToken);
            if (read.IsCompletedSuccessfully)
            {
                int n = read.Result;
                See(buffer.Span[..n]);
                return new ValueTask<int>(n);
            }
            return Seen(read, buffer);
        }

        [AsyncMethodBuilder(typeof(PoolingAsyncValueTaskMethodBuilder<>))]
        async ValueTask<int> Seen(ValueTask<int> read, Memory<byte> buffer)
        {
            int n = await read.ConfigureAwait(false);
            See(buffer.Span[..n]);
            return n;
        }

        public override int Read(byte[] buffer, int offset, int count)
        {
            int n = inner.Read(buffer, offset, count);
            See(buffer.AsSpan(offset, n));
            return n;
        }

        public override Task<int> ReadAsync(byte[] buffer, int offset, int count, CancellationToken cancellationToken) =>
            ReadAsync(buffer.AsMemory(offset, count), cancellationToken).AsTask();

        /// <summary>Follows the frames through bytes read, in the order they are read: a text frame is made a binary
        /// one there, before .NET's WebSocket reads it (the opcode is not masked).</summary>
        void See(Span<byte> b)
        {
            int i = 0;
            while (i < b.Length)
            {
                if (payload > 0)
                {
                    int take = (int)Math.Min(payload, b.Length - i);
                    payload -= take;
                    i += take;
                    continue;
                }
                if (have == 0)
                {
                    // Text (1) and binary (2) start a message; continuations (0) and control frames (8 and above) do not.
                    switch (b[i] & 0x0F)
                    {
                        case 1:
                            types.Enqueue(MessageText);
                            head[0] = b[i];
                            b[i] = (byte)((b[i] & 0xF0) | 2);
                            break;
                        case 2:
                            types.Enqueue(MessageBinary);
                            head[0] = b[i];
                            break;
                        default:
                            head[0] = b[i];
                            break;
                    }
                    have = 1;
                    i++;
                    continue;
                }
                head[have++] = b[i++];
                if (have == 2)
                {
                    int len7 = head[1] & 0x7F;
                    need = 2 + (len7 == 126 ? 2 : len7 == 127 ? 8 : 0) + ((head[1] & 0x80) != 0 ? 4 : 0);
                }
                if (have < need)
                {
                    continue;
                }
                long length = (head[1] & 0x7F) switch
                {
                    126 => BinaryPrimitives.ReadUInt16BigEndian(head.AsSpan(2)),
                    127 => (long)Math.Min(BinaryPrimitives.ReadUInt64BigEndian(head.AsSpan(2)), long.MaxValue),
                    var len => len,
                };
                if ((head[0] & 0x0F) == 8 && closeLength < 0)
                {
                    Volatile.Write(ref closeLength, (int)Math.Min(length, int.MaxValue));
                }
                payload = length;
                have = 0;
                need = 2;
            }
        }

        // .NET's WebSocket writes each frame at once, its header and payload in one buffer: a write is passed through
        // as it is, but for the close frame AnswerWithoutCode asked for.
        public override ValueTask WriteAsync(ReadOnlyMemory<byte> buffer, CancellationToken cancellationToken = default)
        {
            if (Volatile.Read(ref withoutCode) == 1 && buffer.Span.StartsWith(close1005) && Interlocked.Exchange(ref withoutCode, 0) == 1)
            {
                return WriteWithoutCode(buffer[close1005.Length..], cancellationToken);
            }
            return inner.WriteAsync(buffer, cancellationToken);
        }

        async ValueTask WriteWithoutCode(ReadOnlyMemory<byte> rest, CancellationToken cancellationToken)
        {
            await inner.WriteAsync(closeEmpty, cancellationToken).ConfigureAwait(false);
            if (!rest.IsEmpty)
            {
                await inner.WriteAsync(rest, cancellationToken).ConfigureAwait(false);
            }
        }

        public override Task WriteAsync(byte[] buffer, int offset, int count, CancellationToken cancellationToken) =>
            WriteAsync(buffer.AsMemory(offset, count), cancellationToken).AsTask();

        public override void Write(byte[] buffer, int offset, int count) =>
            WriteAsync(buffer.AsMemory(offset, count)).AsTask().GetAwaiter().GetResult();

        public override void Flush() => inner.Flush();

        public override Task FlushAsync(CancellationToken cancellationToken) => inner.FlushAsync(cancellationToken);

        public override bool CanRead => true;

        public override bool CanWrite => true;

        public override bool CanSeek => false;

        public override long Length => throw new NotSupportedException();

        public override long Position
        {
            get => throw new NotSupportedException();
            set => throw new NotSupportedException();
        }

        public override long Seek(long offset, SeekOrigin origin) => throw new NotSupportedException();

        public override void SetLength(long value) => throw new NotSupportedException();

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                inner.Dispose();
            }
            base.Dispose(disposing);
        }

        public override ValueTask DisposeAsync() => inner.DisposeAsync();
    }

    /// <summary>A WebSocket connection: websocket.Conn. Read is for one reader at a time; Write may be called from any.
    /// </summary>
    public sealed class Conn
    {
        readonly System.Net.WebSockets.WebSocket socket;
        readonly PeerFrames? frames;
        readonly SemaphoreSlim writing = new(1, 1);
        long readLimit = DefaultReadLimit;
        int closing;

        /// <summary>A connection on socket. Without the frames of its peer (frames), a close frame without a code is read
        /// as .NET's WebSocket reads it (1000), and a text message is checked as UTF-8 by it.</summary>
        internal Conn(System.Net.WebSockets.WebSocket socket, PeerFrames? frames = null)
        {
            this.socket = socket;
            this.frames = frames;
        }

        /// <summary>The largest message Read takes; a larger one closes the connection with 1009.</summary>
        public void SetReadLimit(long n) => readLimit = n;

        /// <summary>The next message, whole. A close frame from the peer is answered and thrown as a CloseError; a
        /// message over the read limit closes the connection (1009) and throws.</summary>
        public async Task<(MessageType Type, byte[] Data)> Read(CancellationToken ct)
        {
            byte[] buffer = new byte[Math.Min(4096, readLimit + 1)];
            int n = 0;
            MessageType type = MessageText;
            bool started = false;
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
                    var status = frames?.CloseWithoutCode == true
                        ? StatusNoStatusRcvd
                        : (StatusCode)(int)(socket.CloseStatus ?? (WebSocketCloseStatus)StatusNoStatusRcvd);
                    string reason = socket.CloseStatusDescription ?? "";
                    await Answer(status, reason);
                    throw new CloseError(status, reason);
                }
                if (!started)
                {
                    started = true;
                    type = frames?.NextType() ?? (r.MessageType == WebSocketMessageType.Binary ? MessageBinary : MessageText);
                }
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

        /// <summary>Answers the peer's close frame with the same code (none for 1005, as it came).</summary>
        async Task Answer(StatusCode code, string reason)
        {
            if (Interlocked.Exchange(ref closing, 1) == 1)
            {
                return;
            }
            try
            {
                using var cts = new CancellationTokenSource(CloseWait);
                var status = code == StatusNoStatusRcvd ? WebSocketCloseStatus.Empty : (WebSocketCloseStatus)(int)code;
                if (status == WebSocketCloseStatus.Empty)
                {
                    frames?.AnswerWithoutCode();
                }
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
