// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The update that moves the Gasho server off port 7740, gasho-web taking the screen over (4rtofl/Gasho.Epic#4): where
// the two listen after the move, the gasho-daemons that must follow, and gasho-web started and stopped
// (go/internal/selfupdate/web.go).
//
// The update to a version that moves to gasho-web (its manifest says gashoWeb: 4rtofl/Gasho.Epic#4, Gasho.Hub#29):
// that version serves no screen; gasho-web serves it on 7740, and the Gasho server moves to 7742, unless hub.env says
// its port. The version that runs now, which serves the screen on 7740, checks before anything changes that the move
// leaves no one behind, and gets gasho-web ready (package webrelease); the version it switches to installs and starts
// gasho-web once it has moved off 7740. Whatever fails here, this version stays as it is, on its port, with its screen.

namespace Gasho.Hub.SelfUpdate;

using Gasho.Hub.Config;
using Gasho.Hub.Install;
using Gasho.Hub.Origins;
using Gasho.Hub.Relay;
using Gasho.Hub.WebRelease;

public static partial class selfupdate
{
    /// <summary>The port of the Gasho server once it moves to gasho-web, unless hub.env says another
    /// (4rtofl/Gasho.Epic#4: 7741 is gasho-daemon's port for Claude Code's hooks).</summary>
    public const int HubPort = config.DefaultPort;

    /// <summary>What decides where the Gasho server and gasho-web listen after the move.</summary>
    public record struct PortSetting
    {
        public PortSetting()
        {
        }

        /// <summary>GASHO_HUB_PORT ("" when it is not set: the Gasho server moves to HubPort).</summary>
        public string HubPort { get; set; } = "";

        /// <summary>hub.env ("" when it is not read).</summary>
        public string HubEnv { get; set; } = "";

        /// <summary>gasho-web's web.env ("" when it is not read).</summary>
        public string WebEnv { get; set; } = "";

        /// <summary>What web.env says of GASHO_WEB_PORT.</summary>
        public string WebPort { get; set; } = "";

        /// <summary>What web.env says of GASHO_HUB_URL.</summary>
        public string WebHubURL { get; set; } = "";

        /// <summary>Whether the Gasho server moves to HubPort (hub.env does not say its port).</summary>
        public readonly bool Moves() => HubPort == "";

        internal readonly int webPort()
        {
            if (WebPort != "")
            {
                try
                {
                    return origins.ParsePort(WebPort);
                }
                catch (GoError)
                {
                }
            }
            return origins.DefaultWebPort;
        }

        readonly string hubEnvShown() => HubEnv == "" ? "環境変数" : "hub.env（" + HubEnv + "）";

        readonly string webEnvShown() => WebEnv == "" ? "gasho-web の web.env" : "gasho-web の web.env（" + WebEnv + "）";

        /// <summary>Says (throws) why the move cannot go on with this setting, in words for the screen; returns when it
        /// can. When the Gasho server keeps the port hub.env gives, gasho-web must not want it, and must be told where the
        /// Gasho server is unless it is HubPort (gasho-web's default). The Gasho server never writes web.env.</summary>
        public readonly void Check()
        {
            if (Moves())
            {
                return;
            }
            if (strconv.ParseUint(HubPort, 16) is not { } port)
            {
                return; // FromEnv refused it already; this version would not run.
            }
            string stop = $"{hubEnvShown()}に GASHO_HUB_PORT={HubPort} があるので、画面を gasho-web に分ける更新をやめました（Gasho サーバーはこのまま動いています）。";
            if ((int)port == webPort())
            {
                throw new GoError($"{stop}gasho-web が {port} を使うので、その行を消してから、もう一度更新してください（Gasho サーバーは {selfupdate.HubPort} に移ります）。");
            }
            if ((int)port == selfupdate.HubPort || WebHubURL != "")
            {
                return;
            }
            throw new GoError($"{stop}その行を消して Gasho サーバーを {selfupdate.HubPort} に移すか、{webEnvShown()}に GASHO_HUB_URL=http://<このマシンのホスト名>:{port} と書いてから、もう一度更新してください。");
        }
    }

