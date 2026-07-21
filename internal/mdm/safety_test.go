package mdm

import (
	"os"
	"testing"
)

func TestBlocksWipes(t *testing.T) {
	t.Setenv("MDM_ALLOW_DESTRUCTIVE", "")
	_ = os.Unsetenv("MDM_ALLOW_DESTRUCTIVE")

	cases := []string{
		"/api/v1/mdm/devices/1/actions/complete_wipe",
		"/api/v1/mdm/devices/1/actions/corporate_wipe",
		"/api/v1/mdm/actions/complete_wipe",
		"/api/v1/mdm/devices/1/knox_actions/corporate_wipe",
	}
	for _, p := range cases {
		if err := CheckDestructive("POST", p); err == nil {
			t.Fatalf("expected block for %s", p)
		}
	}
	if err := CheckDestructive("POST", "/api/v1/mdm/devices/1/actions/lock"); err != nil {
		t.Fatalf("lock should be allowed: %v", err)
	}
	if err := CheckDestructive("GET", "/api/v1/mdm/devices/1/actions/complete_wipe"); err != nil {
		t.Fatalf("GET should be allowed: %v", err)
	}
	t.Setenv("MDM_ALLOW_DESTRUCTIVE", "1")
	if err := CheckDestructive("POST", "/api/v1/mdm/devices/1/actions/complete_wipe"); err != nil {
		t.Fatalf("override should allow: %v", err)
	}
}
