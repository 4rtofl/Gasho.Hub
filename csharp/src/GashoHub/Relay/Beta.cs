// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Beta features (package beta, 4rtofl/Gasho.Epic#262, docs/beta-features.md).
//
// Every browser is given the Beta features in its snapshot (beta). A page says what it is with features: web (the
// version of gasho-web that served it) and beta (the ids of the Beta features it knows); from then on it is sent beta
// again each time what it is told changes. A gasho-daemon says the ids it knows in its capabilities (betaFeatures);
// from then on it is sent beta (enabled: the ids enabled, the screen left out) each time they change. What is told
// changes when a browser turns a feature On or Off (beta.set: kept in hub.db, the same for every device), when the
// channel changes, and when a gasho-daemon connects, says its capabilities or goes.
//
// go/internal/relay/beta.go.

namespace Gasho.Hub.Relay;

using System.Text;
using Gasho.Hub.Beta;

public static partial class relay
{
    /// <summary>The most ids a part's list is taken with.</summary>
    internal const int maxBetaIDs = 500;

    internal const int maxVersion = 64;

    /// <summary>Why beta.set is refused for an id the list of this Gasho server does not have.</summary>
    internal const string unknownBetaFeature = "この Beta 機能は、この Gasho サーバーの一覧にありません。Gasho サーバーを更新してください。";

    /// <summary>The ids of a list a part said, those that may be ids, each once; null when it is not a list.</summary>
    internal static List<string>? betaIDsOf(object? v)
    {
        if (array(v) is not { } list)
        {
            return null;
        }
        var output = new List<string>();
        foreach (object? x in list)
        {
            if (str(x) is { } s && beta.IsID(s) && !output.Contains(s) && output.Count < maxBetaIDs)
            {
                output.Add(s);
            }
        }
        return output;
    }

    internal static string versionOf(object? v) =>
        str(v) is { } s && Encoding.UTF8.GetByteCount(s) <= maxVersion ? s : "";

    internal sealed partial class conn
    {
        /// <summary>What a page said of itself for the Beta features (features: web, beta); null until it says it.
        /// </summary>
        internal beta.Part? web;

        /// <summary>The ids of the Beta features a gasho-daemon said it knows (capabilities); null until it says them.
        /// </summary>
        internal List<string>? betaFeatures;

        /// <summary>The beta it was sent last.</summary>
        internal byte[]? betaSent;
    }

    public sealed partial class Hub
    {
        /// <summary>The On/Off chosen for the Beta features, as hub.db keeps them.</summary>
        Dictionary<string, bool> betaChoices = new(StringComparer.Ordinal);

        /// <summary>The list of the Beta features (Sources.Beta).</summary>
        beta.List betaList = beta.Defined;

        internal static readonly bool betaSetTaken = Client(static (h, m) => h.betaSet(m.Conn, m.Msg), "beta.set");

        partial void startBeta()
        {
            betaChoices = beta.Choices(ctx);
            betaList = src.Beta ?? beta.Defined;
        }

        /// <summary>The channel the Gasho server is on (4rtofl/Gasho.Epic#261, package channel): Beta when hub.db cannot
        /// be read.</summary>
        internal string releaseChannel()
        {
            try
            {
                return storedChannel().Value;
            }
            catch (Exception)
            {
                return beta.ChannelBeta;
            }
        }

        /// <summary>What decides the Beta features for a page (web), or for the gasho-daemons (web null).</summary>
        beta.Situation betaSituation(beta.Part? web)
        {
            var s = new beta.Situation { Channel = releaseChannel(), Choices = betaChoices, Web = web, Daemons = [] };
            foreach (string id in order)
            {
                if (!daemons.TryGetValue(id, out var d) || !machines.TryGetValue(id, out var m))
                {
                    continue;
                }
                s.Daemons.Add(new beta.DaemonPart
                {
                    Part = new beta.Part { Version = strOr(m.GetValueOrDefault("daemonVersion")), Features = d.betaFeatures },
                    Machine = id,
                    Name = strOr(m.GetValueOrDefault("name")),
                });
            }
            return s;
        }

        /// <summary>What a browser is told of the Beta features: for a page that has not said what it is, as for one of
        /// no version.</summary>
        beta.Info betaInfo(conn c) => betaList.States(betaSituation(c.web ?? new beta.Part { Version = "" }));

        partial void betaInfo(conn c, ref object? beta) => beta = betaInfo(c);

        /// <summary>Sends c what it is told of the Beta features, unless it was told that already.</summary>
        void sendBeta(conn c)
        {
            Dictionary<string, object?> msg;
            if (c.daemon)
            {
                msg = obj(("type", "beta"), ("enabled", betaList.Enabled(betaSituation(null))));
            }
            else
            {
                msg = obj(("type", "beta"), ("beta", betaInfo(c)));
            }
            byte[] text = encode(msg);
            if (c.betaSent is not null && text.AsSpan().SequenceEqual(c.betaSent))
            {
                return;
            }
            c.betaSent = text;
            sendBytes(c, text);
        }

        /// <summary>Tells the pages and the gasho-daemons that said what they are of the Beta features, where it changed.
        /// </summary>
        partial void betaChanged()
        {
            foreach (var c in clients)
            {
                if (c.web is not null)
                {
                    sendBeta(c);
                }
            }
            foreach (var d in daemonList())
            {
                if (d.betaFeatures is not null)
                {
                    sendBeta(d);
                }
            }
            senjuBetaChanged();
        }

        /// <summary>Takes what a page says of itself (features: web, beta); nothing when it says no beta.</summary>
        partial void betaSaid(conn c, Dictionary<string, object?> msg)
        {
            if (betaIDsOf(get(msg, "beta")) is not { } ids)
            {
                return;
            }
            c.web = new beta.Part { Version = versionOf(get(msg, "web")), Features = ids };
            c.betaSent = null;
            sendBeta(c);
        }

        /// <summary>A browser's beta.set (id, on: true, false, or null for the default), answered with server.result once
        /// every page and gasho-daemon was told.</summary>
        void betaSet(conn c, Dictionary<string, object?> msg)
        {
            if (str(msg.GetValueOrDefault("requestId")) is not { } rid || rid == "" || jsLen(rid) > 100)
            {
                return;
            }
            string id = str(get(msg, "id")) ?? "";
            if (betaList.Find(id) is null)
            {
                serverResult(c, rid, failed(unknownBetaFeature));
                return;
            }
            bool? on;
            switch (get(msg, "on"))
            {
                case bool b:
                    on = b;
                    break;
                case null:
                    on = null;
                    break;
                default:
                    serverResult(c, rid, failed("on は true・false・null のどれかにしてください。"));
                    return;
            }
            beta.Choose(ctx, id, on);
            if (on is { } v)
            {
                betaChoices[id] = v;
            }
            else
            {
                betaChoices.Remove(id);
            }
            betaChanged();
            serverResult(c, rid, succeeded());
        }

        /// <summary>Takes the ids a gasho-daemon says in its capabilities (betaFeatures).</summary>
        partial void daemonBetaSaid(conn c, Dictionary<string, object?> msg)
        {
            c.betaFeatures = betaIDsOf(get(msg, "betaFeatures"));
            if (c.betaFeatures is null)
            {
                c.betaSent = null;
            }
        }
    }
}
