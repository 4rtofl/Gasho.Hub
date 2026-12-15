// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package tgz reads a plugin's release file (<id>-<version>.tgz: the files of its dist/, as a gzip'd tar) without
// unpacking anything that must not be: tar.ts of the TypeScript gasho-hub (4rtofl/Gasho 3cbef57; docs/plugins.md, 安全)
// and src/tar.rs of the Rust one. An archive with an absolute path, "..", a link, or anything but files and folders is
// refused as a whole, and so is one bigger than the limits. Nothing is written here; the caller writes the files it
// gets back.

namespace Gasho.Hub.Tgz;

public static partial class tgz
{
    /// <summary>What a .tgz may hold.</summary>
    public record struct Limits
    {
        /// <summary>The files' bytes, in all.</summary>
        public long MaxBytes { get; set; }

        /// <summary>The files, at most.</summary>
        public int MaxFiles { get; set; }
    }

    /// <summary>A file of an archive: its path, relative and "/"-separated, and its bytes.</summary>
    public record struct File
    {
        /// <summary>Relative and "/"-separated.</summary>
        public string Path { get; set; }

        /// <summary>Its bytes.</summary>
        public byte[] Data { get; set; }
    }

    /// <summary>The files and folders of an archive, in its order.</summary>
    public record struct Archive
    {
        /// <summary>The files.</summary>
        public List<File> Files { get; set; }

        /// <summary>The folders.</summary>
        public List<string> Dirs { get; set; }
    }

    /// <summary>The files and folders of a .tgz; the error (in words for the plugins screen) says why it is refused.
    /// </summary>
    public static Archive Read(byte[] gz, Limits limits) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>A path of the archive as a relative path ("./web.js" is "web.js"); "" for the archive's top folder
    /// itself; null for one that must not be unpacked (absolute, with "..", or otherwise odd).</summary>
    public static string? EntryPath(string raw) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
}
