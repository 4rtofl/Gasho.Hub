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
        /// <summary>0 for a part; otherwise the read failed with Error.</summary>
        public int Status { get; set; }

        /// <summary>Why the read failed.</summary>
        public string Error { get; set; }

        /// <summary>The file's type, as it is now.</summary>
        public string Mime { get; set; }

        /// <summary>The file's size, as it is now.</summary>
        public long Size { get; set; }

        /// <summary>The file's modification time, as it is now.</summary>
        public long Mtime { get; set; }

        /// <summary>Where Bytes start in the file.</summary>
        public long Offset { get; set; }

        /// <summary>The file's bytes from Offset.</summary>
        public byte[] Bytes { get; set; }

        /// <summary>Whether the read failed.</summary>
        public readonly bool Failed() => throw new NotImplementedException("4rtofl/Gasho.Hub#215");
    }

    public sealed partial class Hub
    {
        /// <summary>Reads a part of a file Claude sent in a session on a working server (media.get), for /media/: length
        /// bytes from offset (none, to learn the file's type, size and version). It waits for the answer, for
        /// requestTimeout at most.</summary>
        public Task<MediaAnswer> Media(string machine, string sessionID, string file, long offset, long length) => throw new NotImplementedException("4rtofl/Gasho.Hub#215");
    }
}
