// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestEnvFilesReadAsNodeReadsThem(t *testing.T) {
	got := ParseEnv("A=1 # c\nexport B=\"x\\ny\" \nC='q#'\n D = sp \n#E=1\nF=`t`\nG\nH=\"one\ntwo\"\nI=2\n")
	want := [][2]string{{"A", "1"}, {"B", "x\ny"}, {"C", "q#"}, {"D", "sp"}, {"F", "t"}, {"H", "one\ntwo"}, {"I", "2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// apps/hub/test/service.test.ts:162 (4rtofl/Gasho.Legacy 3cbef57): hub.env is read into the environment, a value set in
// the shell wins, and only a file that is there but unreadable is reported. The environment is a map here.
func TestHubEnvIsReadAValueSetInTheShellWinsAndOnlyAFileThereButUnreadableIsReported(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "hub.env")
	if err := os.WriteFile(file, []byte("GASHO_TEST_FROM_FILE=file\nGASHO_TEST_SET=file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"GASHO_TEST_SET": "shell"}
	var said []string
	load := func(file string) {
		ReadEnvFile(file, func(k, v string) {
			if _, ok := env[k]; !ok {
				env[k] = v
			}
		}, func(s string) { said = append(said, s) })
	}
	load(file)
	if env["GASHO_TEST_FROM_FILE"] != "file" || env["GASHO_TEST_SET"] != "shell" {
		t.Fatalf("env: %v", env)
	}
	load(filepath.Join(dir, "none.env"))
	load(dir)
	if len(said) != 1 || !strings.HasPrefix(said[0], "could not read "+dir+": ") {
		t.Fatalf("said: %q", said)
	}

	of := func(pairs map[string]string) string { return EnvFile(func(k string) string { return pairs[k] }) }
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"GASHO_HUB_ENV": "off"}, ""},
		{map[string]string{"XDG_CONFIG_HOME": "/cfg"}, "/cfg/gasho/hub.env"},
		{map[string]string{"HOME": "/home/x"}, "/home/x/.config/gasho/hub.env"},
		{map[string]string{"GASHO_HUB_ENV": "/etc/gasho.env"}, "/etc/gasho.env"},
	} {
		if got := of(c.env); got != c.want {
			t.Errorf("%v: got %q, want %q", c.env, got, c.want)
		}
	}
}

func TestSettingsTakeTheTypeScriptDefaults(t *testing.T) {
	for _, name := range []string{"GASHO_HUB_PORT", "GASHO_HUB_HOST", "GASHO_DB", "GASHO_PLUGINS_DIR", "GASHO_PLUGIN_CACHE", "XDG_CACHE_HOME",
		"GASHO_PLUGIN_HOST", "GASHO_PLUGIN_HOST_CACHE", "GASHO_PLUGIN_DATA"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	t.Setenv("HOME", "/home/x")
	c, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "0.0.0.0" || c.Port != 7742 || c.DBFile != "/home/x/.local/share/gasho/hub.db" ||
		c.PluginsDir != "/home/x/.local/share/gasho/plugins" || c.PluginCacheDir != "/home/x/.cache/gasho/hub-plugins" {
		t.Fatalf("%+v", c)
	}
	// gasho-plugin-host (4rtofl/Gasho.Hub#335): the one beside gasho-hub, its own cache, and the hub parts' folders.
	if c.PluginHost != "" || c.PluginHostCacheDir != "/home/x/.cache/gasho/hub-plugin-host" || c.PluginDataDir != "/home/x/.local/share/gasho/hub-plugin-data" {
		t.Fatalf("gasho-plugin-host: %+v", c)
	}

	t.Setenv("GASHO_HUB_PORT", "77x")
	if _, err := FromEnv(); err == nil || err.Error() != "GASHO_HUB_PORT is not a port: 77x" {
		t.Fatalf("a port that is not one: %v", err)
	}
	t.Setenv("GASHO_HUB_PORT", "7741")
	t.Setenv("GASHO_HUB_HOST", "127.0.0.1")
	t.Setenv("GASHO_DB", "/tmp/x.db")
	if c, _ := FromEnv(); c.Port != 7741 || c.Host != "127.0.0.1" || c.DBFile != "/tmp/x.db" {
		t.Fatalf("%+v", c)
	}
}

// gasho-web's port (GASHO_WEB_PORT, 7740 when not set) and the origins added (GASHO_HUB_ALLOW_ORIGINS) are read into
// the pages allowed; a value that cannot be read stops start.
func TestTheScreensAllowedAreReadOfTheEnvironment(t *testing.T) {
	t.Setenv("GASHO_HUB_PORT", "7742")
	t.Setenv("GASHO_WEB_PORT", "")
	os.Unsetenv("GASHO_WEB_PORT")
	t.Setenv("GASHO_HUB_ALLOW_ORIGINS", "")
	cfg, err := FromEnv()
	if err != nil || cfg.Origins.WebPort != 7740 || cfg.Origins.Extra != nil {
		t.Fatalf("%+v %v", cfg.Origins, err)
	}
	t.Setenv("GASHO_WEB_PORT", "8000")
	t.Setenv("GASHO_HUB_ALLOW_ORIGINS", "https://gasho.example:8443")
	if cfg, err := FromEnv(); err != nil || cfg.Origins.WebPort != 8000 || !reflect.DeepEqual(cfg.Origins.Extra, []string{"https://gasho.example:8443"}) {
		t.Fatalf("%+v %v", cfg.Origins, err)
	}
	for name, value := range map[string]string{"GASHO_WEB_PORT": "x", "GASHO_HUB_ALLOW_ORIGINS": "gasho.example"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, value)
			if _, err := FromEnv(); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%v", err)
			}
		})
	}
}

// GASHO_STAGING=1, and only 1, says this Gasho server runs in the staging stage (4rtofl/Gasho.Epic#614).
func TestTheStagingStageIsGashoStagingOne(t *testing.T) {
	for v, want := range map[string]bool{"1": true, "": false, "0": false, "true": false} {
		t.Setenv("GASHO_STAGING", v)
		if c, err := FromEnv(); err != nil || c.Staging != want {
			t.Errorf("GASHO_STAGING=%q: %v %v", v, c.Staging, err)
		}
	}
	os.Unsetenv("GASHO_STAGING")
	if c, _ := FromEnv(); c.Staging {
		t.Error("not set: on")
	}
}
