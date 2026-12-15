// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package beta is the Beta features of Gasho (4rtofl/Gasho.Epic#262): the list of them (features.json, the one place
// they are defined), the On/Off the person chose for each (hub.db, beta_features: the same on every device), and
// whether each is enabled, as the Gasho server decides it and tells the screens and the gasho-daemons (package relay,
// docs/beta-features.md).
//
// A feature is enabled only on the Beta channel, when it is On (its default while the person has not chosen), and when
// every part it requires is there: the part is at least the version the list asks for, and says it knows the feature's
// id. The screen (web) is judged page by page, with what each page said; gasho-daemon, over every gasho-daemon
// connected (and one at least must be).
//
// The choices of ids the list does not have are kept: a newer or an older Gasho server, run on the same hub.db, may
// have them.

namespace Gasho.Hub.Beta;

using Gasho.Hub.Db;

public static partial class beta
{
    /// <summary>The part of Gasho that is the screen.</summary>
    public const string Web = "web";

    /// <summary>The part of Gasho that is gasho-daemon.</summary>
    public const string Daemon = "daemon";

    /// <summary>The parts, in the order the missing ones are told.</summary>
    public static readonly List<string> Parts = [Web, Daemon];

    /// <summary>A feature on trial (the label beta of 4rtofl/Gasho.Epic#263).</summary>
    public const string Trial = "trial";

    /// <summary>A feature on trial again (the label beta:iterate).</summary>
    public const string Iterate = "iterate";

    /// <summary>A concluded feature that became part of Gasho (beta:ga).</summary>
    public const string GA = "ga";

    /// <summary>A concluded feature that became a plugin (beta:plugin).</summary>
    public const string Plugin = "plugin";

    /// <summary>A concluded feature that was dropped (beta:drop).</summary>
    public const string Drop = "drop";

    /// <summary>The Beta channel (4rtofl/Gasho.Epic#261): Beta features are enabled on it only.</summary>
    public const string ChannelBeta = "beta";

    /// <summary>The Stable channel.</summary>
    public const string ChannelStable = "stable";

    /// <summary>Why a part is missing: older than the version needed, or it did not say its version.</summary>
    public const string TooOld = "version";

    /// <summary>Why a part is missing: new enough, but it does not say it knows the feature.</summary>
    public const string Undeclared = "undeclared";

    /// <summary>Why a part is missing: no gasho-daemon is connected.</summary>
    public const string Offline = "offline";

    /// <summary>A Beta feature on trial.</summary>
    public record struct Feature
    {
        /// <summary>Its id (json: id).</summary>
        public string ID { get; set; }

        /// <summary>Its name (json: name).</summary>
        public string Name { get; set; }

        /// <summary>What it does (json: description).</summary>
        public string Description { get; set; }

        /// <summary>The Issue of Gasho.Epic it came from ("4rtofl/Gasho.Epic#262").</summary>
        public string Epic { get; set; }

        /// <summary>The Issue where it is judged: absent ("") until 4rtofl/Gasho.Epic#263's flow makes it.</summary>
        public string Judge { get; set; }

        /// <summary>Trial or Iterate (json: status).</summary>
        public string Status { get; set; }

        /// <summary>Whether it is On while the person has not chosen.</summary>
        public bool Default { get; set; }

        /// <summary>The least version of each part it needs (Web, Daemon); a part not there is not needed.</summary>
        public Dictionary<string, string> Requires { get; set; }
    }

    /// <summary>A Beta feature whose trial is over: what became of it, and why.</summary>
    public record struct Concluded
    {
        /// <summary>Its id (json: id).</summary>
        public string ID { get; set; }

        /// <summary>Its name (json: name).</summary>
        public string Name { get; set; }

        /// <summary>What it did (json: description).</summary>
        public string Description { get; set; }

        /// <summary>The Issue of Gasho.Epic it came from.</summary>
        public string Epic { get; set; }

        /// <summary>The Issue where it was judged ("" for none).</summary>
        public string Judge { get; set; }

        /// <summary>GA, Plugin or Drop.</summary>
        public string Result { get; set; }

        /// <summary>Why.</summary>
        public string Reason { get; set; }

        /// <summary>The id of the plugin it became (Result Plugin); "" for none.</summary>
        public string Plugin { get; set; }
    }

    /// <summary>The list of features.json.</summary>
    public record struct List
    {
        /// <summary>The features on trial.</summary>
        public List<Feature> Features { get; set; }

