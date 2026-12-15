// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the staging stage asks of the relay (4rtofl/Gasho.Epic#614, docs/staging.md): when a person last did something
// on a screen, and how many sessions are taking a turn. The stage's front desk (a Durable Object of Gasho.Epic) puts a
// slot to sleep when no one has touched it for a while and no agent is at work. go/internal/relay/staging.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    /// <summary>The messages from a browser that a person's action sends: a message sent to a session, a session
    /// launched, stopped, resumed, woken, renamed, forked or removed, a permission answered, a setting changed, a terminal
    /// typed in, a plugin added or set, and the like. What a page sends by itself, with no one at it, is not one: keeping
    /// the connection (ping, presence), saying what it takes (features, transcript.watch, push.subscribe), reading what it
    /// shows (machine.get, transcript.get, dir.get, file.get, git.graph.get, usage.get, token.days.get,
    /// plugin.catalog.get, latest.check and the listings session.history, session.skills, automation.runs,
    /// repo.cloneable), marking the notifications it showed as read (notification.read), sizing a terminal
    /// (terminal.resize) and a plugin's own calls (plugin.request, plugin.shared). Nor is anything a gasho-daemon tells. A
    /// message counts whether or not it is then refused (invalid, or its working server offline): a person sent it all the
    /// same.</summary>
    internal static readonly HashSet<string> humanInputs = new(StringComparer.Ordinal)
    {
        // Commands relayed to a working server, but the listings.
        "session.launch", "session.input", "session.cancelInput", "session.interrupt",
        "session.stopTask", "session.rename", "session.fork", "session.remove",
        "session.resume", "session.wake", "session.end", "permission.answer",
        "folder.create", "repo.clone", "repo.register", "repo.unregister", "file.write",
        "worktree.remove", "daemon.update", "account.login.start", "account.login.code",
        "account.login.cancel", "account.logout", "account.default.set", "account.api.add",
        "automation.set", "automation.create", "automation.edit", "automation.remove",
        "automation.run", "automation.chat",
        // The Gasho server's own settings and the screen's arrangement.
        "beta.set", "hub.update", "server.channel.set", "defaultAgent.set",
        "homeNotificationKinds.set", "defaultEffort.set", "defaultModel.set", "agentDefault.set",
        "worktree.name", "heading.add", "heading.rename", "heading.move", "heading.remove",
        "worktree.place", "sidebarItems.set",
        // Terminals and plugins.
        "terminal.open", "terminal.input", "terminal.close", "terminal.end",
        "plugin.enable", "plugin.setting", "plugin.install", "plugin.update", "plugin.remove",
    };

    /// <summary>What the staging stage is told (GET /staging/idle).</summary>
    public record struct Idle
    {
        /// <summary>When a person last did something on a screen (Unix ms), 0 when no one has since the Gasho server
        /// started.</summary>
        public long LastUserInputAt { get; set; }

        /// <summary>How many sessions an agent is taking a turn in (status "busy"), on the working servers connected. A
        /// session waiting for an answer is not one: it waits for a person.</summary>
        public int BusySessions { get; set; }
    }

    public sealed partial class Hub
    {
        /// <summary>When a person last did something on a screen (Unix ms; 0: not since the start), for the staging
        /// stage. Set by the event loop, read by Idle.</summary>
        long lastUserInput;

        /// <summary>Keeps when a browser's message of type t came, if it is a person's action.</summary>
        partial void noteInput(string t)
        {
            if (humanInputs.Contains(t))
            {
                Interlocked.Exchange(ref lastUserInput, now());
            }
        }

        /// <summary>Tells when a person last did something and how many sessions are at work, as the event loop has
        /// them; it waits for the loop 5 seconds at most (TimeoutException), or until ct ends.</summary>
        public async Task<Idle> Idle(CancellationToken ct)
        {
            var busy = new TaskCompletionSource<int>(TaskCreationOptions.RunContinuationsAsynchronously);
            enqueue(() =>
            {
                int n = 0;
                foreach (string id in daemons.Keys)
                {
                    foreach (var s in array(get(machines.GetValueOrDefault(id), "sessions")) ?? [])
                    {
                        if (strOr(get(s, "status")) == "busy")
                        {
                            n++;
                        }
                    }
                }
                busy.TrySetResult(n);
            });
            var timeout = Task.Delay(TimeSpan.FromSeconds(5), ct);
            if (await Task.WhenAny(busy.Task, timeout).ConfigureAwait(false) == busy.Task)
            {
                return new Idle { LastUserInputAt = Interlocked.Read(ref lastUserInput), BusySessions = busy.Task.Result };
            }
            ct.ThrowIfCancellationRequested();
            throw new TimeoutException();
        }
    }
}
