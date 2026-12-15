// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A gasho-daemon that can follow the Gasho server to another port says canFollowHub: true in its capabilities
// (4rtofl/Gasho.Daemon#50): when the URL it keeps (daemon.json's server) answers no more, or is gasho-web's, it asks
// /.well-known/gasho-hub and keeps the URL it is given. One connected by GASHO_HUB_URL says false (it cannot change
// that), and one older than that says nothing. An update to a version that moves the Gasho server off gasho-web's port
// waits until every gasho-daemon connected follows (package selfupdate). go/internal/relay/follow.go (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Relay;

public static partial class relay
{
    /// <summary>A connected gasho-daemon that would not find the Gasho server once it moves.</summary>
    public record struct NotFollowing
    {
        /// <summary>Its working server's name.</summary>
        public string Name { get; set; }

        /// <summary>It said canFollowHub false (a gasho-daemon new enough to follow, connected by GASHO_HUB_URL); else it
        /// said nothing (a gasho-daemon too old to follow).</summary>
        public bool Said { get; set; }
    }

    /// <summary>The relay did not take the question in time (it is stopping, or too busy).</summary>
    public class ErrNoAnswer() : GoError("Gasho サーバーの中継から答えがありませんでした。");

    public sealed partial class Hub
    {
        /// <summary>What each connected gasho-daemon said of canFollowHub in its capabilities (true or false), by machine
        /// id; not there when it has not said it (an older gasho-daemon). Kept apart from the machines: browsers are not
        /// told it.</summary>
        internal readonly Dictionary<string, bool> followsHub = new(StringComparer.Ordinal);

        /// <summary>Keeps what a gasho-daemon's capabilities say of canFollowHub.</summary>
        internal void followsHubSaid(Dictionary<string, object?> m, Dictionary<string, object?> msg)
        {
            if (str(m.GetValueOrDefault("id")) is not { } id)
            {
                return;
            }
            if (get(msg, "canFollowHub") is bool v)
            {
                followsHub[id] = v;
            }
            else
            {
                followsHub.Remove(id);
            }
        }

        partial void forgetFollowsHub(string id) => followsHub.Remove(id);

        /// <summary>The connected gasho-daemons that do not say canFollowHub: true, by name. ErrNoAnswer when the relay
        /// does not answer in 10 seconds, or before ct ends.</summary>
        public async Task<List<NotFollowing>> DaemonsNotFollowing(CancellationToken ct)
        {
            var answer = new TaskCompletionSource<List<NotFollowing>>(TaskCreationOptions.RunContinuationsAsynchronously);
            enqueue(() =>
            {
                var list = new List<NotFollowing>();
                foreach (string id in daemons.Keys)
                {
                    bool said = followsHub.TryGetValue(id, out bool follows);
                    if (follows)
                    {
                        continue;
                    }
                    string name = id;
                    if (machines.TryGetValue(id, out var m) && str(m.GetValueOrDefault("name")) is { Length: > 0 } n)
                    {
                        name = n;
                    }
                    list.Add(new NotFollowing { Name = name, Said = said });
                }
                list.Sort((a, b) => utf8.Compare(a.Name, b.Name));
                answer.TrySetResult(list);
            });
            using var cts = CancellationTokenSource.CreateLinkedTokenSource(ct);
            cts.CancelAfter(TimeSpan.FromSeconds(10));
            try
            {
                return await answer.Task.WaitAsync(cts.Token);
            }
            catch (OperationCanceledException)
            {
                throw new ErrNoAnswer();
            }
        }
    }
}
