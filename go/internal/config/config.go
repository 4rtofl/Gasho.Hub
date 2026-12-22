// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package config is gasho-hub's settings: the environment variables of the TypeScript gasho-hub (4rtofl/Gasho.Legacy
// 3cbef57, apps/hub/src/config.ts), with the same defaults, as the Rust gasho-hub reads them (src/config.rs). It does
// not depend on Laravel Go.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"github.com/4rtofl/Gasho.Hub/go/internal/origins"
)

// DefaultPort is the Gasho server's port when GASHO_HUB_PORT is not set: 7742 since gasho-web serves the screen on
// 7740, the port the Gasho server had before (4rtofl/Gasho.Epic#4; 7741 is gasho-daemon's for Claude Code's hooks).
const DefaultPort = 7742

// Config is what `start` serves with.
type Config struct {
	Host string
	Port int
	// AllowNets is GASHO_ALLOW_NETS as it is written (who may connect is checked in a later step of Gasho.Hub#13).
	AllowNets string
	// DBFile is hub.db (GASHO_DB).
	DBFile string
	// PluginsDir holds the installed plugins, one folder (or link) each (GASHO_PLUGINS_DIR).
	PluginsDir string
	// PluginCacheDir holds the checked versions of the plugins, served from there (GASHO_PLUGIN_CACHE).
	PluginCacheDir string
	// PluginHost is gasho-plugin-host, which runs the plugins' hub parts (GASHO_PLUGIN_HOST): "" for the one beside
	// gasho-hub.
	PluginHost string
	// PluginHostCacheDir is where gasho-plugin-host keeps the compiled components (GASHO_PLUGIN_HOST_CACHE).
	PluginHostCacheDir string
	// PluginDataDir holds the hub parts' own folders, one per plugin (GASHO_PLUGIN_DATA).
	PluginDataDir string
	// Origins is which pages may use gasho-hub from a browser: gasho-web's port (GASHO_WEB_PORT) and the origins
	// added (GASHO_HUB_ALLOW_ORIGINS), beside gasho-hub's own.
	Origins origins.Policy
	// Staging is GASHO_STAGING=1: this Gasho server runs in the staging stage of an Epic's PR (4rtofl/Gasho.Epic#614),
	// and answers GET /staging/idle (docs/staging.md).
	Staging bool
}

// FromEnv reads the settings from the environment. It fails when GASHO_HUB_PORT or GASHO_WEB_PORT is not a port, or
// GASHO_HUB_ALLOW_ORIGINS has what is not an origin.
func FromEnv() (Config, error) {
	port := DefaultPort
	if p, ok := os.LookupEnv("GASHO_HUB_PORT"); ok {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil {
			return Config{}, fmt.Errorf("GASHO_HUB_PORT is not a port: %s", p)
		}
		port = int(n)
	}
	policy := origins.Policy{WebPort: origins.DefaultWebPort}
	if p, ok := os.LookupEnv("GASHO_WEB_PORT"); ok {
		n, err := origins.ParsePort(p)
		if err != nil {
			return Config{}, err
		}
		policy.WebPort = n
	}
	extra, err := origins.Parse(os.Getenv("GASHO_HUB_ALLOW_ORIGINS"))
	if err != nil {
		return Config{}, err
	}
	policy.Extra = extra
	host, ok := os.LookupEnv("GASHO_HUB_HOST")
	if !ok {
		// Listens on the LAN by default; which source addresses are served is GASHO_ALLOW_NETS's to say.
		host = "0.0.0.0"
	}
	return Config{
		Host:           host,
		Port:           port,
		AllowNets:      os.Getenv("GASHO_ALLOW_NETS"),
		DBFile:         DBFile(),
		PluginsDir:     PluginsDir(),
		PluginCacheDir: PluginCacheDir(),
		PluginHost:     os.Getenv("GASHO_PLUGIN_HOST"),
		// Its own: the components it compiles are not the checked versions the Gasho server serves.
		PluginHostCacheDir: cacheDir("GASHO_PLUGIN_HOST_CACHE", "hub-plugin-host"),
		PluginDataDir:      envOr("GASHO_PLUGIN_DATA", filepath.Join(dataDir(), "hub-plugin-data")),
		Origins:            policy,
		Staging:            os.Getenv("GASHO_STAGING") == "1",
	}, nil
}

func home() string { return os.Getenv("HOME") }

// dataDir is ~/.local/share/gasho, where the TypeScript gasho-hub keeps its database.
func dataDir() string { return filepath.Join(home(), ".local", "share", "gasho") }

