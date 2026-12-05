package hubself

import (
	"net/http/httptest"
	"testing"
)

func TestTheMarkIsRandomAndAskedWithOnly(t *testing.T) {
	if len(Mark()) != 64 || Mark() == "" {
		t.Fatal(Mark())
	}
	r := httptest.NewRequest("GET", HealthPath, nil)
	if Asks(r) {
		t.Fatal("asked with no mark")
	}
	r.Header.Set(Header, Mark())
	if !Asks(r) {
		t.Fatal("not asked with the mark")
	}
	r.Header.Set(Header, Mark()+"0")
	if Asks(r) {
		t.Fatal("asked with another mark")
	}
}
