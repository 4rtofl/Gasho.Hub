// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package app is the application of gasho-hub: its database, its migrations, its HTTP API (/api/...) and its
// commands, as go/internal/app (a Laravel Go application there). What Laravel Go's kernel does for the API is here too:
// the routes, the answers (Response: a status, headers and a body, its Content-Length set), and the request id
// (X-Request-Id). The WebSocket relay (package ws), the plugins' files (package files) and the timers (package timers)
// are not part of it: they are put in front of it or beside it (package serve).
//
// /api/health, the routes and the answers are here already (4rtofl/Gasho.Hub#205); the rest of the API, CORS and the
// commands are 4rtofl/Gasho.Hub#210's.

namespace Gasho.Hub.App;

using System.Security.Cryptography;
using System.Text.Json;
using System.Text.Json.Serialization;
using System.Text.Json.Serialization.Metadata;
using Gasho.Hub.Channel;
using Gasho.Hub.Db;
using Gasho.Hub.HubDb;
using Gasho.Hub.HubLog;
using Gasho.Hub.Json;
using Gasho.Hub.Migrations;
using Gasho.Hub.Origins;
using Gasho.Hub.Version;
using Microsoft.AspNetCore.Http;

public static partial class app
{
    /// <summary>The application on hub.db: what Laravel Go's *laravel.App is to gasho-hub. Its ServeHTTP answers the
    /// API.</summary>
    public sealed class App : IDisposable
    {
        internal App(db.DB db) => DB = db;

        /// <summary>hub.db: the ctx of what the application does (a.Context(ctx) in Go).</summary>
        public db.DB DB { get; }

        /// <summary>Answers a request to the API, as Laravel Go's kernel does: the route's answer, with the request id.
        /// </summary>
        public Task ServeHTTP(HttpContext context)
        {
            var r = new Request(context, DB, new Dictionary<string, string>(StringComparer.Ordinal));
            var res = respond(r);
            if (!res.Header.ContainsKey(RequestIDHeader))
            {
                res.Header[RequestIDHeader] = requestID(context.Request.Headers[RequestIDHeader].ToString());
            }
            return res.Write(context);
        }

        public void Dispose() => DB.Dispose();
    }

    /// <summary>Makes the application on the database dbFile (hub.db). Its folder is made if it is not there.</summary>
    public static App New(string dbFile)
    {
        string file = filepath.Abs(dbFile);
        if (strings.ContainsAny(file, "?#"))
        {
            // The SQLite driver of the Go gasho-hub takes what follows "?" in its URL for parameters.
            throw new GoError($"{file}: the name of the database may not have ? or #");
        }
        Directory.CreateDirectory(filepath.Dir(file));
        return new App(db.Open(file));
    }

    /// <summary>Opens the application's database for this gasho-hub (hubdb.Migrate) and returns how many migrations
    /// ran.</summary>
    public static int Migrate(App a) => hubdb.Migrate(a.DB, migrations.All);

    /// <summary>Who may use the API from a browser's page (AllowOrigins); gasho-hub's own origin only until it is set.
    /// </summary>
    static origins.Policy allowed;

    /// <summary>Sets which pages may use the API from a browser (package origins), as start reads them of hub.env.
    /// </summary>
    public static void AllowOrigins(origins.Policy p) => allowed = p;

    // ---- the answers ----

    /// <summary>A request to the API: Laravel Go's *web.Request.</summary>
    public sealed class Request(HttpContext http, db.DB ctx, Dictionary<string, string> parameters)
    {
        public HttpContext Http { get; } = http;

        /// <summary>hub.db: r.Context() in Go.</summary>
        public db.DB Context { get; } = ctx;

        public string Method => Http.Request.Method;

        /// <summary>A parameter of the route ({id}); "" when it has none of the name.</summary>
        public string Param(string name) => parameters.GetValueOrDefault(name) ?? "";

        internal Dictionary<string, string> Parameters => parameters;
    }

    /// <summary>A route of the API: Laravel Go's handler func(*web.Request) *web.Response.</summary>
    public delegate Response Handler(Request r);

    /// <summary>An answer: Laravel Go's *web.Response.</summary>
    public sealed class Response
    {
        public int Status { get; set; } = StatusCodes.Status200OK;

        /// <summary>The headers, in the order they were set.</summary>
        public Dictionary<string, string> Header { get; } = new(StringComparer.OrdinalIgnoreCase);

        public byte[] Body { get; set; } = [];

        public Response WithStatus(int status)
        {
            Status = status;
            return this;
        }

        public Response WithHeader(string key, string value)
        {
            Header[key] = value;
            return this;
        }

        /// <summary>Writes it as Laravel Go does: the headers, Content-Length when the status may have a body, and the
        /// body but to HEAD.</summary>
        public async Task Write(HttpContext context)
        {
            var w = context.Response;
            foreach (var (k, v) in Header)
            {
                w.Headers[k] = v;
            }
            w.StatusCode = Status;
            bool bodyAllowed = Status >= 200 && Status != StatusCodes.Status204NoContent && Status != StatusCodes.Status304NotModified;
            if (bodyAllowed)
            {
                w.ContentLength = Body.Length;
                if (!HttpMethods.IsHead(context.Request.Method))
                {
                    await w.Body.WriteAsync(Body);
                }
            }
        }
    }

    /// <summary>The header Laravel Go reads a request id from and answers it in.</summary>
    public const string RequestIDHeader = "X-Request-Id";

