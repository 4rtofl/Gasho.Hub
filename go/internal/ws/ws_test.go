package ws

import "testing"

func TestOriginsAsNewURLReadsTheirHost(t *testing.T) {
	for origin, want := range map[string]string{
		"http://evil.example":      "evil.example",
		"http://127.0.0.1:7740":    "127.0.0.1:7740",
		"https://Host:443/x":       "host",
		"http://user@host:80":      "host",
		"https://[::1]:443":        "[::1]",
		"ftp://host:21":            "host:21",
		"http://gasho.local:8080/": "gasho.local:8080",
	} {
		if got, ok := URLHost(origin); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", origin, got, ok, want)
		}
	}
	for _, origin := range []string{"nonsense", "://host", "http://", "h t://host"} {
		if got, ok := URLHost(origin); ok {
			t.Errorf("%s: %q", origin, got)
		}
	}
}
