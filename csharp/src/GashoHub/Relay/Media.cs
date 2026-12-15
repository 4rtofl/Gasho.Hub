// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The parts of files Claude sent in sessions, read from their working servers for /media/ (media.get):
// go/internal/relay/media.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    /// <summary>The most of a file a working server is asked for at once (media.get), for /media/.</summary>
    public const long MaxMediaPart = 1024 * 1024;

    /// <summary>What a working server answered for a part of a file Claude sent in a session (media.get): the part, or
    /// why there is none, with the HTTP status to answer the browser with.</summary>
    public record struct MediaAnswer
    {
        public MediaAnswer()
        {
        }

        /// <summary>0 for a part; otherwise the read failed with Error.</summary>
        public int Status { get; set; }

        /// <summary>Why the read failed.</summary>
        public string Error { get; set; } = "";

        /// <summary>The file's type, as it is now.</summary>
        public string Mime { get; set; } = "";

        /// <summary>The file's size, as it is now.</summary>
        public long Size { get; set; }

        /// <summary>The file's modification time, as it is now.</summary>
        public long Mtime { get; set; }

        /// <summary>Where Bytes start in the file.</summary>
        public long Offset { get; set; }

        /// <summary>The file's bytes from Offset.</summary>
        public byte[] Bytes { get; set; } = [];

        /// <summary>Whether the read failed.</summary>
        public readonly bool Failed() => Status != 0;
    }

    static MediaAnswer mediaFailed(int status, string e) => new() { Status = status, Error = e };

    /// <summary>A read of a part of a file waiting for the working server's answer.</summary>
    sealed class pendingMedia
    {
        internal string machine = "";
        internal long offset;
        internal long length;
        internal TaskCompletionSource<MediaAnswer> done = null!;
    }

    public sealed partial class Hub
    {
        /// <summary>The reads of parts of files for /media/ waiting for their working server's answer.</summary>
        readonly Dictionary<string, pendingMedia> mediaParts = new(StringComparer.Ordinal);

        internal static readonly bool mediaTaken = Daemon(static (h, d) => h.onMedia(d.Machine, d.Msg), "media");

        /// <summary>Reads a part of a file Claude sent in a session on a working server (media.get), for /media/: length
        /// bytes from offset (none, to learn the file's type, size and version). It waits for the answer, for
        /// requestTimeout at most.</summary>
        public Task<MediaAnswer> Media(string machine, string sessionID, string file, long offset, long length)
        {
            var done = new TaskCompletionSource<MediaAnswer>(TaskCreationOptions.RunContinuationsAsynchronously);
            enqueue(() => media(machine, sessionID, file, offset, length, done));
            return done.Task;
        }

        void media(string machine, string sessionID, string file, long offset, long length, TaskCompletionSource<MediaAnswer> done)
        {
            if (sessionID == "" || jsLen(sessionID) > maxSessionID)
            {
                done.SetResult(mediaFailed(400, "セッションの指定が正しくありません。"));
                return;
            }
            if (!file.StartsWith('/') || jsLen(file) > maxFilePath || file.Contains('\0'))
            {
                done.SetResult(mediaFailed(400, "パスの指定が正しくありません。"));
                return;
            }
            if (offset < 0 || length < 0 || length > MaxMediaPart)
            {
                done.SetResult(mediaFailed(400, "読む範囲の指定が正しくありません。"));
                return;
            }
            if (!daemons.TryGetValue(machine, out var daemon))
            {
                done.SetResult(mediaFailed(503, "この working server はオフラインです。"));
                return;
            }
            string id = newID();
            after(requestTimeout, () =>
            {
                if (mediaParts.Remove(id, out var r))
                {
                    r.done.SetResult(mediaFailed(504, noAnswer));
                }
            });
            send(daemon, obj(("type", "media.get"), ("requestId", id), ("sessionId", sessionID), ("path", file), ("offset", offset), ("length", length)));
            mediaParts[id] = new pendingMedia { machine = machine, offset = offset, length = length, done = done };
        }

        /// <summary>Takes a working server's answer to media.get.</summary>
        void onMedia(string machine, Dictionary<string, object?> msg)
        {
            string rid = str(get(msg, "requestId")) ?? "";
            if (!mediaParts.TryGetValue(rid, out var r) || r.machine != machine)
            {
                return;
            }
            mediaParts.Remove(rid);
            r.done.SetResult(mediaAnswerOf(msg, r.offset, r.length));
        }

        /// <summary>Fails the reads under way on a working server gone.</summary>
        partial void failMedia(string id, string why)
        {
            foreach (var (rid, r) in mediaParts.ToArray())
            {
                if (r.machine == id)
                {
                    mediaParts.Remove(rid);
                    r.done.SetResult(mediaFailed(503, why));
                }
            }
        }
    }

    /// <summary>What a working server answered for a part of a file: its type is any well-formed MIME type (an image, a
    /// video, or application/octet-stream for any other file); /media/ decides how a browser is to take it.</summary>
    static MediaAnswer mediaAnswerOf(Dictionary<string, object?> msg, long offset, long length)
    {
        var wrong = mediaFailed(502, "working server の答えが正しくありません。");
        object? p = get(msg, "media");
        if (!truthy(p))
        {
            int status = 403;
            if (truthy(get(msg, "notFound")))
            {
                status = 404;
            }
            string e = "読めませんでした。";
            if (str(get(msg, "error")) is { } s)
            {
                e = jsSlice(s, 500);
            }
            return mediaFailed(status, e);
        }
        long? whole(string k) => safeInteger(get(p, k)) is long n && n >= 0 ? n : null;
        string? mime = str(get(p, "mime"));
        long? size = whole("size");
        long? mtime = whole("mtime");
        if (mime is null || !isMime(mime) || size is null || mtime is null)
        {
            return wrong;
        }
        if (safeInteger(get(p, "offset")) is not long o || o != offset)
        {
            return wrong;
        }
        if (str(get(p, "data")) is not { } data || !isBase64(data))
        {
            return wrong;
        }
        byte[] bytes = rawBase64(data.TrimEnd('='));
        long n = bytes.Length;
        if (n > length || offset + n > size)
        {
            return wrong;
        }
        return new MediaAnswer { Mime = mime.ToLowerInvariant(), Size = size.Value, Mtime = mtime.Value, Offset = offset, Bytes = bytes };
    }

    /// <summary>base64.RawStdEncoding.DecodeString of what isBase64 took, without its padding: nothing when it cannot be
    /// decoded (a length that leaves one character over).</summary>
    static byte[] rawBase64(string s)
    {
        if (s.Length % 4 == 1)
        {
            return [];
        }
        try
        {
            return Convert.FromBase64String(s + new string('=', (4 - (s.Length % 4)) % 4));
        }
        catch (FormatException)
        {
            return [];
        }
    }

    /// <summary>^[\w.+-]{1,100}\/[\w.+-]{1,100}$: a type and a subtype, without parameters.</summary>
    internal static bool isMime(string m)
    {
        var (kind, sub, ok) = strings.Cut(m, "/");
        return ok && isMimeToken(kind) && isMimeToken(sub);
    }

    static bool isMimeToken(string s)
    {
        if (s.Length < 1 || s.Length > 100)
        {
            return false;
        }
        foreach (char c in s)
        {
            if (!(c is >= 'a' and <= 'z' || c is >= 'A' and <= 'Z' || c is >= '0' and <= '9' || "_.+-".Contains(c)))
            {
                return false;
            }
        }
        return true;
    }
}
