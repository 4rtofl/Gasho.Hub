// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/config/config_test.go.

namespace Gasho.Hub.Tests.Config;

using Gasho.Hub.Config;

[Collection(EnvCollection.Name)]
public sealed class ConfigTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    [Fact]
    public void TestEnvFilesReadAsNodeReadsThem()
    {
        var got = config.ParseEnv("A=1 # c\nexport B=\"x\\ny\" \nC='q#'\n D = sp \n#E=1\nF=`t`\nG\nH=\"one\ntwo\"\nI=2\n");
        (string, string)[] want = [("A", "1"), ("B", "x\ny"), ("C", "q#"), ("D", "sp"), ("F", "t"), ("H", "one\ntwo"), ("I", "2")];
        Assert.Equal(want, got);
    }

    // apps/hub/test/service.test.ts:162 (4rtofl/Gasho.Legacy 3cbef57): hub.env is read into the environment, a value
    // set in the shell wins, and only a file that is there but unreadable is reported. The environment is a map here.
    [Fact]
    public void TestHubEnvIsReadAValueSetInTheShellWinsAndOnlyAFileThereButUnreadableIsReported()
    {
        string dir = t.TempDir();
        string file = Path.Combine(dir, "hub.env");
        File.WriteAllText(file, "GASHO_TEST_FROM_FILE=file\nGASHO_TEST_SET=file\n");
        var env = new Dictionary<string, string> { ["GASHO_TEST_SET"] = "shell" };
        var said = new List<string>();
        void load(string file) => config.ReadEnvFile(file, (k, v) => env.TryAdd(k, v), said.Add);
        load(file);
        Assert.Equal("file", env["GASHO_TEST_FROM_FILE"]);
        Assert.Equal("shell", env["GASHO_TEST_SET"]);
        load(Path.Combine(dir, "none.env"));
        load(dir);
        Assert.Single(said);
        Assert.StartsWith("could not read " + dir + ": ", said[0], StringComparison.Ordinal);

        string of(Dictionary<string, string> pairs) => config.EnvFile(k => pairs.GetValueOrDefault(k) ?? "");
        foreach (var (pairs, want) in new (Dictionary<string, string>, string)[]
        {
            (new() { ["GASHO_HUB_ENV"] = "off" }, ""),
            (new() { ["XDG_CONFIG_HOME"] = "/cfg" }, "/cfg/gasho/hub.env"),
            (new() { ["HOME"] = "/home/x" }, "/home/x/.config/gasho/hub.env"),
            (new() { ["GASHO_HUB_ENV"] = "/etc/gasho.env" }, "/etc/gasho.env"),
        })
        {
            Assert.Equal(want, of(pairs));
        }
    }

    [Fact]
    public void TestSettingsTakeTheTypeScriptDefaults()
    {
        foreach (var name in (string[])["GASHO_HUB_PORT", "GASHO_HUB_HOST", "GASHO_DB", "GASHO_PLUGINS_DIR", "GASHO_PLUGIN_CACHE", "XDG_CACHE_HOME"])
        {
            t.Setenv(name, null);
        }
        t.Setenv("HOME", "/home/x");
        var c = config.FromEnv();
        Assert.Equal("0.0.0.0", c.Host);
        Assert.Equal(7742, c.Port);
        Assert.Equal("/home/x/.local/share/gasho/hub.db", c.DBFile);
        Assert.Equal("/home/x/.local/share/gasho/plugins", c.PluginsDir);
        Assert.Equal("/home/x/.cache/gasho/hub-plugins", c.PluginCacheDir);

        t.Setenv("GASHO_HUB_PORT", "77x");
        Assert.Equal("GASHO_HUB_PORT is not a port: 77x", Assert.Throws<GoError>(() => config.FromEnv()).Message);
        t.Setenv("GASHO_HUB_PORT", "7741");
        t.Setenv("GASHO_HUB_HOST", "127.0.0.1");
        t.Setenv("GASHO_DB", "/tmp/x.db");
        c = config.FromEnv();
        Assert.Equal(7741, c.Port);
        Assert.Equal("127.0.0.1", c.Host);
        Assert.Equal("/tmp/x.db", c.DBFile);
    }

    // gasho-web's port (GASHO_WEB_PORT, 7740 when not set) and the origins added (GASHO_HUB_ALLOW_ORIGINS) are read into
    // the pages allowed; a value that cannot be read stops start.
    [Fact]
    public void TestTheScreensAllowedAreReadOfTheEnvironment()
    {
        t.Setenv("GASHO_HUB_PORT", "7742");
        t.Setenv("GASHO_WEB_PORT", null);
        t.Setenv("GASHO_HUB_ALLOW_ORIGINS", "");
        var cfg = config.FromEnv();
        Assert.Equal(7740, cfg.Origins.WebPort);
        Assert.Null(cfg.Origins.Extra);
        t.Setenv("GASHO_WEB_PORT", "8000");
        t.Setenv("GASHO_HUB_ALLOW_ORIGINS", "https://gasho.example:8443");
        cfg = config.FromEnv();
        Assert.Equal(8000, cfg.Origins.WebPort);
        Assert.Equal(["https://gasho.example:8443"], cfg.Origins.Extra!);
        foreach (var (name, value) in new Dictionary<string, string> { ["GASHO_WEB_PORT"] = "x", ["GASHO_HUB_ALLOW_ORIGINS"] = "gasho.example" })
        {
            using var sub = new T();
            sub.Setenv(name, value);
            Assert.Contains(name, Assert.Throws<GoError>(() => config.FromEnv()).Message, StringComparison.Ordinal);
        }
    }

    // GASHO_STAGING=1, and only 1, says this Gasho server runs in the staging stage (4rtofl/Gasho.Epic#614).
    [Fact]
    public void TestTheStagingStageIsGashoStagingOne()
    {
        foreach (var (v, want) in new Dictionary<string, bool> { ["1"] = true, [""] = false, ["0"] = false, ["true"] = false })
        {
            t.Setenv("GASHO_STAGING", v);
            Assert.Equal(want, config.FromEnv().Staging);
        }
        t.Setenv("GASHO_STAGING", null);
        Assert.False(config.FromEnv().Staging);
    }
}
