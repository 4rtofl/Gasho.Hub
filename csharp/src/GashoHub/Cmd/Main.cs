// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The command line of gasho-hub (go/cmd/gasho-hub/main.go): `start` (the default) serves; `version` and `check-db` are
// what an update asks of a version before it switches to it; `pair`, `devices` and `revoke` register devices and take
// them off; `plugin` adds, lists and removes the installed plugins (Plugin.cs). `install` and `service` put a release in
// its folder and keep it running (package installer).

namespace Gasho.Hub.Cmd;

using System.Runtime.InteropServices;
using Gasho.Hub.App;
using Gasho.Hub.Config;
using Gasho.Hub.HubLog;
using Gasho.Hub.Install;
using Gasho.Hub.Installer;
using Gasho.Hub.SelfUpdate;
using Gasho.Hub.Serve;
using Gasho.Hub.Service;
using Gasho.Hub.Version;

public static partial class main
{
    const string usage = """
        usage:
          gasho-hub install          install this release in a folder of its own and keep it running (a systemd user
                                     service on Linux, a launchd agent on macOS), taking over from the version installed;
                                     install.sh runs it
          gasho-hub start            start the Gasho server
          gasho-hub pair             issue a registration code (valid for 10 minutes, single use)
          gasho-hub devices          list registered browsers and working servers
          gasho-hub revoke <id>      revoke a registration (the server disconnects it within 30 s)
          gasho-hub plugin add <folder>          install a plugin (a built dist/ folder), replacing one with its id
          gasho-hub plugin add --link <folder>   install it as a link, for a plugin being developed (hot reload)
          gasho-hub plugin list                  list the installed plugins
          gasho-hub plugin remove <id>           remove a plugin, and the settings the Gasho server keeps for it
          gasho-hub service install  write the file that keeps the installed version running again, and restart it
          gasho-hub service print    print the file that keeps the Gasho server running
          gasho-hub service use <version>   switch to another version, on trial as an update is
          gasho-hub check-db <file>  open (and migrate) a hub.db as this version would, and say ok
          gasho-hub version          print the version
        The running Gasho server picks up added, changed and removed plugins at once (GASHO_PLUGINS_DIR). The plugins of
        GashoPlugins (GASHO_PLUGIN_REPO) are added from the plugins screen instead. Settings such as GASHO_HUB_PORT go in
        hub.env (GASHO_HUB_ENV, or ~/.config/gasho/hub.env; NAME=value per line).
        """;

    public static int Main(string[] args) => run(args);

    internal static int run(string[] args)
    {
        config.LoadEnvFile();
        string command = args.Length > 0 ? args[0] : "start";
        switch (command)
        {
            case "start":
                return start();
            case "install":
                try
                {
                    return installer.Install([.. args[1..]], install.LayoutOf()).GetAwaiter().GetResult();
                }
                catch (GoError e)
                {
                    Console.Error.Write(e.Message + "\n");
                    return 1;
                }
            case "service":
                return serviceCommand(args[1..]);
            case "version":
                Console.Out.Write(version.Version + "\n");
                return 0;
            case "check-db":
                if (args.Length < 2)
                {
                    Console.Error.Write("usage: gasho-hub check-db <file>\n");
                    return 2;
                }
                return call(args[1], a => app.CheckDB(a, Console.Out));
            case "pair":
                return call(config.DBFile(), a => app.Pair(a, Console.Out));
            case "devices":
                return call(config.DBFile(), a => app.Devices(a, Console.Out));
            case "revoke":
                if (args.Length < 2)
                {
                    Console.Error.Write(usage + "\n");
                    return 2;
                }
                return call(config.DBFile(), a => app.Revoke(a, args[1], Console.Out));
            case "plugin":
                return plugin(args[1..]);
            default:
                Console.Error.Write(usage + "\n");
                return 2;
        }
    }

    /// <summary>service install|print|use.</summary>
    static int serviceCommand(string[] args)
    {
        var l = install.LayoutOf();
        var how = install.ThisInstall(l);
        string sub = args.Length > 0 ? args[0] : "";
        try
        {
            switch (sub)
            {
                case "install":
                    installer.ServiceInstall(how, l);
                    break;
                case "print":
                    Console.Out.Write(installer.ServicePrint(how, l));
                    break;
                case "use":
                    installer.ServiceUse([.. args[1..]], l).GetAwaiter().GetResult();
                    break;
                default:
                    throw new GoError(usage);
            }
        }
        catch (GoError e)
        {
            Console.Error.Write(e.Message + "\n");
            return 1;
        }
        return 0;
    }

    /// <summary>Serves until SIGINT or SIGTERM; a second one ends the process at once. As the service, a version on
    /// trial first counts its start, or goes back to the version before (package selfupdate).</summary>
    static int start()
    {
        var l = install.LayoutOf();
        var how = install.ThisInstall(l);
        bool asService = service.RunAsService();
        if (how.Managed && asService && selfupdate.StartOnTrial(l, version.Version, hublog.Log, selfupdate.NowMs()) != "")
        {
            return selfupdate.UpdateExitCode;
        }
        var setup = new selfupdate.Setup { Install = how, Layout = l, Service = asService };
        if (how.Managed && service.File(install.HomeDir()) is { } file)
        {
            setup.ServiceFile = file;
        }
        config.Config cfg;
        try
        {
            cfg = config.FromEnv();
        }
        catch (GoError e)
        {
            hublog.Log(e.Message);
            return 1;
        }
        // The first SIGINT or SIGTERM stops the server; a second one, as it stops, ends the process at once (Go's
        // signal.NotifyContext with context.AfterFunc(ctx, stop)).
        using var stopping = new CancellationTokenSource();
        PosixSignalRegistration? interrupt = null, terminate = null;
        void onSignal(PosixSignalContext s)
        {
            s.Cancel = true;
            interrupt?.Dispose();
            terminate?.Dispose();
            stopping.Cancel();
        }
        interrupt = PosixSignalRegistration.Create(PosixSignal.SIGINT, onSignal);
        terminate = PosixSignalRegistration.Create(PosixSignal.SIGTERM, onSignal);
        try
        {
            serve.Start(stopping.Token, cfg, setup).GetAwaiter().GetResult();
        }
        catch (GoError e)
        {
            hublog.Log(e.Message);
            return 1;
        }
        finally
        {
            interrupt.Dispose();
            terminate.Dispose();
        }
        return 0;
    }

    /// <summary>Runs a command on the application made on dbFile.</summary>
    static int call(string dbFile, Action<app.App> command)
    {
        app.App application;
        try
        {
            application = app.New(dbFile);
        }
        catch (GoError e)
        {
            hublog.Log(e.Message);
            return 1;
        }
        using (application)
        {
            try
            {
                command(application);
                return 0;
            }
            catch (GoError e)
            {
                hublog.Log(e.Message);
                return 1;
            }
        }
    }
}
