// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The pty terminals of sessions' folders (4rtofl/Gasho.Epic#84, Gasho.Hub#72): a plugin's web part with the permission
// terminal opens one of a session; gasho-daemon runs the shell of the session's folder (one for each folder) and
// attaches to it; the relay passes keys and sizes to gasho-daemon, and the output to the browser that opened it, and
// to no other. The messages are in docs/terminal.md.
//
// Each open is a terminal of its own, with an id of the relay's: two browsers that open the same folder have two,
// which gasho-daemon attaches to the same shell. Output is not waited for as it is written (flush), and a browser
// that falls behind loses it: once what it has still to write is under terminalLowWater again, gasho-daemon is asked
// to draw the terminal again from its screen (terminal.redraw), and the output up to that is dropped.
//
// go/internal/relay/terminal.go.

namespace Gasho.Hub.Relay;

using System.Text;
using Gasho.Hub.Json;

public static partial class relay
{
    /// <summary>The terminal output a browser's connection may have still to write; more is dropped.</summary>
    internal const long maxTerminalQueued = 1 << 20;

    /// <summary>What it must be down to before the terminals whose output was dropped are drawn again.</summary>
    internal const long terminalLowWater = 256 << 10;

    /// <summary>The terminals one page (connection) may have open.</summary>
    internal const int maxTerminalsPerPage = 8;

    /// <summary>The keys of one terminal.input (a paste), in bytes.</summary>
    internal const int maxTerminalInput = 64 << 10;

    // The size of a terminal.
    internal const long minCols = 2, maxCols = 500;
    internal const long minRows = 1, maxRows = 200;

    internal const string terminalTooOld = "この working server の gasho-daemon は古いため、ターミナルを開けません。gasho-daemon を更新してください。";
    internal const string terminalGone = "working server との接続が切れました。";
    internal const string terminalRevoked = "working server の登録が外されました。";

    /// <summary>A terminal a browser opened.</summary>
    internal sealed class terminal
    {
        internal string id = "";
        internal conn client = null!;
        internal string requestID = "";
        internal string machine = "";
        internal string sessionID = "";
        internal string plugin = "";

        /// <summary>gasho-daemon said it is open (terminal.opened), and the browser was told.</summary>
        internal bool opened;

        /// <summary>Output was dropped; what comes is dropped until gasho-daemon draws it again (reset). redrawAsked: it
        /// was asked to.</summary>
        internal bool behind;
        internal bool redrawAsked;
    }

    internal sealed partial class conn
    {
        /// <summary>1 while the writer is to tell, once the terminal output still to write (terminalQueued) is down to
        /// terminalLowWater, for the terminals whose output was dropped to be drawn again; 0 otherwise.</summary>
        internal int drainWanted;
    }

    /// <summary>The cols and rows of a terminal.open or terminal.resize, when they are right.</summary>
    internal static (long Cols, long Rows)? terminalSize(Dictionary<string, object?> msg)
    {
        if (safeInteger(get(msg, "cols")) is not long cols || safeInteger(get(msg, "rows")) is not long rows ||
            cols < minCols || cols > maxCols || rows < minRows || rows > maxRows)
        {
            return null;
        }
        return (cols, rows);
    }

    public sealed partial class Hub
    {
        /// <summary>The terminals browsers opened, by their id.</summary>
        internal readonly Dictionary<string, terminal> terminals = new(StringComparer.Ordinal);

        internal static readonly bool terminalClientTaken = Client(
            static (h, m) => h.onTerminalClientMessage(m.Conn, m.Type, m.Msg),
            "terminal.open", "terminal.input", "terminal.resize", "terminal.close", "terminal.end");

        internal static readonly bool terminalDaemonTaken = Daemon(
            static (h, d) => h.onTerminalDaemonMessage(d.Machine, d.Type, d.Msg, d.Raw),
            "terminal.opened", "terminal.output", "terminal.exit");

        // ---- browsers ----

