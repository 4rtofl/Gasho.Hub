// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package channel is the release channel of Gasho (4rtofl/Gasho.Epic#261, Gasho.Hub#119), as go/internal/channel:
// Beta, the releases as they come out (the default), or Stable, the set of versions people raised to it in Gasho.Epic's
// stable.json. The Gasho server keeps it, for every device alike, in hub.db's meta (release_channel).
//
// `gasho-hub install` run with GASHO_HUB_CHANNEL (as https://gasho.4rtofl.org/hub/stable/install.sh runs it) leaves
// the channel in a file beside hub.db (PendingFile), which the Gasho server takes in as it starts (TakePending): the
// installer does not open hub.db, which the version it takes over from may have open.
//
// A file that cannot be read or written throws as .NET throws (IOException and the like), where Go returns the error.

namespace Gasho.Hub.Channel;

using Gasho.Hub.Db;
using Gasho.Hub.Store;

public static class channel
{
    /// <summary>A release channel: Go's typed string channel.Channel.</summary>
    public readonly record struct Channel(string Value)
    {
        public override string ToString() => Value;
    }

    // Go's channel.Beta, channel.Stable.
    public static readonly Channel Beta = new("beta");
    public static readonly Channel Stable = new("stable");

    /// <summary>The channel of a Gasho server that was never set to one.</summary>
    public static readonly Channel Default = Beta;

    /// <summary>Where hub.db's meta keeps it.</summary>
    public const string MetaKey = "release_channel";

    /// <summary>What install.sh passes `gasho-hub install` the channel in ("" or unset: the channel is kept as it is).
    /// </summary>
    public const string Env = "GASHO_HUB_CHANNEL";

    /// <summary>The channel a word names; null for one that names none.</summary>
    public static Channel? Parse(string s) => s switch
    {
        "beta" => Beta,
        "stable" => Stable,
        _ => null,
    };

    /// <summary>The channel hub.db keeps: Default when it keeps none, or one it does not know.</summary>
    public static Channel Get(db.DB ctx) => store.GetMeta(ctx, MetaKey) is { } v && Parse(v) is { } c ? c : Default;

    /// <summary>Keeps the channel in hub.db.</summary>
    public static void Set(db.DB ctx, Channel c)
    {
        if (Parse(c.Value ?? "") is null)
        {
            throw new GoError("チャネルは beta か stable です。");
        }
        store.SetMeta(ctx, MetaKey, c.Value!);
    }

    /// <summary>Where `gasho-hub install` leaves the channel for the Gasho server of dbFile to take in.</summary>
    public static string PendingFile(string dbFile) => filepath.Join(filepath.Dir(dbFile), "hub-release-channel");

    /// <summary>Leaves c for the Gasho server of dbFile to take in as it starts.</summary>
    public static void SetPending(string dbFile, Channel c)
    {
        if (Parse(c.Value ?? "") is null)
        {
            throw new GoError("GASHO_HUB_CHANNEL は beta か stable です。");
        }
        string file = PendingFile(dbFile);
        string dir = filepath.Dir(file);
        // os.MkdirAll(dir, 0o755) and os.WriteFile(file, ..., 0o644).
        if (OperatingSystem.IsWindows())
        {
            Directory.CreateDirectory(dir);
        }
        else
        {
            Directory.CreateDirectory(dir, UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.UserExecute |
                UnixFileMode.GroupRead | UnixFileMode.GroupExecute | UnixFileMode.OtherRead | UnixFileMode.OtherExecute);
        }
        var options = new FileStreamOptions { Mode = FileMode.Create, Access = FileAccess.Write };
        if (!OperatingSystem.IsWindows())
        {
            options.UnixCreateMode = UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.GroupRead | UnixFileMode.OtherRead;
        }
        using var stream = new FileStream(file, options);
        stream.Write(System.Text.Encoding.UTF8.GetBytes(c.Value + "\n"));
    }

    /// <summary>Keeps in hub.db the channel `gasho-hub install` left for dbFile's Gasho server, if it left one, and
    /// removes the file; the channel it took, or null for none. A file that names no channel is removed all the same.
    /// </summary>
    public static Channel? TakePending(db.DB ctx, string dbFile)
    {
        string file = PendingFile(dbFile);
        byte[] data;
        try
        {
            data = File.ReadAllBytes(file);
        }
        catch (Exception e) when (e is FileNotFoundException or DirectoryNotFoundException)
        {
            return null;
        }
        var c = Parse(strings.TrimSpace(System.Text.Encoding.UTF8.GetString(data)));
        if (c is { } taken)
        {
            Set(ctx, taken);
        }
        try
        {
            File.Delete(file);
        }
        catch (DirectoryNotFoundException)
        {
        }
        return c;
    }
}
