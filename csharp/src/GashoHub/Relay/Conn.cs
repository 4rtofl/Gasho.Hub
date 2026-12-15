// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// One connection, a working server's gasho-daemon or a browser, and its writer: what Serve runs for each connection
// package ws takes (go/internal/relay/conn.go).

namespace Gasho.Hub.Relay;

using Gasho.Hub.WebSocket;
using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;

public static partial class relay
{
    public sealed partial class Hub
    {
        /// <summary>Runs a connection that package ws took (ws.Serve). ct ends when the connection or the server ends.
        /// </summary>
        public Task Serve(websocket.Conn socket, ws.Kind kind, HttpRequest r, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#208");
    }
}
