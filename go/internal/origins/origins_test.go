// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package origins

import (
	"reflect"
	"testing"
)

func TestWhichPagesAreAllowed(t *testing.T) {
	p := Policy{WebPort: 7740, Extra: []string{"https://gasho.example:8443"}}
	for _, c := range []struct {
		origin, host string
		want         Answer
	}{
		// gasho-hub's own, as before (the scheme is not looked at, as the TypeScript gasho-hub did not).
		{"http://192.168.1.5:7742", "192.168.1.5:7742", Same},
		{"https://gasho.ts.net", "gasho.ts.net", Same},
		{"http://Gasho.Local:7742", "gasho.local:7742", Same},
		// gasho-web: the same host name, on its port.
		{"http://192.168.1.5:7740", "192.168.1.5:7742", Allowed},
		{"https://192.168.1.5:7740", "192.168.1.5:7742", Allowed},
		{"http://localhost:7740", "localhost:7742", Allowed},
		{"http://[::1]:7740", "[::1]:7742", Allowed},
		{"http://GASHO.local:7740", "gasho.local:7742", Allowed},
		// gasho-web's port of another host name, another port, another scheme.
		{"http://localhost:7740", "127.0.0.1:7742", Refused},
		{"http://192.168.1.5:8080", "192.168.1.5:7742", Refused},
		{"http://192.168.1.5", "192.168.1.5:7742", Refused},
		{"ftp://192.168.1.5:7740", "192.168.1.5:7742", Refused},
		{"http://evil.example:7740", "192.168.1.5:7742", Refused},
		// The one added.
		{"https://gasho.example:8443", "192.168.1.5:7742", Allowed},
		{"https://GASHO.example:8443", "192.168.1.5:7742", Allowed},
		{"http://gasho.example:8443", "192.168.1.5:7742", Refused},
		// Not origins.
		{"null", "192.168.1.5:7742", Refused},
		{"", "192.168.1.5:7742", Refused},
	} {
		if got := p.Check(c.origin, c.host); got != c.want {
			t.Errorf("%q to %q: %v, want %v", c.origin, c.host, got, c.want)
		}
	}
	// gasho-web on 80 or 443: the scheme's own port.
	if got := (Policy{WebPort: 443}).Check("https://gasho.example", "gasho.example:7742"); got != Allowed {
		t.Errorf("443: %v", got)
	}
	// The zero value: gasho-hub's own only.
	if (Policy{}).Check("http://localhost:7740", "localhost:7742") != Refused || (Policy{}).Check("http://localhost:7742", "localhost:7742") != Same {
		t.Error("zero value")
	}
}

func TestTheOriginsAddedAreReadAsABrowserSendsThem(t *testing.T) {
	got, err := Parse(" https://Gasho.Example:8443 ,, http://a.example:80,https://b.example:443 ")
	if want := []string{"https://gasho.example:8443", "http://a.example", "https://b.example"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%q %v", got, err)
	}
	for _, bad := range []string{"gasho.example", "https://gasho.example/", "https://u@gasho.example", "https://gasho.example?x"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	if got, err := Parse(""); err != nil || got != nil {
		t.Errorf("empty: %q %v", got, err)
	}
	if _, err := ParsePort("x"); err == nil {
		t.Error("ParsePort(x)")
	}
	if n, err := ParsePort("7740"); err != nil || n != 7740 {
		t.Errorf("ParsePort(7740): %d %v", n, err)
	}
}
