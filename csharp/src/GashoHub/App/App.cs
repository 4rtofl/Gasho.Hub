// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package app is the application of gasho-hub: its database, its migrations, its HTTP API (/api/...) and its
// commands, as go/internal/app (a Laravel Go application there). What Laravel Go's kernel does for the API is here too:
// the routes, the answers (Response: a status, headers and a body, its Content-Length set), and the request id
// (X-Request-Id). The WebSocket relay (package ws), the plugins' files (package files) and the timers (package timers)
// are not part of it: they are put in front of it or beside it (package serve).
//
// What Laravel Go's kernel and its middleware do for the API, as the Go gasho-hub has them, is here too: the routes see
// the path without its trailing slashes, every proxy is trusted for X-Forwarded-Proto and X-Forwarded-Host, and the
// pages of the origins allowed get the CORS headers of Laravel Go's HandleCORS (cors). The pairing of devices and the
// API of the devices are in Pair.cs and Devices.cs, the copies of hub.db in Copy.cs.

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
using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.Primitives;

public static partial class app
{
    /// <summary>The application on hub.db: what Laravel Go's *laravel.App is to gasho-hub. Its ServeHTTP answers the
    /// API.</summary>
    public sealed class App : IDisposable
    {
        internal App(db.DB db) => DB = db;

        /// <summary>hub.db: the ctx of what the application does (a.Context(ctx) in Go).</summary>
        public db.DB DB { get; }