        /// <summary>The features whose trial is over.</summary>
        public List<Concluded> Concluded { get; set; }

        /// <summary>The feature on trial with this id; null for none.</summary>
        public readonly Feature? Find(string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

        /// <summary>The features of l as they are in s.</summary>
        public readonly Info States(Situation s) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

        /// <summary>The ids of the features enabled in s.</summary>
        public readonly List<string> Enabled(Situation s) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");
    }

    /// <summary>The list this Gasho server was built with (features.json).</summary>
    public static List Defined => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Whether s may be the id of a feature: a-z first, then a-z, 0-9 and -, up to 64.</summary>
    public static bool IsID(string s) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Reads a list, and refuses one that is not right: unknown fields, an id twice (on trial or concluded), a
    /// state, result, part or version it does not know.</summary>
    public static List Parse(byte[] data) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Whether version (x.y.z; anything after a - or a + is not looked at) is want or newer. A version that is
    /// not x.y.z is not.</summary>
    public static bool AtLeast(string version, string want) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>The On/Off the person chose, by id: those of ids the list does not have too.</summary>
    public static Dictionary<string, bool> Choices(db.DB ctx) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>Keeps the On/Off chosen for id; null forgets it (back to the default).</summary>
    public static void Choose(db.DB ctx, string id, bool? on) => throw new NotImplementedException("4rtofl/Gasho.Hub#209");

    /// <summary>What a part (a page of the screen, a gasho-daemon) said of itself.</summary>
    public record struct Part
    {
        /// <summary>Its version ("" when it did not say).</summary>
        public string Version { get; set; }

        /// <summary>The ids of the Beta features it knows; null when it did not say any (an older part).</summary>
        public List<string>? Features { get; set; }
    }

    /// <summary>A connected gasho-daemon.</summary>
    public record struct DaemonPart
    {
        /// <summary>What it said of itself (embedded in Go: its fields are promoted).</summary>
        public Part Part { get; set; }

        /// <summary>The working server's id.</summary>
        public string Machine { get; set; }

        /// <summary>The working server's name.</summary>
        public string Name { get; set; }
    }

    /// <summary>What whether a feature is enabled depends on.</summary>
    public record struct Situation
    {
        /// <summary>The release channel (ChannelBeta, ChannelStable).</summary>
        public string Channel { get; set; }

        /// <summary>The On/Off the person chose, by id.</summary>
        public Dictionary<string, bool> Choices { get; set; }

        /// <summary>The page it is decided for; null decides it without the screen (for the gasho-daemons).</summary>
        public Part? Web { get; set; }

        /// <summary>The gasho-daemons connected.</summary>
        public List<DaemonPart> Daemons { get; set; }
    }

    /// <summary>A part a feature lacks.</summary>
    public record struct Missing
    {
        /// <summary>The part (Web, Daemon).</summary>
        public string Part { get; set; }

        /// <summary>The version it needs.</summary>
        public string Need { get; set; }

        /// <summary>Why it is missing (TooOld, Undeclared, Offline).</summary>
        public string Reason { get; set; }

        /// <summary>The version it has, when it said one.</summary>
        public string Have { get; set; }

        /// <summary>The working server whose gasho-daemon it is.</summary>
        public string Machine { get; set; }

        /// <summary>The name of the working server whose gasho-daemon it is.</summary>
        public string Name { get; set; }
    }

    /// <summary>A feature on trial as it is now.</summary>
    public record struct State
    {
        /// <summary>The feature (embedded in Go: its fields are promoted, and written in the same JSON object).</summary>
        public Feature Feature { get; set; }

        /// <summary>The person's choice, else the default.</summary>
        public bool On { get; set; }

        /// <summary>Whether the person chose.</summary>
        public bool Chosen { get; set; }

        /// <summary>On the Beta channel, On, and nothing Missing.</summary>
        public bool Enabled { get; set; }

        /// <summary>The parts it lacks.</summary>
        public List<Missing> Missing { get; set; }
    }

    /// <summary>What the screens are told.</summary>
    public record struct Info
    {
        /// <summary>The release channel.</summary>
        public string Channel { get; set; }

        /// <summary>The features on trial, as they are.</summary>
        public List<State> Features { get; set; }

        /// <summary>The features whose trial is over.</summary>
        public List<Concluded> Concluded { get; set; }
    }
}
