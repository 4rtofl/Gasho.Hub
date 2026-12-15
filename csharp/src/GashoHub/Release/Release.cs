// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package release is the releases of gasho-hub as gasho.4rtofl.org/hub/ gives them (infra/install), for the update
// (package selfupdate): src/release.rs of the Rust gasho-hub, as gasho-daemon reads its own.
//
//	<base>/latest.json                       the latest release's manifest.json (404 while there are pre-releases only)
//	<base>/<version>/manifest.json           { version, gashoWeb?, platforms: { <machine>: { file, sha256, size } } }
//	<base>/<version>/<file>                  the tarball of a machine: a redirect to GitHub, which redirects again
//
// <base> is GASHO_HUB_RELEASES (install.ReleasesBase). A tarball is downloaded beside the versions, checked against its
// size and SHA-256 in the manifest, and unpacked; nothing is put in place before all of it is checked. They are read
// with net/http, as the Rust gasho-hub reads them with ureq rather than Laravel's client: a tarball is streamed to its
// file, not held in memory.

namespace Gasho.Hub.Release;

public static partial class release
{
    /// <summary>How long downloading a tarball may take, redirects included.</summary>
    public static readonly TimeSpan DownloadTimeout = TimeSpan.FromMinutes(10);

    /// <summary>The tarball of a machine, as the manifest gives it.</summary>
    public record struct Asset
    {
        /// <summary>Its file name.</summary>
        public string File { get; set; }

        /// <summary>Its SHA-256, in hex.</summary>
        public string SHA256 { get; set; }

        /// <summary>Its size.</summary>
        public long Size { get; set; }
    }

    /// <summary>A release's manifest.json.</summary>
    public record struct Manifest
    {
        /// <summary>The release's version.</summary>
        public string Version { get; set; }

        /// <summary>The release serves no screen and moves to its own port, gasho-web taking 7740 (4rtofl/Gasho.Epic#4);
        /// an update to it from a version that serves the screen first gets gasho-web ready (package webrelease).
        /// </summary>
        public bool GashoWeb { get; set; }

        /// <summary>The tarball of each machine.</summary>
        public Dictionary<string, Asset> Platforms { get; set; }
    }

    /// <summary>Reads a manifest.json. want, when not "", is the version it must say.</summary>
    public static Manifest ParseManifest(string text, string want) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The latest release's manifest (&lt;base&gt;/latest.json); null when no release is the latest yet (404:
    /// pre-releases only, or none).</summary>
    public static Task<Manifest?> FetchLatest(string @base, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The latest release's version (&lt;base&gt;/latest.json), or "" when no release is the latest yet
    /// (pre-releases only).</summary>
    public static Task<string> LatestVersion(string @base, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The manifest of version (&lt;base&gt;/&lt;version&gt;/manifest.json).</summary>
    public static Task<Manifest> FetchManifest(string @base, string version, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>The URL of a release's tarball.</summary>
    public static string AssetURL(string @base, string version, Asset a) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Downloads url into to (a new file), following redirects, and checks it against the asset's size and
    /// SHA-256. A download that is cut off, longer or shorter, or whose SHA-256 differs fails; the caller removes to.
    /// </summary>
    public static Task Download(string url, Asset a, string to, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");

    /// <summary>Unpacks a release's tarball (gzipped) into into, an empty folder: its folders, files (with their mode)
    /// and links. An entry that would land outside it (an absolute path, "..", a link that leads out), one already
    /// there, and any other kind of entry are refused.</summary>
    public static void Unpack(string tarball, string into) => throw new NotImplementedException("4rtofl/Gasho.Hub#213");
}
