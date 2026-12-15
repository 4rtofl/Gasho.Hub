// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package config is gasho-hub's settings: the environment variables of the Go gasho-hub (go/internal/config), with the
// same defaults.

namespace Gasho.Hub.Config;

using Gasho.Hub.Origins;

public static class config
{
    /// <summary>The Gasho server's port when GASHO_HUB_PORT is not set: 7742 since gasho-web serves the screen on 7740
    /// (4rtofl/Gasho.Epic#4; 7741 is gasho-daemon's for Claude Code's hooks).</summary>
    public const int DefaultPort = 7742;

    /// <summary>What `start` serves with.</summary>
    public record struct Config
    {
        /// <summary>A Config of Go's zero value: its strings empty, not null.</summary>
        public Config()
        {
        }

        public string Host { get; set; } = "";

        public int Port { get; set; }

        /// <summary>GASHO_ALLOW_NETS as it is written.</summary>
        public string AllowNets { get; set; } = "";

        /// <summary>hub.db (GASHO_DB).</summary>
        public string DBFile { get; set; } = "";

        /// <summary>Holds the installed plugins, one folder (or link) each (GASHO_PLUGINS_DIR).</summary>
        public string PluginsDir { get; set; } = "";

        /// <summary>Holds the checked versions of the plugins, served from there (GASHO_PLUGIN_CACHE).</summary>
        public string PluginCacheDir { get; set; } = "";

        /// <summary>Which pages may use gasho-hub from a browser: gasho-web's port (GASHO_WEB_PORT) and the origins
        /// added (GASHO_HUB_ALLOW_ORIGINS), beside gasho-hub's own.</summary>
        public origins.Policy Origins { get; set; }

        /// <summary>GASHO_STAGING=1: this Gasho server runs in the staging stage of an Epic's PR (4rtofl/Gasho.Epic#614),
        /// and answers GET /staging/idle.</summary>
        public bool Staging { get; set; }
    }

    /// <summary>Reads the settings from the environment. Fails when GASHO_HUB_PORT or GASHO_WEB_PORT is not a port, or
    /// GASHO_HUB_ALLOW_ORIGINS has what is not an origin.</summary>
    public static Config FromEnv()
    {
        int port = DefaultPort;
        if (os.LookupEnv("GASHO_HUB_PORT") is { } p)
        {
            port = (int?)strconv.ParseUint(p, 16) ?? throw new GoError($"GASHO_HUB_PORT is not a port: {p}");
        }
        var policy = new origins.Policy { WebPort = origins.DefaultWebPort };
        if (os.LookupEnv("GASHO_WEB_PORT") is { } w)
        {
            policy.WebPort = origins.ParsePort(w);
        }
        policy.Extra = origins.Parse(os.Getenv("GASHO_HUB_ALLOW_ORIGINS"));
        // Listens on the LAN by default; which source addresses are served is GASHO_ALLOW_NETS's to say.
        string host = os.LookupEnv("GASHO_HUB_HOST") ?? "0.0.0.0";
        return new Config
        {
            Host = host,
            Port = port,
            AllowNets = os.Getenv("GASHO_ALLOW_NETS"),
            DBFile = DBFile(),
            PluginsDir = PluginsDir(),
            PluginCacheDir = PluginCacheDir(),
            Origins = policy,
            Staging = os.Getenv("GASHO_STAGING") == "1",
        };
    }

    static string home() => os.Getenv("HOME");

    /// <summary>~/.local/share/gasho, where gasho-hub keeps its database.</summary>
    static string dataDir() => filepath.Join(home(), ".local", "share", "gasho");

    /// <summary>GASHO_DB, or ~/.local/share/gasho/hub.db.</summary>
    public static string DBFile() => os.LookupEnv("GASHO_DB") ?? filepath.Join(dataDir(), "hub.db");

    /// <summary>GASHO_PLUGINS_DIR, or ~/.local/share/gasho/plugins.</summary>
    public static string PluginsDir() => os.LookupEnv("GASHO_PLUGINS_DIR") ?? filepath.Join(dataDir(), "plugins");

