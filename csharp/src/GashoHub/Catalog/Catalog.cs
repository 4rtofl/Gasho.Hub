// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package catalog is the catalog of plugins: catalog.ts of the TypeScript gasho-hub (4rtofl/Gasho 3cbef57) and
// src/catalog.rs of the Rust one. It is catalog.json of the release "catalog" of GashoPlugins (GASHO_PLUGIN_REPO),
// read with gh (GASHO_GH_BIN), logged in on the Gasho server's machine.
//
// The relay shows the catalog (snapshot.catalog, plugin.catalog) and reads it again (at the start, every 6 hours, and
// when a browser asks). A plugin is added or updated from it with Find (its entry) and Fetch (its release file,
// checked against the entry); package plugins installs what Fetch gives (install_release of the Rust gasho-hub, which
// needs the plugins' checks).

namespace Gasho.Hub.Catalog;

using System.Threading.Channels;
using Gasho.Hub.Json;

public static partial class catalog
{
    /// <summary>The repository of the catalog when GASHO_PLUGIN_REPO is not set.</summary>
    public const string DefaultPluginRepo = "4rtofl/GashoPlugins";

    /// <summary>CATALOG_MAX_AGE_MS: a browser's plugin.catalog.get reads the catalog again when it was read longer ago
    /// than this; it is read every ReadEvery anyway.</summary>
    public const long MaxAgeMs = 10 * 60_000;

    /// <summary>How often the timer reads the catalog again (timers.rs's catalog timer).</summary>
    public static readonly TimeSpan ReadEvery = TimeSpan.FromHours(6);

    /// <summary>A plugin's file, at most (unpacked, it may hold 20 MB).</summary>
    public const long MaxDownloadBytes = 20 * 1024 * 1024 + 1024 * 1024;

    /// <summary>How long a plugin's file may take to download.</summary>
    public static readonly TimeSpan DownloadTimeout = TimeSpan.FromSeconds(120);

    /// <summary>What GhProblem says of a release that is not there.</summary>
    public const string ReleaseNotFound = "リリースが見つかりません。";

    /// <summary>GASHO_PLUGIN_REPO, or DefaultPluginRepo when it is unset or empty (src/serve.rs).</summary>
    public static string RepoFromEnv() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>GASHO_GH_BIN, or "gh" when it is unset or empty (src/serve.rs).</summary>
    public static string GhFromEnv() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>`^[a-z][a-z0-9-]{1,31}$`: a plugin's id, and a genre's.</summary>
    public static bool IsID(string s) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>`^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`.</summary>
    public static bool IsVersion(string s) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>One plugin of the catalog, checked.</summary>
    public record struct Entry
    {
        /// <summary>json: id.</summary>
        public string ID { get; set; }

        /// <summary>json: name.</summary>
        public string Name { get; set; }

        /// <summary>json: version.</summary>
        public string Version { get; set; }

        /// <summary>The plugin API it is written for (json: api).</summary>
        public string API { get; set; }

        /// <summary>Whether it has a daemon part (json: daemon).</summary>
        public bool Daemon { get; set; }

        /// <summary>The release of the repository its file is in (json: release).</summary>
        public string Release { get; set; }

        /// <summary>Its release file (json: file).</summary>
        public string File { get; set; }

        /// <summary>The SHA-256 of its file, in hex (json: sha256).</summary>
        public string SHA256 { get; set; }

        /// <summary>The size of its file (json: size).</summary>
        public long Size { get; set; }

        /// <summary>json: description, left out when "".</summary>
        public string Description { get; set; }

        /// <summary>The id of its genre (json: genre, left out when "").</summary>
        public string Genre { get; set; }

        /// <summary>The permissions it asks for (json: permissions, left out when empty).</summary>
        public List<string>? Permissions { get; set; }
    }

    /// <summary>A genre of the catalog.</summary>
    public record struct Genre
    {
        /// <summary>json: id.</summary>
        public string ID { get; set; }

        /// <summary>json: name.</summary>
        public string Name { get; set; }
    }

