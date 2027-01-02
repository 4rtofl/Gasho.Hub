// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package webport is gasho-hub in the place of gasho-web (4rtofl/Gasho.Epic#1020, Gasho.Hub#411): where the Gasho
// server is, told at /.well-known/gasho-hub as gasho-web did, on gasho-hub's own port and, once it is free, on
// gasho-web's (7740), which the gasho-daemons and the apps registered before gasho-hub moved to 7742 know. It reads
// gasho-web's own settings (web.env) for the port and the URL, and writes nothing of gasho-web's. It does not depend on
// Laravel Go.
package webport

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/origins"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

const (
	// WellKnownPath is where a gasho-daemon or an app asks where the Gasho server is.
	WellKnownPath = "/.well-known/gasho-hub"
	portEnv       = "GASHO_WEB_PORT"
	urlEnv        = "GASHO_HUB_URL"
)

// goos is the system gasho-web's service is for (a variable for the tests of both).
var goos = runtime.GOOS

// Settings are what is said of gasho-web's port and of the Gasho server's URL.
type Settings struct {
	// Port is gasho-web's port: 0 to leave it alone.
	Port int
	// URL is the Gasho server's, as gasho-daemons and apps reach it: "" when it is not said (HubURL).
	URL string
}

// Read reads the settings from the environment (hub.env is read into it), then from gasho-web's web.env, then the
// defaults. What is not a port or a URL is said (log) and let go. A URL of web.env in use is said too: it is lost when
// web.env is removed.
func Read(getenv func(string) string, log func(string)) Settings {
	webEnv := EnvFile(getenv)
	web := map[string]string{}
	if webEnv != "" {
		config.ReadEnvFile(webEnv, func(name, value string) { web[name] = value }, log)
	}
	s := Settings{Port: origins.DefaultWebPort}
	for _, value := range []string{getenv(portEnv), web[portEnv]} {
		if value == "" {
			continue
		}
		port, err := origins.ParsePort(value)
		if err == nil {
			s.Port = port
			break
		}
		log(err.Error())
	}
	for i, value := range []string{getenv(urlEnv), web[urlEnv]} {
		hub, err := ParseURL(value)
		if err != nil {
			log(err.Error())
			continue
		}
		if hub == "" {
			continue
		}
		s.URL = hub
		if i == 1 {
			log(fmt.Sprintf("the Gasho server's URL is %s, by %s of %s; write it in hub.env before removing web.env", hub, urlEnv, webEnv))
		}
		break
	}
	return s
}

// EnvFile is gasho-web's web.env, as gasho-web finds it: GASHO_WEB_ENV, or $XDG_CONFIG_HOME/gasho/web.env
// (~/.config/gasho/web.env); "" for GASHO_WEB_ENV=off.
func EnvFile(getenv func(string) string) string {
	switch v := getenv("GASHO_WEB_ENV"); v {
	case "off":
		return ""
	case "":
		return filepath.Join(configDir(getenv), "gasho", "web.env")
	default:
		return v
	}
}

func configDir(getenv func(string) string) string {
	if dir := getenv("XDG_CONFIG_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(sys.Home(getenv), ".config")
}

// Installed says whether gasho-web is on this machine: its program (`current` of its layout: GASHO_WEB_HOME, or
// $XDG_DATA_HOME/gasho/web), or the file of its service.
func Installed(getenv func(string) string) bool {
	root := getenv("GASHO_WEB_HOME")
	if root == "" {
		data := getenv("XDG_DATA_HOME")
		if data == "" {
			data = filepath.Join(sys.Home(getenv), ".local", "share")
		}
		root = filepath.Join(data, "gasho", "web")
	}
	service := filepath.Join(configDir(getenv), "systemd", "user", "gasho-web.service")
	if goos == "darwin" {
		service = filepath.Join(sys.Home(getenv), "Library", "LaunchAgents", "local.gasho.web.plist")
	}
	for _, file := range []string{filepath.Join(root, "current", "gasho-web"), service} {
		if _, err := os.Stat(file); err == nil {
			return true
		}
	}
	return false
}

// ParseURL checks a GASHO_HUB_URL as gasho-web does: "" (not set), or an http(s) URL with a host and no more than a
// path, given back without a trailing slash.
func ParseURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%s is not an http(s) URL of the Gasho server: %s", urlEnv, value)
	}
	return strings.TrimRight(value, "/"), nil
}

// HubURL is the Gasho server for a request whose Host is host: URL when it is said, else that host name on port, over
// http. A Host that is no host name gives 127.0.0.1.
func (s Settings) HubURL(host string, port int) string {
	if s.URL != "" {
		return s.URL
	}
	name := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		name = h
	} else {
		name = strings.TrimSuffix(strings.TrimPrefix(name, "["), "]")
	}
	if !plainHostName(name) {
		name = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(name, strconv.Itoa(port))
}

// plainHostName says whether s may stand as the host of a URL as it is: an IP address, or letters, digits, '-', '.'
// and '_' (a name, as a browser sends it in Host).
func plainHostName(s string) bool {
	if net.ParseIP(s) != nil {
		return true
	}
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_')
	})
}

// WellKnown answers WellKnownPath with the Gasho server's URL for the request's Host (hubURL), as gasho-web did:
// {"hub": "<url>"}. Any other path is next's.
func WellKnown(hubURL func(host string) string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != WellKnownPath {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_ = json.NewEncoder(w).Encode(map[string]string{"hub": hubURL(r.Host)})
	})
}

// ofTheHub are the paths the Gasho server answers on its own port alone.
var ofTheHub = []string{"/api/", "/ws/", "/media/", "/plugins/"}

// Only answers 404 to a request for what the Gasho server has on its own port alone (its API, its WebSockets, its
// files), so that on gasho-web's port there is next only.
func Only(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub := r.Header.Values("Upgrade") != nil
		for _, prefix := range ofTheHub {
			hub = hub || strings.HasPrefix(r.URL.Path, prefix)
		}
		if hub {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}
