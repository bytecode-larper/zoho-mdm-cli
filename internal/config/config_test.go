package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnforcePrivateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "creds.json")
	if err := os.WriteFile(path, []byte(`{"access_token":"t"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := enforcePrivateFile(path, st.Mode()); err != nil {
		t.Fatal(err)
	}
	st, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("expected private mode, got %04o", st.Mode().Perm())
	}
}

func TestSaveAccessTokenAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "creds.json")
	if err := os.WriteFile(path, []byte(`{"access_token":"old","refresh_token":"r","client_id":"id"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &Config{CredsPath: path, AccessToken: "old"}
	if err := cfg.SaveAccessToken("new-token"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "" || !containsAll(string(data), "new-token", "refresh_token", "r") {
		t.Fatalf("unexpected file contents: %s", data)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %04o", st.Mode().Perm())
	}
}

func TestResolveCredsPathExplicit(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "c.json")
	got, err := ResolveCredsPath(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != p {
		// abs path
		if filepath.Base(got) != "c.json" {
			t.Fatalf("got %s", got)
		}
	}
}

func TestValidateHTTPSOrigin(t *testing.T) {
	if err := validateHTTPSOrigin("http://mdm.manageengine.eu", "base"); err == nil {
		t.Fatal("expected http reject")
	}
	if err := validateHTTPSOrigin("https://mdm.manageengine.eu", "base"); err != nil {
		t.Fatal(err)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