    /// <summary>gasho-web's web.env, as gasho-web finds it: GASHO_WEB_ENV, or $XDG_CONFIG_HOME/gasho/web.env
    /// (~/.config/gasho/web.env); "" for GASHO_WEB_ENV=off.</summary>
    public static string WebEnvFile(Func<string, string> getenv)
    {
        switch (getenv("GASHO_WEB_ENV"))
        {
            case "off":
                return "";
            case "":
                break;
            case var v:
                return v;
        }
        string dir = getenv("XDG_CONFIG_HOME");
        if (dir == "")
        {
            dir = filepath.Join(getenv("HOME"), ".config");
        }
        return filepath.Join(dir, "gasho", "web.env");
    }

    /// <summary>Reads the setting from the environment (hub.env is read into it) and web.env. lookup gives a variable's
    /// value, null when it is not set.</summary>
    public static PortSetting PortSettingOf(Func<string, string> getenv, Func<string, string?> lookup)
    {
        var s = new PortSetting { HubEnv = config.EnvFile(getenv), WebEnv = WebEnvFile(getenv) };
        if (lookup("GASHO_HUB_PORT") is { } v)
        {
            s.HubPort = strings.TrimSpace(v);
        }
        if (s.WebEnv != "")
        {
            config.ReadEnvFile(s.WebEnv, (name, value) =>
            {
                switch (name)
                {
                    case "GASHO_WEB_PORT":
                        s.WebPort = value;
                        break;
                    case "GASHO_HUB_URL":
                        s.WebHubURL = value;
                        break;
                }
            }, _ => { });
        }
        return s;
    }

    /// <summary>PortSettingOf this process's environment.</summary>
    public static PortSetting PortSettingFromEnv() => PortSettingOf(os.Getenv, os.LookupEnv);

    /// <summary>Says (throws) why the move waits for the gasho-daemons connected, in words for the screen; returns when
    /// every one follows the Gasho server to its new port.</summary>
    public static void NotFollowingError(List<relay.NotFollowing> list)
    {
        if (list.Count == 0)
        {
            return;
        }
        var old = new List<string>();
        var byURL = new List<string>();
        foreach (var d in list)
        {
            (d.Said ? byURL : old).Add(d.Name);
        }
        string text = $"つながっている gasho-daemon のうち、Gasho サーバーが {HubPort} に移ったあとにつなぎ直せないものがあるので、更新をやめました（Gasho サーバーはこのまま動いています）。";
        if (old.Count > 0)
        {
            text += $"先に gasho-daemon を上げてください（{string.Join("、", old)}）。";
        }
        if (byURL.Count > 0)
        {
            text += $"GASHO_HUB_URL でつないでいる gasho-daemon（{string.Join("、", byURL)}）は、つなぎ先を覚え直せないので、GASHO_HUB_URL を外すか、ポートを {HubPort} にしてください。";
        }
        throw new GoError($"{text}済んでから、もう一度更新してください。");
    }

    /// <summary>Starts and stops gasho-web (package webrelease), for the version that serves no screen.</summary>
    public interface WebControl
    {
        /// <summary>Has gasho-web serve the screen: installs the one in web-release/, and starts its service unless it
        /// answers already.</summary>
        Task Ensure(CancellationToken ct);

        /// <summary>Stops gasho-web's service and keeps it from starting with the machine, for a version that serves the
        /// screen itself on its port.</summary>
        Task Stop(CancellationToken ct);

        /// <summary>Whether gasho-web answers on its port now.</summary>
        Task<bool> Answers(CancellationToken ct);
    }

    /// <summary>WebControl on this machine: gasho-web on the port web.env gives it, telling of this Gasho server on
    /// hubPort.</summary>
    sealed class webControl(install.Layout l, int hubPort, Func<PortSetting> setting, Action<string> log) : WebControl
    {
        public Task Ensure(CancellationToken ct) => webrelease.Ensure(l, setting().webPort(), hubPort, log, ct);

        public Task Stop(CancellationToken ct) => webrelease.Stop(ct);

        public Task<bool> Answers(CancellationToken ct) => webrelease.Answers(setting().webPort(), TimeSpan.Zero, ct);
    }

    /// <summary>The rollback (its at) after which this Gasho server started gasho-web again (StartsWeb), so that it does
    /// so once.</summary>
    public static string WebStartedFile(install.Layout l) => filepath.Join(l.Root, "web-started.json");