        /// <summary>terminal.open, terminal.input, terminal.resize, terminal.close and terminal.end of a browser.
        /// </summary>
        void onTerminalClientMessage(conn c, string t, Dictionary<string, object?> msg)
        {
            if (t == "terminal.open")
            {
                terminalOpen(c, msg);
                return;
            }
            string id = strOr(get(msg, "terminal"));
            if (!terminals.TryGetValue(id, out var term) || term.client != c)
            {
                return;
            }
            var daemon = daemons.GetValueOrDefault(term.machine);
            switch (t)
            {
                case "terminal.input":
                    if (str(get(msg, "data")) is not string data || data == "" || Encoding.UTF8.GetByteCount(data) > maxTerminalInput ||
                        !term.opened || daemon is null)
                    {
                        return;
                    }
                    // Not in the operations log: what is typed (passwords too) is kept nowhere.
                    send(daemon, obj(("type", "terminal.input"), ("terminal", id), ("data", data)));
                    break;
                case "terminal.resize":
                    if (terminalSize(msg) is not (long cols, long rows) || !term.opened || daemon is null)
                    {
                        return;
                    }
                    send(daemon, obj(("type", "terminal.resize"), ("terminal", id), ("cols", cols), ("rows", rows)));
                    break;
                case "terminal.close" or "terminal.end":
                    terminalAudit(term, "Gasho:" + t);
                    send(daemon, obj(("type", t), ("terminal", id)));
                    if (t == "terminal.close" || !term.opened)
                    {
                        // Closed: nothing more goes to the browser. Ended: gasho-daemon tells every terminal of the shell
                        // (terminal.exit), this one too.
                        terminals.Remove(id);
                    }
                    break;
            }
        }

        void terminalOpen(conn c, Dictionary<string, object?> msg)
        {
            if (str(get(msg, "requestId")) is not string rid || rid == "" || jsLen(rid) > 100)
            {
                return;
            }
            string machine = strOr(get(msg, "machine"));
            void reply(string e) => send(c, obj(("type", "terminal.opened"), ("requestId", rid), ("machine", machine), ("error", e)));
            if (terminalRefused(get(msg, "plugin")) is var wrong && wrong != "")
            {
                reply(wrong);
                return;
            }
            if (str(get(msg, "sessionId")) is not string sessionID || sessionID == "" || jsLen(sessionID) > 100)
            {
                reply("セッションの指定が正しくありません。");
                return;
            }
            if (terminalSize(msg) is not (long cols, long rows))
            {
                reply($"端末の大きさは、幅 {minCols}〜{maxCols}、高さ {minRows}〜{maxRows} にしてください。");
                return;
            }
            if (!daemons.TryGetValue(machine, out var daemon))
            {
                reply("この working server はオフラインです。");
                return;
            }
            if (!isTrue(get(machines.GetValueOrDefault(machine), "canTerminal")))
            {
                reply(terminalTooOld);
                return;
            }
            int open = 0;
            foreach (var t in terminals.Values)
            {
                if (t.client == c)
                {
                    open++;
                }
            }
            if (open >= maxTerminalsPerPage)
            {
                reply($"1 つの画面で開けるターミナルは {maxTerminalsPerPage} までです。");
                return;
            }
            var term = new terminal
            {
                id = newID(),
                client = c,
                requestID = rid,
                machine = machine,
                sessionID = sessionID,
                plugin = strOr(get(msg, "plugin")),
            };
            terminals[term.id] = term;
            terminalAudit(term, "Gasho:terminal.open");
            after(requestTimeout, () =>
            {
                if (terminals.GetValueOrDefault(term.id) == term && !term.opened)
                {
                    terminals.Remove(term.id);
                    send(term.client, obj(("type", "terminal.opened"), ("requestId", rid), ("machine", machine), ("error", noAnswer)));
                    if (daemons.TryGetValue(machine, out var d))
                    {
                        send(d, obj(("type", "terminal.close"), ("terminal", term.id)));
                    }
                }
            });
            send(daemon, obj(("type", "terminal.open"), ("terminal", term.id), ("sessionId", sessionID), ("cols", cols), ("rows", rows)));
        }

        /// <summary>Why a plugin cannot open a terminal ("" when it can): it must be there, enabled, and have the
        /// permission terminal.</summary>
        string terminalRefused(object? id)
        {
            if (pluginEntry(id) is not { Revision: { } revision } entry)
            {
                return noPlugin;
            }
            string name = manifestString(revision.Manifest, "name");
            // Package plugins in full: Hub may have a field of that name (plugins.go's pluginHub).
            if (!Gasho.Hub.Plugins.plugins.Enabled(ctx, entry.ID))
            {
                return name + " は無効になっています。";
            }
            if (!Gasho.Hub.Plugins.plugins.HasPermission(revision.Manifest, "terminal"))
            {
                return name + " には、ターミナルを開く権限（terminal）がありません。";
            }
            return "";
        }

