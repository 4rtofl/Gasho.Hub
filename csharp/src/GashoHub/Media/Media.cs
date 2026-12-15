// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package media serves the files Claude sends to the person in a session (Claude Code's SendUserFile) to registered
// browsers over HTTP, as media.ts of the TypeScript gasho-hub (4rtofl/Gasho 3cbef57) and src/media.rs of the Rust one do:
// GET /media/<machine>/<session>?path=<the file's path on the working server>[&download=1]. An image or a video is shown
// in the browser (inline); any other file, and any file with download=1 (as application/octet-stream), is saved
// (attachment), so that no HTML or other page of a session runs on gasho-hub's origin (4rtofl/Gasho.Epic#73). The Gasho
// server asks the working server for the file part by part (the relay's media.get), as the browser reads it, and
// answers Range requests: a video then starts to play at once and can be sought, and Safari plays a video only from a
// server that answers them.
//
// The parts come from a working server, not from a file here, so http.ServeContent (package files) is not used: the
// Range header is read as the TypeScript gasho-hub reads it (byteRange), and several ranges get the whole file.

namespace Gasho.Hub.Media;

using Gasho.Hub.Db;
using Gasho.Hub.Relay;
using Microsoft.AspNetCore.Http;

public static partial class media
{
    /// <summary>Reads length bytes of a file from offset (relay.Hub.Media).</summary>
    public delegate Task<relay.MediaAnswer> Read(string machine, string sessionID, string file, long offset, long length);

    /// <summary>Serves /media/ and hands any other path to Next.</summary>
    public sealed class Media
    {
        /// <summary>Reaches hub.db (the application's), to know the browser of a request's cookie.</summary>
        public db.DB? Ctx { get; set; }

        /// <summary>Reads the parts of the files.</summary>
        public Read? Read { get; set; }

        /// <summary>Serves any other path.</summary>
        public RequestDelegate? Next { get; set; }

        /// <summary>Answers /media/… for a registered browser.</summary>
        public Task ServeHTTP(HttpContext context) => throw new NotImplementedException("4rtofl/Gasho.Hub#210");
    }
}