        /// <summary>Answers a request to the API, as Laravel Go's kernel does: the proxies' headers read (every proxy is
        /// trusted), the path without its trailing slashes, the global middleware (cors), the route's answer, with the
        /// request id.</summary>
        public async Task ServeHTTP(HttpContext context)
        {
            string id = requestID(header(context.Request.Headers, RequestIDHeader));
            bool secure = proxies(context.Request);
            var r = new Request(context, DB, new Dictionary<string, string>(StringComparer.Ordinal), secure);
            var res = await cors(r, respond);
            if (!res.Header.ContainsKey(RequestIDHeader))
            {
                res.Header[RequestIDHeader] = id;
            }
            await res.Write(context);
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
    public sealed class Request(HttpContext http, db.DB ctx, Dictionary<string, string> parameters, bool secure)
    {
        public HttpContext Http { get; } = http;

        /// <summary>hub.db: r.Context() in Go.</summary>
        public db.DB Context { get; } = ctx;

        public string Method => Http.Request.Method;

        /// <summary>r.URL.Path: the path, without the slashes that end it (Laravel Go's kernel trims them: /users/ is
        /// routed as /users).</summary>
        public string Path { get; } = trimTrailingSlashes(http.Request.Path.Value ?? "/");

        /// <summary>r.Host: the request's host, or X-Forwarded-Host's (proxies).</summary>
        public string Host => Http.Request.Host.Value ?? "";

        /// <summary>r.Header.Get(name): the first value of the header, "" when there is none.</summary>
        public string Header(string name) => header(Http.Request.Headers, name);

        /// <summary>Whether the request came over HTTPS, as a proxy says it (X-Forwarded-Proto).</summary>
        public bool IsSecure() => secure;

        /// <summary>A parameter of the route ({id}); "" when it has none of the name.</summary>
        public string Param(string name) => parameters.GetValueOrDefault(name) ?? "";

        internal Dictionary<string, string> Parameters => parameters;
    }

    /// <summary>A route of the API: Laravel Go's handler func(*web.Request) *web.Response.</summary>
    public delegate Task<Response> Handler(Request r);

    /// <summary>http.Header.Get: the first value of a header, "" when there is none.</summary>
    static string header(IHeaderDictionary headers, string name)
    {
        var v = headers[name];
        return v.Count > 0 ? v[0] ?? "" : "";
    }

    /// <summary>The path as Laravel Go's kernel routes it: /users/ as /users.</summary>
    static string trimTrailingSlashes(string path)
    {
        if (path.Length <= 1 || !path.EndsWith('/'))
        {
            return path;
        }
        string trimmed = path.TrimEnd('/');
        return trimmed == "" ? "/" : trimmed;
    }

    /// <summary>An answer: Laravel Go's *web.Response.</summary>
    public sealed class Response
    {
        public int Status { get; set; } = StatusCodes.Status200OK;

        /// <summary>The headers, in the order they were set.</summary>
        public Dictionary<string, StringValues> Header { get; } = new(StringComparer.OrdinalIgnoreCase);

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

    // ---- Laravel Go's kernel and middleware ----

    /// <summary>The headers a proxy sends of the request it passes on (web.Proxies).</summary>
    static readonly string[] forwardedHeaders =
        ["Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Port", "X-Forwarded-Prefix", "X-Forwarded-Proto"];

    /// <summary>What Laravel Go's kernel reads of a proxy, every proxy being trusted (the Go gasho-hub's Proxies "*"):
    /// whether the request came over HTTPS (X-Forwarded-Proto: http or https), and its host (X-Forwarded-Host, when it
    /// is a host). The TypeScript gasho-hub reads X-Forwarded-Proto from anyone, to mark the device cookie Secure behind
    /// an HTTPS proxy (Tailscale serve and the like). A request from no address has them taken away; a host that is not
    /// one is localhost. Who sent a request for the limits stays the socket's address (peer).</summary>
    static bool proxies(HttpRequest r)
    {
        bool secure = r.IsHttps;
        if (r.HttpContext.Connection.RemoteIpAddress is null)
        {
            foreach (var name in forwardedHeaders)
            {
                r.Headers.Remove(name);
            }
        }
        else
        {
            string scheme = firstForwarded(r.Headers, "X-Forwarded-Proto");
            if (scheme.Equals("http", StringComparison.OrdinalIgnoreCase) || scheme.Equals("https", StringComparison.OrdinalIgnoreCase))
            {
                secure = scheme.Equals("https", StringComparison.OrdinalIgnoreCase);
            }
            string host = firstForwarded(r.Headers, "X-Forwarded-Host");
            if (isValidHost(host))
            {
                r.Host = new HostString(host);
            }
        }
        // A host such as example.com:@evil.com would pass for example.com in a host check while every URL built from it
        // pointed at evil.com.
        if (!isValidHost(r.Host.Value ?? ""))
        {
            r.Host = new HostString("localhost");
        }
        return secure;
    }

    /// <summary>A forwarded header's first value: behind a chain of proxies each hop adds one, and the first is what
    /// the visitor used.</summary>
    static string firstForwarded(IHeaderDictionary headers, string name) => strings.TrimSpace(strings.Cut(header(headers, name), ",").Before);

    /// <summary>Whether value is a host, with or without a port: a name, an IPv4 address, or an IPv6 one in brackets.
    /// </summary>
    static bool isValidHost(string value)
    {
        if (value == "")
        {
            return false;
        }
        string host = value, port = "";
        if (value.StartsWith('['))
        {
            var (address, after, closed) = strings.Cut(value[1..], "]");
            if (!closed || !isAddress(address))
            {
                return false;
            }
            host = "";
            port = after;
        }
        else if (value.LastIndexOf(':') is var colon and >= 0)
        {
            host = value[..colon];
            port = value[colon..];
            if (host == "")
            {
                return false;
            }
        }
        foreach (char c in host)
        {
            if (!(char.IsAsciiLetterOrDigit(c) || c is '-' or '.' or '_'))
            {
                return false;
            }
        }
        if (port == "")
        {
            return true;
        }
        string digits = strings.TrimPrefix(port, ":");
        if (!port.StartsWith(':') || digits.Length is < 1 or > 5)
        {
            return false;
        }
        foreach (char c in digits)
        {
            if (c is < '0' or > '9')
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>netip.ParseAddr succeeds: an IPv4 address of four decimal numbers (no leading zeros), or an IPv6 one.
    /// </summary>
    static bool isAddress(string s)
    {
        if (s.Contains(':', StringComparison.Ordinal))
        {
            return System.Net.IPAddress.TryParse(s, out var ip) && ip.AddressFamily == System.Net.Sockets.AddressFamily.InterNetworkV6;
        }
        var parts = s.Split('.');
        if (parts.Length != 4)
        {
            return false;
        }
        foreach (var part in parts)
        {
            if (part.Length is < 1 or > 3 || part.Length > 1 && part[0] == '0' || !part.All(char.IsAsciiDigit) || int.Parse(part, System.Globalization.CultureInfo.InvariantCulture) > 255)
            {
                return false;
            }
        }
        return true;
    }

    /// <summary>Who may use the API from another origin, as the Go gasho-hub sets Laravel Go's HandleCORS (the Go
    /// rs/cors under it): the paths api/*, with credentials, a preflight kept PreflightMaxAge; every method of HTTP's
    /// usual ones and every header. Each origin it is given is allowed (cors decides first).</summary>
    static readonly string[] corsMethods = [HttpMethods.Get, HttpMethods.Head, HttpMethods.Post, HttpMethods.Put, HttpMethods.Patch, HttpMethods.Delete, HttpMethods.Options];

    /// <summary>The Go gasho-hub's cors: the pages of the origins allowed (gasho-web's, and those added) get Laravel
    /// Go's HandleCORS, with credentials: a preflight before the routes, and the Access-Control-* headers on the answer.
    /// HandleCORS takes the origins it allows as a list or patterns, not by the request's Host (gasho-web's origin is the
    /// host name the screen was opened at, on its own port), so this decides first whom it answers. Another origin gets
    /// no such headers (a browser does not let the page read the answer), and is refused when it carries a cookie
    /// (origins.Policy.Refuses).</summary>
    static async Task<Response> cors(Request r, Handler next)
    {
        string origin = r.Header("Origin");
        if (origin == "" || !isAPIPath(r.Path))
        {
            return await next(r);
        }
        switch (allowed.Check(origin, r.Host))
        {
            case origins.Allowed:
                return await allowedCORS(r, next);
            case origins.Refused:
                if (allowed.Refuses(r.Http.Request))
                {
                    // As checkSameOrigin says it.
                    if (ws.URLHost(origin) is null)
                    {
                        return Error(StatusCodes.Status403Forbidden, "bad origin");
                    }
                    return Error(StatusCodes.Status403Forbidden, "cross-origin request");
                }
                break;
        }
        return await next(r);
    }

    /// <summary>r.Is("api/*"): the path, without its slashes at either end, under api/.</summary>
    static bool isAPIPath(string path) => path.Trim('/').StartsWith("api/", StringComparison.Ordinal);

    /// <summary>Laravel Go's HandleCORS of the Go gasho-hub (rs/cors's HandlerFunc): a preflight (OPTIONS with
    /// Access-Control-Request-Method) is answered 204 at once, with what it asked for allowed; any other request gets
    /// the Access-Control-* headers on its answer, which keeps its own (but Vary, which keeps both).</summary>
    static async Task<Response> allowedCORS(Request r, Handler next)
    {
        var h = r.Http.Request.Headers;
        var cors = new Dictionary<string, StringValues>(StringComparer.OrdinalIgnoreCase);
        if (r.Method == HttpMethods.Options && r.Header("Access-Control-Request-Method") != "")
        {
            cors["Vary"] = "Origin, Access-Control-Request-Method, Access-Control-Request-Headers";
            if (corsMethods.Contains(r.Header("Access-Control-Request-Method"), StringComparer.Ordinal))
            {
                cors["Access-Control-Allow-Origin"] = h["Origin"];
                cors["Access-Control-Allow-Methods"] = h["Access-Control-Request-Method"];
                var requested = h["Access-Control-Request-Headers"];
                if (requested.Count > 0 && !string.IsNullOrEmpty(requested[0]))
                {
                    cors["Access-Control-Allow-Headers"] = requested;
                }
                cors["Access-Control-Allow-Credentials"] = "true";
                cors["Access-Control-Max-Age"] = strconv.Itoa((long)origins.PreflightMaxAge.TotalSeconds);
            }
            var preflight = new Response { Status = StatusCodes.Status204NoContent };
            foreach (var (k, v) in cors)
            {
                preflight.Header[k] = v;
            }
            return preflight;
        }
        cors["Vary"] = "Origin";
        if (corsMethods.Contains(r.Method, StringComparer.Ordinal))
        {
            cors["Access-Control-Allow-Origin"] = h["Origin"];
            cors["Access-Control-Allow-Credentials"] = "true";
        }
        var res = await next(r);
        foreach (var (k, v) in cors)
        {
            if (k == "Vary")
            {
                // The response varies by what each layer read, so CORS's Vary is kept with the handler's.
                res.Header[k] = StringValues.Concat(v, res.Header.GetValueOrDefault(k));
            }
            else if (!res.Header.ContainsKey(k))
            {
                res.Header[k] = v;
            }
        }
        return res;
    }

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
    static Task<Response> respond(Request r)
    {
        string path = r.Path;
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
        return Task.FromResult(notFound(r));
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
    static Task<Response> health(Request r) => Task.FromResult(healthOf(r));

    static Response healthOf(Request r)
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