        /// <summary>Records an open, close or end of a terminal in the operations log: never what is typed.</summary>
        void terminalAudit(terminal term, string @event)
        {
            string name = term.plugin;
            if (pluginEntry(term.plugin) is { } e)
            {
                name = e.Name();
            }
            var session = this.session(term.machine, term.sessionID);
            string where = term.sessionID;
            if (str(get(session, "cwd")) is string cwd && cwd != "")
            {
                where = jsSlice(cwd, 300);
            }
            audit(obj(
                ("machine", term.machine),
                ("sessionId", term.sessionID),
                ("event", @event),
                ("at", now()),
                ("summary", $"{name}：{where} (by {term.client.device} via {term.plugin})")));
        }

        /// <summary>A browser's page is gone; its terminals are closed (not in the operations log: it closed nothing
        /// itself). When it connects again, it opens them again, from gasho-daemon's screen.</summary>
        partial void onTerminalClientClose(conn c)
        {
            foreach (var (id, term) in terminals.ToList())
            {
                if (term.client != c)
                {
                    continue;
                }
                terminals.Remove(id);
                if (daemons.TryGetValue(term.machine, out var d))
                {
                    send(d, obj(("type", "terminal.close"), ("terminal", id)));
                }
            }
        }

        // ---- gasho-daemons ----

        /// <summary>terminal.opened, terminal.output and terminal.exit of a gasho-daemon.</summary>
        void onTerminalDaemonMessage(string machine, string t, Dictionary<string, object?> msg, Dictionary<string, json.RawMessage>? raw)
        {
            if (t == "terminal.output")
            {
                terminalOutput(machine, raw);
                return;
            }
            string id = strOr(get(msg, "terminal"));
            if (!terminals.TryGetValue(id, out var term) || term.machine != machine)
            {
                return;
            }
            object? e = undefined;
            if (str(get(msg, "error")) is string s)
            {
                e = jsSlice(s, 2000);
            }
            switch (t)
            {
                case "terminal.opened":
                    if (term.opened)
                    {
                        return;
                    }
                    if (defined(e))
                    {
                        terminals.Remove(id);
                        send(term.client, obj(("type", "terminal.opened"), ("requestId", term.requestID), ("machine", machine), ("error", e)));
                        return;
                    }
                    term.opened = true;
                    send(term.client, obj(("type", "terminal.opened"), ("requestId", term.requestID), ("machine", machine), ("terminal", id)));
                    break;
                case "terminal.exit":
                    terminals.Remove(id);
                    if (!term.opened)
                    {
                        if (!defined(e))
                        {
                            e = "ターミナルを開けませんでした。";
                        }
                        send(term.client, obj(("type", "terminal.opened"), ("requestId", term.requestID), ("machine", machine), ("error", e)));
                        return;
                    }
                    object? code = undefined;
                    if (safeInteger(get(msg, "code")) is long n)
                    {
                        code = n;
                    }
                    send(term.client, obj(("type", "terminal.exit"), ("terminal", id), ("code", code), ("error", e)));
                    break;
            }
        }

        /// <summary>Passes output on to the browser that opened the terminal, as it came, unless that browser has too
        /// much still to write: then it is dropped, and the terminal drawn again once it has written it.</summary>
        void terminalOutput(string machine, Dictionary<string, json.RawMessage>? raw)
        {
            if (raw is null || !raw.TryGetValue("terminal", out var rawID) || !json.TryUnmarshal(rawID.Bytes, out var v) || v is not string id)
            {
                return;
            }
            var data = raw.GetValueOrDefault("data");
            if (!terminals.TryGetValue(id, out var term) || term.machine != machine || !term.opened || data.Bytes is not { Length: >= 2 } b || b[0] != '"')
            {
                return;
            }
            bool reset = raw.TryGetValue("reset", out var r) && r.Bytes.AsSpan().SequenceEqual("true"u8);
            if (term.behind && !reset)
            {
                return;
            }
            byte[] text = reset
                ? @object(("type", "terminal.output"), ("terminal", id), ("data", data), ("reset", true))
                : @object(("type", "terminal.output"), ("terminal", id), ("data", data));
            var c = term.client;
            if (Interlocked.Read(ref c.terminalQueued) + text.Length > maxTerminalQueued)
            {
                term.behind = true;
                term.redrawAsked = false;
                wantDrain(c);
                return;
            }
            term.behind = false;
            term.redrawAsked = false;
            Interlocked.Add(ref c.terminalQueued, text.Length);
            outbox.Add(new outgoing(c, new @out { text = text, terminal = true }));
        }