    /// <summary>Keeps the id a load balancer gave the request, and makes a new one otherwise: 16 random bytes in hex.
    /// </summary>
    static string requestID(string header)
    {
        if (isReasonableID(header))
        {
            return header;
        }
        return Convert.ToHexStringLower(RandomNumberGenerator.GetBytes(16));
    }

    /// <summary>Whether a client's id is safe to log: 1 to 128 of letters, digits and -_.:</summary>
    static bool isReasonableID(string id)
    {
        if (id.Length is < 1 or > 128)
        {
            return false;
        }
        foreach (char c in id)
        {
            if (!(char.IsAsciiLetterOrDigit(c) || "-_.:".Contains(c, StringComparison.Ordinal)))
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>An error of the API, answered as {"error": message}.</summary>
    public static Response Error(int status, string message) => JSON(status, new Dictionary<string, object?> { ["error"] = message });

    /// <summary>An answer of the API, as the TypeScript gasho-hub writes one: the value as json.Marshal writes it.
    /// </summary>
    public static Response JSON(int status, object? body) => answer(status, json.Marshal(body));

    /// <summary>An answer of the API of a typed value (a Go struct: its keys in their order), written by
    /// System.Text.Json's source generator as json.Marshal writes it.</summary>
    public static Response JSON<T>(int status, T body, JsonTypeInfo<T> type) => answer(status, JsonSerializer.SerializeToUtf8Bytes(body, type));

    static Response answer(int status, byte[] body)
    {
        var res = new Response { Body = body };
        res.Header["Content-Type"] = "application/json; charset=utf-8";
        return res.WithStatus(status).WithHeader("Cache-Control", "no-store");
    }

    static void logError(string line) => hublog.Log(line);

    static Response notFound(Request r) => Error(StatusCodes.Status404NotFound, "not found");

    // ---- the API ----

    /// <summary>The routes of the API (/api/...), as Laravel Go's router takes them: a path, its parameters in braces.
    /// Each answers its own method only; any other is "not found", as the TypeScript gasho-hub answers.</summary>
    static readonly (string Pattern, Handler Handle)[] api =
    [
        ("/health", health),
        ("/pair", pair),
        ("/me", me),
        ("/logout", logout),
        ("/devices", devices),
        ("/pairing-codes", pairingCodes),
        ("/devices/{id}", device),
    ];

    const string apiPrefix = "/api";

    /// <summary>The answer of the route the request's path matches, or not found.</summary>
    static Response respond(Request r)
    {
        string path = r.Http.Request.Path.Value ?? "";
        if (path.StartsWith(apiPrefix + "/", StringComparison.Ordinal))
        {
            string rest = path[apiPrefix.Length..];
            foreach (var (pattern, handle) in api)
            {
                if (match(pattern, rest, r.Parameters))
                {
                    return handle(r);
                }
            }
        }
        return notFound(r);
    }

    /// <summary>Whether path is the pattern's, its parameters set when it is.</summary>
    static bool match(string pattern, string path, Dictionary<string, string> parameters)
    {
        var want = pattern.Split('/');
        var got = path.Split('/');
        if (want.Length != got.Length)
        {
            return false;
        }
        var found = new Dictionary<string, string>(StringComparer.Ordinal);
        for (int i = 0; i < want.Length; i++)
        {
            if (want[i].StartsWith('{') && want[i].EndsWith('}'))
            {
                if (got[i] == "")
                {
                    return false;
                }
                found[want[i][1..^1]] = Uri.UnescapeDataString(got[i]);
            }
            else if (want[i] != got[i])
            {
                return false;
            }
        }
        foreach (var (k, v) in found)
        {
            parameters[k] = v;
        }
        return true;
    }

    /// <summary>What /api/health answers, in the order of the TypeScript gasho-hub's keys.</summary>
    internal readonly record struct healthBody(
        [property: JsonPropertyName("ok")] bool OK,
        [property: JsonPropertyName("version")] string Version,
        [property: JsonPropertyName("protocol")] int Protocol,
        [property: JsonPropertyName("channel")] string Channel);

    static readonly appJson types = new(json.Options.Html());

    /// <summary>Answers with the version too: an update checks that the new version answers. A screen compares protocol
    /// with the range it can use.</summary>
    static Response health(Request r)
    {
        if (r.Method != HttpMethods.Get)
        {
            return notFound(r);
        }
        // The release channel, for gasho-web's update to follow (docs/release-channel.md). Not a secret: no device is
        // asked for. When hub.db cannot be read, the default.
        var ch = channel.Default;
        try
        {
            ch = channel.Get(r.Context);
        }
        catch (GoError e)
        {
            logError($"/api/health: release channel: {fmt.V(e)}");
        }
        return JSON(StatusCodes.Status200OK, new healthBody(true, version.Version, version.Protocol, ch.Value), types.healthBody);
    }

    static Response pair(Request r) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    static Response me(Request r) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    static Response logout(Request r) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    static Response devices(Request r) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    static Response pairingCodes(Request r) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    static Response device(Request r) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");

    // ---- the commands ----

    /// <summary>`check-db &lt;file&gt;`: an update checks that this version opens (and migrates) a copy of the database.
    /// The application is made on that file, so the command opens the application's database.</summary>
    public static void CheckDB(App a, TextWriter stdout)
    {
        hubdb.Migrate(a.DB, migrations.All);
        stdout.Write("ok\n");
    }
}

/// <summary>The types the API writes, by System.Text.Json's source generator (no reflection under NativeAOT).</summary>
[JsonSerializable(typeof(app.healthBody))]
internal sealed partial class appJson : JsonSerializerContext;
