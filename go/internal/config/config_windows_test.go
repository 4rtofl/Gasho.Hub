// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package config

import (
	"os"
	"testing"
)

var getenv = os.Getenv

func unset(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.Unsetenv(n); err != nil {
			t.Fatal(err)
		}
	}
}

// Gasho.Epic#1565: where gasho-hub's files are on Windows.
func TestTheFoldersOnWindows(t *testing.T) {
	for _, name := range []string{"GASHO_DB", "GASHO_PLUGINS_DIR", "GASHO_PLUGIN_CACHE", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "GASHO_HUB_ENV",
		"GASHO_PLUGIN_HOST_CACHE", "GASHO_PLUGIN_DATA"} {
		t.Setenv(name, "")
	}
	unset(t, "GASHO_DB", "GASHO_PLUGINS_DIR", "GASHO_PLUGIN_CACHE", "GASHO_PLUGIN_HOST_CACHE", "GASHO_PLUGIN_DATA")
	t.Setenv("HOME", `C:\elsewhere`)
	t.Setenv("USERPROFILE", `C:\Users\利用者 の`)
	t.Setenv("LOCALAPPDATA", `C:\Users\利用者 の\AppData\Local`)
	c, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	const gasho = `C:\Users\利用者 の\AppData\Local\gasho\`
	for got, want := range map[string]string{
		c.DBFile: gasho + "hub.db", c.PluginsDir: gasho + "plugins", c.PluginCacheDir: gasho + "hub-plugins",
		c.PluginHostCacheDir: gasho + "hub-plugin-host", c.PluginDataDir: gasho + "hub-plugin-data",
		EnvFile(getenv): `C:\Users\利用者 の\.config\gasho\hub.env`,
	} {
		if got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}
