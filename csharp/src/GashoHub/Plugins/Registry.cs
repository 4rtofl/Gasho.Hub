// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The plugins installed (the plugins folder) and their checked versions (the cache): go/internal/plugins/registry.go.

namespace Gasho.Hub.Plugins;

using System.Threading.Channels;

public static partial class plugins
{
    /// <summary>A plugin's files, at most.</summary>
    public const int MaxFiles = 500;

    /// <summary>A plugin's files together, at most.</summary>
    public const long MaxBytes = 20 * 1024 * 1024;

    /// <summary>A version of a plugin that passed the checks.</summary>
    public sealed class Revision
    {
        /// <summary>The first 16 hex digits of the SHA-256 of its files.</summary>
        public string Hash { get; set; } = "";

        /// <summary>Its manifest.</summary>
        public Object? Manifest { get; set; }

        /// <summary>Its copy in the cache.</summary>
        public string Dir { get; set; } = "";
    }

    /// <summary>A plugin folder, as the registry last read it.</summary>
    public record struct Entry
    {
        /// <summary>The plugin's id.</summary>
        public string ID { get; set; }

        /// <summary>A link to a folder being developed.</summary>
        public bool Dev { get; set; }

        /// <summary>The version in use: null when no version of it passed the checks.</summary>
        public Revision? Revision { get; set; }

        /// <summary>Why the folder (or its newest files) cannot be used.</summary>
        public string Error { get; set; }

        /// <summary>The name of the plugin e: its manifest's, or its id when no version of it passed the checks
        /// (write.go).</summary>
        public readonly string Name() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
    }

    /// <summary>Says whether a plugin folder being developed is in the middle of a build: the SDK's build takes its
    /// gasho-plugin.json away first and writes it again last, so while it is missing or older than another file, the
    /// build is not done.</summary>
    public static bool Building(string folder) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>A file of a plugin, read.</summary>
    public record struct File
    {
        /// <summary>Its path, relative to the plugin's folder.</summary>
        public string Rel { get; set; }

        /// <summary>Its bytes.</summary>
        public byte[] Data { get; set; }
    }

    /// <summary>What a plugin folder holds when it passed the checks.</summary>
    public record struct Read
    {
        /// <summary>Its manifest.</summary>
        public Object? Manifest { get; set; }

        /// <summary>The hash of its files.</summary>
        public string Hash { get; set; }

        /// <summary>Its files.</summary>
        public List<File> Files { get; set; }
    }

    /// <summary>Reads and checks a plugin folder: its manifest, and its files with their hash. name is the name of its
    /// folder, which must be its id ("" to not check it).</summary>
    public static Read ReadPluginFolder(string folder, string name) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The plugins installed (the plugins folder, GASHO_PLUGINS_DIR) and their checked versions (the cache,
    /// GASHO_PLUGIN_CACHE). Subscribe hears whenever one is added, removed, gets a new version, or gets or loses an
    /// error.
    ///
    /// Adding, updating and removing plugins (swap_plugin_folder and remove_plugin_folder of the Rust gasho-hub) come
    /// with the write side; Scan takes in what they change.</summary>
    public sealed class Registry
    {
        /// <summary>The plugins folder.</summary>
        public string Dir { get; set; } = "";

        /// <summary>The cache of the checked versions.</summary>
        public string CacheDir { get; set; } = "";

        /// <summary>Nothing is logged (for the command line).</summary>
        public bool Quiet { get; set; }

        /// <summary>How many times what it read changed.</summary>
        public ulong Generation() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>The plugins, by id.</summary>
        public List<Entry> Entries() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>A plugin, by id; null for none.</summary>
        public Entry? Get(string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Gives a channel that gets a value whenever the plugins change (changes close together are one), and
        /// the function that stops it.</summary>
        public (ChannelReader<bool> Changed, Action Stop) Subscribe() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Reads every plugin folder again (once at a time; a call meanwhile waits for it and reads again).
        /// </summary>
        public void Scan() => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>Reads the folders now, and again whenever they change, until ct ends.</summary>
        public void Start(CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>A file of a version of a plugin, to serve: null when there is no such file.</summary>
        public string? FilePath(string id, string hash, string rel) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>The daemon part of a version of a plugin (still in the cache), for gasho-daemon; null for none.
        /// </summary>
        public string? DaemonCode(string id, string hash) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
    }

    /// <summary>The registry of the plugins folder dir, with its cache in cacheDir. Nothing is read until Scan or Start.
    /// </summary>
    public static Registry NewRegistry(string dir, string cacheDir) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
}
