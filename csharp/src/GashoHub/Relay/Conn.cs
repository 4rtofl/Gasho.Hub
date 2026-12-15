// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The connections of the relay (go/internal/relay/conn.go): one for each working server's gasho-daemon and each
// browser, with its writer, which sends what the event loop hands it in order; and Serve, which reads a connection that
// package ws took and hands what it reads to the event loop. The pings of Go's pings are .NET's keep-alive here
// (ws.Relay.Heartbeat): .NET's WebSocket sends no ping of its own otherwise.

namespace Gasho.Hub.Relay;

using System.Text;
using System.Threading.Channels;
using Gasho.Hub.Auth;
using Gasho.Hub.HubLog;
using Gasho.Hub.Json;
using Gasho.Hub.Store;
using Gasho.Hub.WebSocket;
using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;

public static partial class relay
{
    /// <summary>One connection: a working server's gasho-daemon, a browser or a gasho-senju. What a feature keeps of a
    /// connection it declares in its own file (conn is partial). Its machine is the event loop's; its queue is shared
    /// with its writer.</summary>
    internal sealed partial class conn(Hub h, websocket.Conn ws, bool daemon)
    {
        internal readonly Hub h = h;
        internal readonly websocket.Conn ws = ws;
        internal readonly bool daemon = daemon;

        /// <summary>The working server's id once it said hello; device is the browser's.</summary>
        internal string machine = "";
        internal string device = "";

        /// <summary>A browser that asked for the latest operations only (/ws/client?operations=latest): it counts the
        /// instructions from the times of them it is sent (sentAt). A screen that does not ask counts them among the
        /// operations, and is sent those of 48 hours (4rtofl/Gasho.Epic#45).</summary>
        internal bool latestOperations;

        readonly Lock mu = new();
        List<@out> queue = [];
        bool stopped;
        readonly Channel<bool> wake = Channel.CreateBounded<bool>(new BoundedChannelOptions(1) { FullMode = BoundedChannelFullMode.DropWrite });

        /// <summary>The bytes of terminal output handed to the writer and not written yet (terminal.go): what goes to
        /// a connection with some is not waited for (flush).</summary>
        internal long terminalQueued;

        /// <summary>Hands o to the writer; false when the connection takes nothing more (it ended, or a close was sent).
        /// </summary>
        internal bool push(@out o)
        {
            lock (mu)
            {
                if (stopped)
                {
                    return false;
                }
                queue.Add(o);
            }
            wake.Writer.TryWrite(true);
            return true;
        }

        /// <summary>Ends the writer: what is still queued is dropped.</summary>
        internal void stop()
        {
            lock (mu)
            {
                stopped = true;
            }
            wake.Writer.TryWrite(true);
        }

        /// <summary>Sends what is queued, in order, until stop or a close.</summary>
        internal async Task write(CancellationToken ct)
        {
            try
            {
                while (true)
                {
                    List<@out> batch;
                    bool stopped;
                    lock (mu)
                    {
                        (batch, stopped) = (queue, this.stopped);
                        queue = [];
                    }
                    for (int i = 0; i < batch.Count; i++)
                    {
                        var o = batch[i];
                        if (stopped)
                        {
                            o.done();
                            continue;
                        }
                        if (o.code != 0)
                        {
                            lock (mu)
                            {
                                this.stopped = true;
                            }
                            o.done();
                            for (int j = i + 1; j < batch.Count; j++)
                            {
                                batch[j].done();
                            }
                            try
                            {
                                await ws.Close(o.code, o.reason).ConfigureAwait(false);
                            }
                            catch (Exception)
                            {
                                // The connection ends either way.
                            }
                            return;
                        }
                        try
                        {
                            await ws.Write(websocket.MessageText, o.text, ct).ConfigureAwait(false);
                        }
                        catch (Exception)
                        {
                            // A failed write is not retried: the connection is ending, and its reader says so.
                        }
                        o.done();
                        if (o.terminal)
                        {
                            h.wroteTerminal(this, o.text.Length);
                        }
                    }
                    if (stopped)
                    {
                        return;
                    }
                    try
                    {
                        await wake.Reader.ReadAsync(ct).ConfigureAwait(false);
                    }
                    catch (OperationCanceledException)
                    {
                        return;
                    }
                }
            }
            finally
            {
                List<@out> rest;
                lock (mu)
                {
                    stopped = true;
                    rest = queue;
                    queue = [];
                }
                foreach (var o in rest)
                {
                    o.done();
                }
            }
        }
    }

    /// <summary>A message to send, or the close to send (code set); written is completed once it is written (or
    /// dropped). terminal is set for terminal output (terminal.go): its bytes are counted in terminalQueued until
    /// written, and the event loop does not wait for it.</summary>
    internal sealed class @out
    {
        internal byte[] text = [];
        internal websocket.StatusCode code;
        internal string reason = "";
        internal bool terminal;
        internal TaskCompletionSource? written;

        internal void done() => written?.TrySetResult();
    }