// DBFile is GASHO_DB, or ~/.local/share/gasho/hub.db.
func DBFile() string {
	if f, ok := os.LookupEnv("GASHO_DB"); ok {
		return f
	}
	return filepath.Join(dataDir(), "hub.db")
}

// PluginsDir is GASHO_PLUGINS_DIR, or ~/.local/share/gasho/plugins.
func PluginsDir() string {
	if d, ok := os.LookupEnv("GASHO_PLUGINS_DIR"); ok {
		return d
	}
	return filepath.Join(dataDir(), "plugins")
}

// PluginCacheDir is GASHO_PLUGIN_CACHE, or $XDG_CACHE_HOME/gasho/hub-plugins (~/.cache/gasho/hub-plugins).
func PluginCacheDir() string { return cacheDir("GASHO_PLUGIN_CACHE", "hub-plugins") }

// cacheDir is the variable env, or $XDG_CACHE_HOME/gasho/<name> (~/.cache/gasho/<name>).
func cacheDir(env, name string) string {
	if d, ok := os.LookupEnv(env); ok {
		return d
	}
	cache := os.Getenv("XDG_CACHE_HOME")
	if cache == "" {
		cache = filepath.Join(home(), ".cache")
	}
	return filepath.Join(cache, "gasho", name)
}

// envOr is the variable env, or or when it is not set.
func envOr(env, or string) string {
	if v, ok := os.LookupEnv(env); ok {
		return v
	}
	return or
}

// EnvFile is hub.env, the Gasho server's own settings (GASHO_HUB_PORT and the like): GASHO_HUB_ENV, or
// $XDG_CONFIG_HOME/gasho/hub.env (~/.config/gasho/hub.env); "" for GASHO_HUB_ENV=off.
func EnvFile(getenv func(string) string) string {
	switch v := getenv("GASHO_HUB_ENV"); v {
	case "off":
		return ""
	case "":
	default:
		return v
	}
	config := getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(getenv("HOME"), ".config")
	}
	return filepath.Join(config, "gasho", "hub.env")
}

// LoadEnvFile reads hub.env into the environment; a value set already (in the shell) wins. One that is there but
// cannot be read is said on standard error. Called first, before anything reads the environment.
func LoadEnvFile() {
	file := EnvFile(os.Getenv)
	if file == "" {
		return
	}
	ReadEnvFile(file, func(name, value string) {
		if _, set := os.LookupEnv(name); !set {
			_ = os.Setenv(name, value)
		}
	}, func(said string) { fmt.Fprintln(os.Stderr, said) })
}

// ReadEnvFile reads the env file `file`, giving each name and value to set; what cannot be read is given to say, but
// for a file that is not there.
func ReadEnvFile(file string, set func(name, value string), say func(string)) {
	data, err := os.ReadFile(file)
	switch {
	case err == nil:
	// Node.js's loadEnvFile says ENOENT for a file it may not read, too, and the TypeScript gasho-hub says nothing
	// of either.
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission):
		return
	case errors.Is(err, syscall.EISDIR):
		say(fmt.Sprintf("could not read %[1]s: Contents of '%[1]s' should be a valid string.", file))
		return
	default:
		say(fmt.Sprintf("could not read %s: %v", file, err))
		return
	}
	for _, kv := range ParseEnv(strings.ToValidUTF8(string(data), "�")) {
		set(kv[0], kv[1])
	}
}

// ParseEnv reads the names and values of an env file, as Node.js's process.loadEnvFile reads one: NAME=value per
// line, `export` before it, # comments, and values in single, double or back quotes; a double-quoted value may span
// lines and take \n.
func ParseEnv(text string) [][2]string {
	var out [][2]string
	rest := text
	for rest != "" {
		line, after, _ := strings.Cut(rest, "\n")
		rest = after
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "export ")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		value = strings.TrimLeftFunc(value, unicode.IsSpace)
		if value != "" && strings.ContainsRune("\"'`", rune(value[0])) {
			q := value[:1]
			body := value[1:]
			unquote := func(v string) string {
				if q == `"` {
					return strings.ReplaceAll(v, `\n`, "\n")
				}
				return v
			}
			if end := strings.Index(body, q); end >= 0 {
				out = append(out, [2]string{key, unquote(body[:end])})
				continue
			}
			// Its end is on a later line.
			joined := body + "\n" + rest
			if end := strings.Index(joined, q); end >= 0 {
				out = append(out, [2]string{key, unquote(joined[:end])})
				_, rest, _ = strings.Cut(joined[end+1:], "\n")
				continue
			}
		}
		value, _, _ = strings.Cut(value, "#")
		out = append(out, [2]string{key, strings.TrimSpace(value)})
	}
	return out
}
