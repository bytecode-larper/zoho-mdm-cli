package mdm

import (
	"strings"
	"testing"

	"github.com/bytecode-larper/zoho-mdm-cli/internal/config"
)

func TestResolveURLSameOriginOnly(t *testing.T) {
	cfg := &config.Config{
		AccessToken: "t",
		BaseURL:     "https://mdm.manageengine.eu",
		AccountsURL: "https://accounts.zoho.eu",
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	ok, err := c.resolveURL("/api/v1/mdm/devices?x=1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(ok, "https://mdm.manageengine.eu/api/v1/mdm/devices") {
		t.Fatalf("got %s", ok)
	}

	ok, err = c.resolveURL("https://mdm.manageengine.eu/api/v1/mdm/devices")
	if err != nil {
		t.Fatal(err)
	}
	if ok != "https://mdm.manageengine.eu/api/v1/mdm/devices" {
		t.Fatalf("got %s", ok)
	}

	if _, err := c.resolveURL("https://evil.example/steal"); err == nil {
		t.Fatal("expected reject evil host")
	}
	if _, err := c.resolveURL("http://mdm.manageengine.eu/api"); err == nil {
		t.Fatal("expected reject http")
	}
	if _, err := c.resolveURL("https://127.0.0.1/api"); err == nil {
		t.Fatal("expected reject loopback")
	}
}

func TestForbiddenHosts(t *testing.T) {
	for _, h := range []string{"localhost", "127.0.0.1", "10.0.0.1", "169.254.169.254"} {
		if !isForbiddenHost(h) {
			t.Fatalf("expected forbidden %s", h)
		}
	}
	if isForbiddenHost("mdm.manageengine.eu") {
		t.Fatal("manageengine should be allowed")
	}
}

func TestRedactToken(t *testing.T) {
	if RedactToken("") != "(none)" {
		t.Fatal()
	}
	r := RedactToken("1000.abcdefghabcdefgh.1234")
	if strings.Contains(r, "abcdef") {
		t.Fatalf("not redacted: %s", r)
	}
}
