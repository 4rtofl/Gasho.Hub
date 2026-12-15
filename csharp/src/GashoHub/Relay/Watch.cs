// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What a browser's page says it shows of the conversations (transcript.watch), and the transcript.append of a working
// server sent to the pages that show its conversation only (docs/transcripts.md).
//
// go/internal/relay/watch.go (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Relay;

public static partial class relay
{
    /// <summary>How many conversations one page may say it shows; a longer list is not taken.</summary>
    internal const int maxWatched = 100;

    internal static string watchKey(string machine, string sessionID) => machine + "\0" + sessionID;

    public sealed partial class Hub
    {
        /// <summary>The conversations each page said it shows (transcript.watch), by watchKey; a page not here never
        /// said it, and is sent every transcript.append.</summary>
        internal readonly Dictionary<conn, HashSet<string>> watching = [];

        internal static readonly bool transcriptWatchTaken = Client(static (h, m) => h.transcriptWatch(m.Conn, m.Msg), "transcript.watch");

        /// <summary>Takes the conversations a page shows now, in place of what it said before. A list that is not one is
        /// not taken: the page keeps what it said.</summary>
        internal void transcriptWatch(conn c, Dictionary<string, object?> msg)
        {
            var list = array(get(msg, "sessions"));
            if (list is null || list.Count > maxWatched)
            {
                return;
            }
            var shown = new HashSet<string>(list.Count, StringComparer.Ordinal);
            foreach (var s in list)
            {
                if (str(get(s, "machine")) is not { Length: > 0 } machine || str(get(s, "sessionId")) is not { Length: > 0 } sessionID)
                {
                    return;
                }
                shown.Add(watchKey(machine, sessionID));
            }
            watching[c] = shown;
        }

        /// <summary>Sends what a working server added to a conversation to the pages that show it, and to every page that
        /// never said what it shows (an older screen).</summary>
        internal void transcriptAppend(string machine, Dictionary<string, object?> msg)
        {
            var sessionID = get(msg, "sessionId");
            toWatchers(machine, strOr(sessionID), () =>
                encode(obj(("type", "transcript.append"), ("machine", machine), ("sessionId", sessionID), ("entries", get(msg, "entries")))));
        }

        /// <summary>Sends a turn of a conversation that began or changed (its title made: the paged session screen,
        /// docs/session-paging.md) to the pages that show the conversation, as transcriptAppend does. A page that opens
        /// the conversation later reads the turns with its page (transcript.get's turns).</summary>
        internal void transcriptTurn(string machine, Dictionary<string, object?> msg)
        {
            var sessionID = get(msg, "sessionId");
            toWatchers(machine, strOr(sessionID), () =>
                encode(obj(("type", "transcript.turn"), ("machine", machine), ("sessionId", sessionID), ("turn", get(msg, "turn")))));
        }

        /// <summary>Sends a message of a conversation (made once, when a page is to have it) to the pages that show it,
        /// and to every page that never said what it shows.</summary>
        internal void toWatchers(string machine, string sessionID, Func<byte[]> message)
        {
            string key = watchKey(machine, sessionID);
            byte[]? text = null;
            foreach (var c in clients)
            {
                if (watching.TryGetValue(c, out var shown) && !shown.Contains(key))
                {
                    continue;
                }
                text ??= message();
                sendBytes(c, text);
            }
        }
    }
}