    /// <summary>What a catalog.json gives: its plugins (sorted by id), its genres (in its order), the time it says it
    /// was made, and what was left out of it.</summary>
    public record struct Parsed
    {
        /// <summary>Its plugins, sorted by id.</summary>
        public List<Entry> Plugins { get; set; }

        /// <summary>Its genres, in its order.</summary>
        public List<Genre> Genres { get; set; }

        /// <summary>The time it says it was made.</summary>
        public string UpdatedAt { get; set; }

        /// <summary>What was left out of it.</summary>
        public List<string> Skipped { get; set; }
    }

    /// <summary>Reads catalog.json: its plugins, its genres, and what was left out (Parsed). It fails when it is not
    /// JSON, or not of the form of a catalog.</summary>
    public static Parsed Parse(byte[] data) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Parse of a catalog.json already read (with numbers as json.Number).</summary>
    public static Parsed ParseValue(object? raw) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>How gh failed: what Node's execFile would have said. Message is GhProblem's.</summary>
    public class GhError() : GoError("")
    {
        /// <summary>gh is not there.</summary>
        public bool NotFound { get; set; }

        /// <summary>It did not end in time.</summary>
        public bool TimedOut { get; set; }

        /// <summary>How it failed, with Stderr, when neither (Go's field Message).</summary>
        public string ExecMessage { get; set; } = "";

        /// <summary>What it wrote to standard error.</summary>
        public string Stderr { get; set; } = "";

        /// <summary>GhProblem(this).</summary>
        public override string Message => GhProblem(this);
    }

    /// <summary>What went wrong with gh, in words for the plugins screen.</summary>
    public static string GhProblem(GhError e) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Fetches one file of a release of repo, to memory, with gh (bin). The error is said for the plugins
    /// screen.</summary>
    public static Task<byte[]> Download(string bin, string repo, string release, string file, TimeSpan timeout, long maxBytes, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The catalog as browsers get it (snapshot.catalog, plugin.catalog).</summary>
    public record struct State
    {
        /// <summary>json: repo.</summary>
        public string Repo { get; set; }

        /// <summary>When it was last read (Unix ms; json: checkedAt, left out when 0).</summary>
        public long CheckedAt { get; set; }

        /// <summary>The time the catalog says it was made (json: updatedAt, left out when "").</summary>
        public string UpdatedAt { get; set; }

        /// <summary>json: plugins.</summary>
        public List<Entry> Plugins { get; set; }

        /// <summary>json: genres, left out when empty.</summary>
        public List<Genre>? Genres { get; set; }

        /// <summary>Whether it is being read (json: loading, left out when false).</summary>
        public bool Loading { get; set; }

        /// <summary>Why it could not be read (json: error, left out when "").</summary>
        public string Error { get; set; }
    }

    /// <summary>The catalog as last read. Subscribe hears whenever it is read again, starts being read, or fails to be.
    /// </summary>
    public sealed class Source
    {
        /// <summary>The repository the catalog is read from.</summary>
        public string Repo() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>The gh the catalog is read with.</summary>
        public string Gh() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Gives a channel that gets a value whenever the catalog changes (changes close together are one), and
        /// the function that stops it.</summary>
        public (ChannelReader<bool> Changed, Action Stop) Subscribe() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Reads the catalog now, in its own task; the timer reads it again every ReadEvery.</summary>
        public void Start(CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Reads the catalog again, unless it was read less than maxAgeMs ago (or, after a failure, tried less
        /// than a minute ago); a reading under way is waited for instead.</summary>
        public Task Read(long maxAgeMs, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>The catalog as last read.</summary>
        public State State() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>The catalog as last read, in JSON: snapshot.catalog.</summary>
        public json.RawMessage Get() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>A plugin of the catalog as last read; null for none.</summary>
        public Entry? Find(string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>A plugin's release file, checked against its entry in the catalog: its size and SHA-256. The error is
        /// said for the plugins screen.</summary>
        public Task<byte[]> Fetch(Entry e, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
    }

    /// <summary>The catalog of repo (owner/name), read with gh (the program bin).</summary>
    public static Source New(string repo, string bin) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>New with GASHO_PLUGIN_REPO and GASHO_GH_BIN.</summary>
    public static Source FromEnv() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
}