    public sealed partial class Hub
    {
        /// <summary>Runs a connection that package ws took (ws.Serve).</summary>
        public async Task Serve(websocket.Conn socket, ws.Kind kind, HttpRequest r, CancellationToken ct)
        {
            var c = new conn(this, socket, kind == ws.Daemon) { senju = kind == ws.Senju };
            if (kind == ws.Client)
            {
                store.Device? device = null;
                try
                {
                    device = browser(r);
                }
                catch (Exception e)
                {
                    hublog.Log($"cannot check the cookie: {e.Message}");
                }
                if (device is null)
                {
                    try
                    {
                        await socket.Close(CloseUnauthorized, "this browser is not registered").ConfigureAwait(false);
                    }
                    catch (Exception)
                    {
                        // Gone already.
                    }
                    return;
                }
                c.device = device.Value.ID;
                var operations = r.Query["operations"];
                c.latestOperations = operations.Count > 0 && operations[0] == "latest";
            }
            using var cts = CancellationTokenSource.CreateLinkedTokenSource(ct);
            var written = c.write(cts.Token);
            if (c.daemon)
            {
                enqueue(() => daemonConns.Add(c));
            }
            else if (c.senju)
            {
                enqueue(() => senjuConns.Add(c));
            }
            else
            {
                enqueue(() => onClientConnect(c));
            }
            while (true)
            {
                websocket.MessageType typ;
                byte[] data;
                try
                {
                    (typ, data) = await socket.Read(cts.Token).ConfigureAwait(false);
                }
                catch (Exception)
                {
                    break;
                }
                // Text that is not UTF-8 is a frame it cannot take, as the Rust gasho-hub's WebSocket says: closed with
                // 1007. (One over the largest message is closed with 1009 by Read itself.)
                if (typ == websocket.MessageText && !System.Text.Unicode.Utf8.IsValid(data))
                {
                    string who = c.daemon ? "daemon" : c.senju ? "senju" : "browser";
                    hublog.Log($"{who} connection error: text that is not UTF-8");
                    await socket.Close(websocket.StatusInvalidFramePayloadData, "").ConfigureAwait(false);
                    break;
                }
                if (parse(data, c.daemon) is not var (msg, raw))
                {
                    continue;
                }
                if (c.daemon)
                {
                    enqueue(() => onDaemonMessage(c, msg, raw));
                }
                else if (c.senju)
                {
                    enqueue(() => onSenjuMessage(c, msg));
                }
                else
                {
                    enqueue(() => onClientMessage(c, msg));
                }
            }
            if (c.daemon)
            {
                enqueue(() => onDaemonClose(c));
            }
            else if (c.senju)
            {
                enqueue(() => onSenjuClose(c));
            }
            else
            {
                enqueue(() => onClientClose(c));
            }
            c.stop();
            await cts.CancelAsync().ConfigureAwait(false);
            await written.ConfigureAwait(false);
        }

        store.Device? browser(HttpRequest r)
        {
            if (auth.ParseDeviceCookie(r.Headers.Cookie.ToString()) is not var (id, token))
            {
                return null;
            }
            return store.VerifyDevice(ctx, id, token, store.Browser);
        }

        /// <summary>The writer of c wrote n bytes of terminal output (terminal.go, 4rtofl/Gasho.Hub#214). Called by the
        /// writer, not the event loop.</summary>
        internal void wroteTerminal(conn c, long n) => terminalWritten(c, n);

        partial void terminalWritten(conn c, long n);
    }

    /// <summary>Reads a message as the TypeScript gasho-hub did (JSON.parse(String(data))): one that is not JSON is
    /// dropped (null); JSON that is not an object has no properties. A gasho-daemon's transcript.page (up to 16 MB of
    /// entries) is kept as it came (raw), to be relayed without decoding it, and so is its terminal output, many times a
    /// second (terminal.go).</summary>
    internal static (Dictionary<string, object?> Msg, Dictionary<string, json.RawMessage>? Raw)? parse(byte[] data, bool daemon)
    {
        var raw = json.Members(data);
        if (raw is null)
        {
            return json.Valid(data) ? (new Dictionary<string, object?>(StringComparer.Ordinal), null) : null;
        }
        if (daemon && raw.TryGetValue("type", out var t))
        {
            if (t.Bytes.AsSpan().SequenceEqual("\"transcript.page\""u8))
            {
                return (obj(("type", "transcript.page")), raw);
            }
            if (t.Bytes.AsSpan().SequenceEqual("\"terminal.output\""u8))
            {
                return (obj(("type", "terminal.output")), raw);
            }
        }
        var msg = new Dictionary<string, object?>(raw.Count, StringComparer.Ordinal);
        foreach (var (k, v) in raw)
        {
            msg[k] = decode(v.Bytes);
        }
        return (msg, null);
    }

    /// <summary>A JSON object from its keys and values, in that order: a json.RawMessage as it is, anything else as
    /// JSON. It is cheaper than a map for the large pages relayed.</summary>
    internal static byte[] @object(params (string Key, object? Value)[] pairs)
    {
        var b = new MemoryStream();
        b.WriteByte((byte)'{');
        for (int i = 0; i < pairs.Length; i++)
        {
            if (i > 0)
            {
                b.WriteByte((byte)',');
            }
            b.Write(encode(pairs[i].Key));
            b.WriteByte((byte)':');
            switch (pairs[i].Value)
            {
                case json.RawMessage v:
                    b.Write(v.Bytes);
                    break;
                case long v:
                    b.Write(Encoding.UTF8.GetBytes(v.ToString(System.Globalization.CultureInfo.InvariantCulture)));
                    break;
                default:
                    b.Write(encode(pairs[i].Value));
                    break;
            }
        }
        b.WriteByte((byte)'}');
        return b.ToArray();
    }
}
