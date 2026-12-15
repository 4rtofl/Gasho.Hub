// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package ws is the WebSocket relay of gasho-hub (/ws/daemon for the working servers, /ws/client for the browsers,
// /ws/senju for the Senjus), as go/internal/ws: it takes the connections and runs each until it closes; what the relay
// says on them is package relay's.

namespace Gasho.Hub.Ws;

using Gasho.Hub.WebSocket;
using Microsoft.AspNetCore.Http;

public static class ws
{
    /// <summary>The largest message, as the TypeScript gasho-hub's ws (maxPayload) and the Go one take: 16 MB.</summary>
    public const int MaxMessage = 16 * 1024 * 1024;

    /// <summary>Which side a connection is.</summary>
    public enum Kind
    {
        /// <summary>A working server's gasho-daemon (/ws/daemon).</summary>
        Daemon,

        /// <summary>A browser (/ws/client).</summary>
        Client,

        /// <summary>A gasho-senju (/ws/senju; the Beta feature senju, docs/senju.md).</summary>
        Senju,
    }

    // Go's names: ws.Daemon, ws.Client, ws.Senju.
    public const Kind Daemon = Kind.Daemon;
    public const Kind Client = Kind.Client;
    public const Kind Senju = Kind.Senju;

    /// <summary>Runs one connection until it closes. ct ends when the server stops.</summary>
    public delegate Task Serve(websocket.Conn conn, Kind kind, HttpRequest r, CancellationToken ct);

    /// <summary>Answers the requests to open a WebSocket.</summary>
    public sealed class Relay
    {
        readonly Lock mu = new();

        // Set by Wait: no connection is taken after it, so that none is added while Wait waits.
        bool stopping;
        int connections;
        TaskCompletionSource? drained;

        /// <summary>Whether Wait was called (for the tests).</summary>
        internal bool Stopping
        {
            get
            {
                lock (mu)
                {
                    return stopping;
                }
            }
        }

        /// <summary>Runs each connection; Hold when null.</summary>
        public Serve? Serve { get; init; }

        /// <summary>When it ends, every connection ends (the server stops); none when default.</summary>
        public CancellationToken Context { get; init; }

        /// <summary>How often each connection is pinged, and how long its answer is waited for before it is cut: the
        /// heartbeat of package relay (30 seconds), which pings its connections itself in Go (relay.pings). Zero: none.
        /// </summary>
        public TimeSpan Heartbeat { get; init; } = TimeSpan.FromSeconds(30);

        /// <summary>Whether a page of origin may open /ws/client on host (the request's Host): package origins's
        /// Policy.Permits. When null, only gasho-hub's own origin may.</summary>
        public Func<string, string, bool>? Permits { get; init; }

        /// <summary>Stops taking connections (503 to any asked for after it), and waits until every connection has
        /// ended, or ct ends (OperationCanceledException).</summary>
        public async Task Wait(CancellationToken ct)
        {
            Task done;
            lock (mu)
            {
                stopping = true;
                if (connections == 0)
                {
                    return;
                }
                drained ??= new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
                done = drained.Task;
            }
            await done.WaitAsync(ct);
        }

        /// <summary>Takes /ws/daemon, /ws/client and /ws/senju; any other path is refused with 403, as the Rust gasho-hub
        /// refuses it. /ws/senju is as /ws/daemon: Origin is not looked at.</summary>
        public async Task ServeHTTP(HttpContext context)
        {
            var r = context.Request;
            Kind kind;
            switch (r.Path.Value)
            {
                case "/ws/daemon":
                    kind = Daemon;
                    break;
                case "/ws/senju":
                    kind = Senju;
                    break;
                case "/ws/client":
                    // Cross-site WebSocket hijacking guard; the SameSite=Strict cookie is the main protection. A browser
                    // always sends Origin; a request without one is not a browser's page.
                    string origin = r.Headers.Origin.ToString();
                    if (origin != "" && !permits(origin, r.Host.Value ?? ""))
                    {
                        context.Response.StatusCode = StatusCodes.Status403Forbidden;
                        return;
                    }
                    kind = Client;
                    break;
                default:
                    context.Response.StatusCode = StatusCodes.Status403Forbidden;
                    return;
            }
            // The TypeScript gasho-hub does not check Origin on /ws/daemon (it limits who may connect by their
            // address), and coder/websocket refuses another origin by default: skipped here to keep the same behavior.
            lock (mu)
            {
                if (stopping)
                {
                    context.Response.StatusCode = StatusCodes.Status503ServiceUnavailable;
                    return;
                }
                connections++;
            }
            try
            {
                if (await websocket.Verify(context) is not null)
                {
                    return;
                }
                if (await websocket.Accept(context, Heartbeat) is not { } conn)
                {
                    return;
                }
                try
                {
                    conn.SetReadLimit(MaxMessage);
                    using var cts = CancellationTokenSource.CreateLinkedTokenSource(context.RequestAborted, Context);
                    await (Serve ?? Hold)(conn, kind, r, cts.Token);
                }
                finally
                {
                    conn.CloseNow();
                }
            }
            finally
            {
                lock (mu)
                {
                    if (--connections == 0 && stopping)
                    {
                        drained?.TrySetResult();
                    }
                }
            }
        }

        bool permits(string origin, string host)
        {
            if (Permits is not null)
            {
                return Permits(origin, host);
            }
            return URLHost(origin) is { } h && h == host;
        }
    }

    /// <summary>Reads (and drops) what the peer sends until the connection closes.</summary>
    public static async Task Hold(websocket.Conn conn, Kind kind, HttpRequest r, CancellationToken ct)
    {
        while (true)
        {
            try
            {
                await conn.Read(ct);
            }
            catch (GoError)
            {
                return;
            }
        }
    }

    /// <summary>The host (and port, unless it is the scheme's own) of an origin, as `new URL(origin).host` gives it;
    /// null for what is not one.</summary>
    public static string? URLHost(string origin)
    {
        var (scheme, rest, ok) = strings.Cut(origin, "://");
        if (!ok || scheme == "")
        {
            return null;
        }
        scheme = scheme.ToLowerInvariant();
        foreach (char c in scheme)
        {
            if (!(c is >= 'a' and <= 'z' or >= '0' and <= '9' || "+-.".Contains(c, StringComparison.Ordinal)))
            {
                return null;
            }
        }
        string authority = rest;
        int i = rest.AsSpan().IndexOfAny("/?#");
        if (i >= 0)
        {
            authority = rest[..i];
        }
        i = authority.LastIndexOf('@');
        if (i >= 0)
        {
            authority = authority[(i + 1)..];
        }
        authority = authority.ToLowerInvariant();
        if (authority == "")
        {
            return null;
        }
        string port = scheme switch
        {
            "http" or "ws" => ":80",
            "https" or "wss" => ":443",
            _ => "",
        };
        if (port != "" && authority.EndsWith(port, StringComparison.Ordinal) && !authority.EndsWith(']'))
        {
            authority = authority[..^port.Length];
        }
        return authority;
    }
}