    public sealed partial class Updater
    {
        // readyToMove checks, before an update to a version that moves to gasho-web, that the port setting allows it and,
        // when the Gasho server moves, that every gasho-daemon connected follows it.
        async Task<PortSetting> readyToMove(CancellationToken ct)
        {
            PortSetting s = o.PortSetting!();
            s.Check();
            if (!s.Moves() || o.NotFollowing is null)
            {
                return s;
            }
            List<relay.NotFollowing> list;
            try
            {
                list = await o.NotFollowing(ct).ConfigureAwait(false);
            }
            catch (Exception e) when (e is not OperationCanceledException)
            {
                throw new GoError($"つながっている gasho-daemon を確かめられなかったので、更新をやめました：{e.Message}", e);
            }
            NotFollowingError(list);
            return s;
        }

        /// <summary>Whether this start of the Gasho server starts gasho-web's service: on trial, as it takes the screen
        /// over; and once after a version that serves the screen itself went back to it by itself (rollback.json), as
        /// gasho-web was stopped for that version. Otherwise gasho-web, enabled as a service, starts by itself with the
        /// login or the machine: one stopped by its user is left stopped (4rtofl/Gasho.Hub#29).</summary>
        public bool StartsWeb()
        {
            if (OnTrial())
            {
                return true;
            }
            if (ReadRecord(Layout().RollbackFile) is not { } back || back.To != o.Version ||
                !ServesScreen(install.VersionDir(Layout(), back.From)))
            {
                return false;
            }
            var done = readJSON(WebStartedFile(Layout()));
            // Go's float64 of the JSON number, 0 when it is none.
            long at = done?.GetValueOrDefault("rollbackAt") is double d ? (long)d : 0;
            return done is null || at != back.At;
        }

        // webStarted records that gasho-web was started again after the rollback on record.
        void webStarted()
        {
            if (ReadRecord(Layout().RollbackFile) is { } back)
            {
                try
                {
                    WriteJSON(WebStartedFile(Layout()), new obj(("rollbackAt", back.At)));
                }
                catch (GoError)
                {
                }
            }
        }

        /// <summary>Whether gasho-web answers on its port (WebControl.Answers).</summary>
        public Task<bool> WebAnswers(CancellationToken ct) => o.Web!.Answers(ct);

        /// <summary>Says (throws) why this version, on trial after one that served the screen itself, does not take over
        /// from it: no gasho-web was got ready (web-release/) nor is installed. The version before (1.1.0 and after) gets
        /// it ready as it updates; 1.0.x, the TypeScript one and install.sh do not. Checked before the port is taken: it
        /// goes back at once.</summary>
        public void NotReadyForWeb()
        {
            Trial trial;
            lock (mu)
            {
                if (!s.hasTrial)
                {
                    return;
                }
                trial = s.trial;
            }
            if (!ServesScreen(install.VersionDir(Layout(), trial.From)))
            {
                return;
            }
            if (webrelease.Find(Layout()) is not null || webrelease.Installed() is not null)
            {
                return;
            }
            throw new GoError($"画面を受け持つ gasho-web が用意されていないので、Gasho サーバー {o.Version} は {trial.From} に戻ります（ポートも画面もそのまま）。{o.Version} へは、Gasho サーバー 1.1.0 以降の「端末」の画面から上げてください（1.0.x・TypeScript 版からは、先に {"curl -fsSL " + install.ReleasesBase() + "/install.sh | GASHO_HUB_VERSION=1.1.0 sh"} で 1.1.0 を入れてください）。");
        }

        /// <summary>Whether this Gasho server starts gasho-web: installed by install.sh and run as the service.</summary>
        public bool ManagesWeb() => managed() && o.Setup.Service;

        /// <summary>Has gasho-web serve the screen (WebControl.Ensure). On trial, when it cannot, why is recorded and
        /// gasho-web stopped: the version before, which serves the screen itself, takes the port back as this one ends.
        /// </summary>
        public async Task EnsureWeb(CancellationToken ct)
        {
            Exception? err = null;
            try
            {
                await o.Web!.Ensure(ct).ConfigureAwait(false);
            }
            catch (Exception e) when (e is not OperationCanceledException)
            {
                err = e;
            }
            if (!OnTrial())
            {
                webStarted();
            }
            if (err is null)
            {
                return;
            }
            if (OnTrial())
            {
                var why = new GoError($"画面を受け持つ gasho-web を起動できなかったので、前の版に戻ります：{err.Message}", err);
                RecordFailure(why.Message);
                try
                {
                    await o.Web!.Stop(ct).ConfigureAwait(false);
                }
                catch (Exception serr) when (serr is not OperationCanceledException)
                {
                    log($"could not stop gasho-web: {serr.Message}");
                }
                throw why;
            }
            throw err is GoError ? err : new GoError(err.Message, err);
        }
    }
}