        /// <summary>Asks to hear when the browser's connection has written its terminal output down to
        /// terminalLowWater.</summary>
        void wantDrain(conn c)
        {
            Volatile.Write(ref c.drainWanted, 1);
            // Written meanwhile: its writer did not see the wish.
            if (Interlocked.Read(ref c.terminalQueued) <= terminalLowWater && Interlocked.CompareExchange(ref c.drainWanted, 0, 1) == 1)
            {
                enqueue(() => onTerminalDrained(c));
            }
        }

        /// <summary>The writer of c wrote n bytes of terminal output; once what is left is down to terminalLowWater, the
        /// drain asked for is told (conn.go's terminalWritten). Called by the writer, not the event loop.</summary>
        partial void terminalWritten(conn c, long n)
        {
            if (Interlocked.Add(ref c.terminalQueued, -n) <= terminalLowWater && Interlocked.CompareExchange(ref c.drainWanted, 0, 1) == 1)
            {
                enqueue(() => onTerminalDrained(c));
            }
        }

        /// <summary>The browser has written its terminal output; its terminals that lost some are drawn again.</summary>
        void onTerminalDrained(conn c)
        {
            foreach (var (id, term) in terminals)
            {
                if (term.client != c || !term.behind || term.redrawAsked)
                {
                    continue;
                }
                if (daemons.TryGetValue(term.machine, out var d))
                {
                    term.redrawAsked = true;
                    send(d, obj(("type", "terminal.redraw"), ("terminal", id)));
                }
            }
        }

        /// <summary>A working server is gone (why); its terminals end, and those not open yet fail.</summary>
        partial void onTerminalDaemonClose(string id, string why)
        {
            foreach (var term in terminalsSorted(t => t.machine == id))
            {
                terminals.Remove(term.id);
                if (term.opened)
                {
                    send(term.client, obj(("type", "terminal.exit"), ("terminal", term.id), ("error", why)));
                }
                else
                {
                    send(term.client, obj(("type", "terminal.opened"), ("requestId", term.requestID), ("machine", id), ("error", why)));
                }
            }
        }

        /// <summary>A working server's device revoked: its terminals end (disconnectRevoked, client.go).</summary>
        partial void onTerminalDaemonRevoked(string id) => onTerminalDaemonClose(id, terminalRevoked);

        /// <summary>Closes the terminals of plugins that can no longer open them (removed, disabled, or of a version
        /// without the permission terminal).</summary>
        internal void closeTerminalsNotAllowed()
        {
            var refused = new Dictionary<string, string>(StringComparer.Ordinal);
            foreach (var term in terminalsSorted(static _ => true))
            {
                if (!refused.TryGetValue(term.plugin, out var wrong))
                {
                    wrong = terminalRefused(term.plugin);
                    refused[term.plugin] = wrong;
                }
                if (wrong == "")
                {
                    continue;
                }
                terminals.Remove(term.id);
                if (daemons.TryGetValue(term.machine, out var d))
                {
                    send(d, obj(("type", "terminal.close"), ("terminal", term.id)));
                }
                if (term.opened)
                {
                    send(term.client, obj(("type", "terminal.exit"), ("terminal", term.id), ("error", wrong)));
                }
                else
                {
                    send(term.client, obj(("type", "terminal.opened"), ("requestId", term.requestID), ("machine", term.machine), ("error", wrong)));
                }
            }
        }

        /// <summary>The terminals that match, in a fixed order (by id), for what is sent about them to be.</summary>
        List<terminal> terminalsSorted(Func<terminal, bool> match)
        {
            var @out = new List<terminal>();
            foreach (var t in terminals.Values)
            {
                if (match(t))
                {
                    @out.Add(t);
                }
            }
            @out.Sort(static (a, b) => string.CompareOrdinal(a.id, b.id));
            return @out;
        }
    }
}