    /// <summary>GASHO_PLUGIN_CACHE, or $XDG_CACHE_HOME/gasho/hub-plugins (~/.cache/gasho/hub-plugins).</summary>
    public static string PluginCacheDir()
    {
        if (os.LookupEnv("GASHO_PLUGIN_CACHE") is { } d)
        {
            return d;
        }
        string cache = os.Getenv("XDG_CACHE_HOME");
        if (cache == "")
        {
            cache = filepath.Join(home(), ".cache");
        }
        return filepath.Join(cache, "gasho", "hub-plugins");
    }

    /// <summary>hub.env, the Gasho server's own settings (GASHO_HUB_PORT and the like): GASHO_HUB_ENV, or
    /// $XDG_CONFIG_HOME/gasho/hub.env (~/.config/gasho/hub.env); "" for GASHO_HUB_ENV=off.</summary>
    public static string EnvFile(Func<string, string> getenv)
    {
        switch (getenv("GASHO_HUB_ENV"))
        {
            case "off":
                return "";
            case "":
                break;
            case var v:
                return v;
        }
        string config = getenv("XDG_CONFIG_HOME");
        if (config == "")
        {
            config = filepath.Join(getenv("HOME"), ".config");
        }
        return filepath.Join(config, "gasho", "hub.env");
    }

    /// <summary>Reads hub.env into the environment; a value set already (in the shell) wins. One that is there but cannot
    /// be read is said on standard error. Called first, before anything reads the environment.</summary>
    public static void LoadEnvFile()
    {
        string file = EnvFile(os.Getenv);
        if (file == "")
        {
            return;
        }
        ReadEnvFile(file, (name, value) =>
        {
            if (os.LookupEnv(name) is null)
            {
                os.Setenv(name, value);
            }
        }, said => Console.Error.Write(said + "\n"));
    }

    /// <summary>Reads the env file `file`, giving each name and value to set; what cannot be read is given to say, but
    /// for a file that is not there (or may not be read: Node.js's loadEnvFile says ENOENT for it too, and the
    /// TypeScript gasho-hub says nothing of either).</summary>
    public static void ReadEnvFile(string file, Action<string, string> set, Action<string> say)
    {
        byte[] data;
        try
        {
            if (Directory.Exists(file))
            {
                say($"could not read {file}: Contents of '{file}' should be a valid string.");
                return;
            }
            data = File.ReadAllBytes(file);
        }
        catch (Exception e) when (e is FileNotFoundException or DirectoryNotFoundException or UnauthorizedAccessException)
        {
            return;
        }
        catch (IOException e)
        {
            say($"could not read {file}: {fmt.V(e)}");
            return;
        }
        foreach (var (k, v) in ParseEnv(utf8.Decode(data)))
        {
            set(k, v);
        }
    }

    /// <summary>Reads the names and values of an env file, as Node.js's process.loadEnvFile reads one: NAME=value per
    /// line, `export` before it, # comments, and values in single, double or back quotes; a double-quoted value may span
    /// lines and take \n.</summary>
    public static List<(string Name, string Value)> ParseEnv(string text)
    {
        var output = new List<(string, string)>();
        string rest = text;
        while (rest != "")
        {
            var (line, after, _) = strings.Cut(rest, "\n");
            rest = after;
            line = strings.TrimSpace(line);
            line = strings.TrimPrefix(line, "export ");
            if (line == "" || line.StartsWith('#'))
            {
                continue;
            }
            var (key, value, ok) = strings.Cut(line, "=");
            if (!ok)
            {
                continue;
            }
            key = strings.TrimSpace(key);
            if (key == "")
            {
                continue;
            }
            value = value.TrimStart();
            if (value != "" && "\"'`".Contains(value[0], StringComparison.Ordinal))
            {
                string q = value[..1];
                string body = value[1..];
                string unquote(string v) => q == "\"" ? v.Replace("\\n", "\n", StringComparison.Ordinal) : v;
                int end = body.IndexOf(q, StringComparison.Ordinal);
                if (end >= 0)
                {
                    output.Add((key, unquote(body[..end])));
                    continue;
                }
                // Its end is on a later line.
                string joined = body + "\n" + rest;
                end = joined.IndexOf(q, StringComparison.Ordinal);
                if (end >= 0)
                {
                    output.Add((key, unquote(joined[..end])));
                    (_, rest, _) = strings.Cut(joined[(end + 1)..], "\n");
                    continue;
                }
            }
            (value, _, _) = strings.Cut(value, "#");
            output.Add((key, strings.TrimSpace(value)));
        }
        return output;
    }
}
