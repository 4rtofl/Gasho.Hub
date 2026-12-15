// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The fake gasho-web of the tests of package webrelease: the test binary, as go/internal/webrelease/webrelease_test.go's
// TestMain makes it. gasho-web in a release here is a script (FakeGashoWeb.Script) that runs this assembly with it as
// its startup hook: StartupHook.Initialize runs before the tests' Main, and FAKE_GASHO_WEB says what it does.
//
//	ok        says its version (FAKE_GASHO_WEB_VERSION), and `start` serves /web/config.json on GASHO_WEB_PORT
//	exits     `start` ends at once, saying why
//	silent    `start` listens and answers nothing but 404
//	gashoenv  `start` ends unless the environment is clean of the Gasho server's settings and the service's marks
//
// Not a module initializer: the code of the assembly could not run on another thread (the server's) until it ended.

using System.Diagnostics;
using System.Net;
using System.Runtime.InteropServices;
using System.Runtime.Versioning;
using Gasho.Hub.Go;
using Gasho.Hub.Json;
using Gasho.Hub.Port;
using Gasho.Hub.Serve;
using Gasho.Hub.WebRelease;
using Microsoft.AspNetCore.Http;

#pragma warning disable CA1050 // The runtime looks for StartupHook outside any namespace.

/// <summary>The fake gasho-web, as the runtime runs it before Main (DOTNET_STARTUP_HOOKS).</summary>
[UnsupportedOSPlatform("windows")]
internal static class StartupHook
{
    public static void Initialize()
    {
        string mode = Environment.GetEnvironmentVariable("FAKE_GASHO_WEB") ?? "";
        if (mode == "")
        {
            return;
        }
        Environment.Exit(Gasho.Hub.Tests.WebRelease.FakeGashoWeb.Run(mode, Environment.GetCommandLineArgs()[1..]));
    }
}

#pragma warning restore CA1050

namespace Gasho.Hub.Tests.WebRelease
{
    [UnsupportedOSPlatform("windows")]
    static class FakeGashoWeb
    {
        /// <summary>A gasho-web that runs the fake (an executable script: it says where it is to the fake, as
        /// FAKE_GASHO_WEB_SELF).</summary>
        internal static string Script()
        {
            string dll = typeof(FakeGashoWeb).Assembly.Location;
            // The muxer of the runtime that runs the tests: <root>/shared/Microsoft.NETCore.App/<version>/ is its runtime.
            string root = Path.GetFullPath(Path.Combine(RuntimeEnvironment.GetRuntimeDirectory(), "..", "..", ".."));
            string dotnet = Path.Combine(root, "dotnet");
            return $"#!/bin/sh\nFAKE_GASHO_WEB_SELF=\"$0\" DOTNET_STARTUP_HOOKS='{dll}' exec '{dotnet}' exec '{dll}' \"$@\"\n";
        }

        static string env(string name) => Environment.GetEnvironmentVariable(name) ?? "";

        internal static int Run(string mode, string[] args)
        {
            string self = env("FAKE_GASHO_WEB_SELF");
            if (args.Length > 0 && args[0] == "version")
            {
                Console.WriteLine(env("FAKE_GASHO_WEB_VERSION"));
                return 0;
            }
            // `install` and `service install` start it in the background, adding its process to FAKE_GASHO_WEB_PID.
            if (args.Length > 0 && args[0] is "install" or "service")
            {
                if (mode == "noinstall")
                {
                    Console.Error.WriteLine("cannot install");
                    return 3;
                }
                // install puts itself in gasho-web's layout, as `current`.
                if (args[0] == "install")
                {
                    string current = Path.Combine(webrelease.WebRoot(), "current");
                    Directory.CreateDirectory(current);
                    string program = Path.Combine(current, webrelease.Program);
                    File.Copy(self, program, overwrite: true);
                    File.SetUnixFileMode(program, (UnixFileMode)0b111_101_101);
                }
                // A second start finds the port taken and ends. Its output goes nowhere: the command that runs this one
                // reads what it says to its end.
                var psi = new ProcessStartInfo("/bin/sh") { RedirectStandardOutput = true };
                psi.ArgumentList.Add("-c");
                psi.ArgumentList.Add("\"$0\" start </dev/null >/dev/null 2>&1 & echo $!");
                psi.ArgumentList.Add(self);
                psi.Environment["GASHO_WEB_HOST"] = "127.0.0.1";
                string pid;
                try
                {
                    using var c = Process.Start(psi)!;
                    pid = c.StandardOutput.ReadToEnd().Trim();
                    c.WaitForExit();
                }
                catch (System.ComponentModel.Win32Exception)
                {
                    return 1;
                }
                try
                {
                    File.AppendAllText(env("FAKE_GASHO_WEB_PID"), pid + "\n");
                }
                catch (Exception e) when (e is IOException or UnauthorizedAccessException or ArgumentException)
                {
                }
                return 0;
            }
            switch (mode)
            {
                case "exits":
                    Console.Error.WriteLine("GASHO_HUB_URL is not an http(s) URL of the Gasho server: x");
                    return 1;
                case "gashoenv":
                    foreach (string name in new[] { "GASHO_HUB_PORT", "INVOCATION_ID", "GASHO_HUB_LAUNCHER" })
                    {
                        if (Environment.GetEnvironmentVariable(name) is not null)
                        {
                            Console.Error.WriteLine(name + " is set");
                            return 1;
                        }
                    }
                    if (env("GASHO_WEB_HOST") != "127.0.0.1")
                    {
                        return 1;
                    }
                    break;
            }
            // As installed, it reads its port from its web.env: here, FAKE_GASHO_WEB_PORT.
            string p = env("GASHO_WEB_PORT");
            if (p == "")
            {
                p = env("FAKE_GASHO_WEB_PORT");
            }
            System.Net.Sockets.Socket ln;
            try
            {
                ln = port.Listen(env("GASHO_WEB_HOST"), int.Parse(p, System.Globalization.CultureInfo.InvariantCulture));
            }
            catch (Exception e) when (e is GoError or System.Net.Sockets.SocketException or FormatException)
            {
                return 1;
            }
            var web = serve.server(ln, async c =>
            {
                string path = c.Request.Path.Value ?? "";
                if (path == webrelease.ConfigPath && mode != "silent")
                {
                    await c.Response.WriteAsync(json.StringifyString(new Dictionary<string, object?> { ["version"] = env("FAKE_GASHO_WEB_VERSION") }) + "\n");
                    return;
                }
                if (path == webrelease.WellKnownPath)
                {
                    await c.Response.WriteAsync(json.StringifyString(new Dictionary<string, object?> { ["hub"] = env("FAKE_GASHO_HUB") }) + "\n");
                    return;
                }
                c.Response.StatusCode = (int)HttpStatusCode.NotFound;
            });
            var stop = new ManualResetEventSlim();
            using var term = PosixSignalRegistration.Create(PosixSignal.SIGTERM, c =>
            {
                c.Cancel = true;
                stop.Set();
            });
            web.StartAsync().GetAwaiter().GetResult();
            stop.Wait();
            return 0;
        }
    }
}
