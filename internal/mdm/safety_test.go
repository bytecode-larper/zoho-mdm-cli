package mdm_test

import (
	"os"
	"testing"

	"github.com/rkj/zoho-mdm/internal/mdm"
)

func TestBlocksWipes(t *testing.T) {
	os.Unsetenv("MDM_ALLOW_DESTRUCTIVE")
	cases := []string{
		"/api/v1/mdm/devices/1/actions/complete_wipe",
		"/api/v1/mdm/devices/1/actions/corporate_wipe",
		"/api/v1/mdm/actions/complete_wipe",
		"/api/v1/mdm/devices/1/knox_actions/corporate_wipe",
	}
	for _, p := range cases {
		if err := mdm.CheckDestructive("POST", p); err == nil {
			t.Fatalf("expected block for %s", p)
		}
	}
	if err := mdm.CheckDestructive("POST", "/api/v1/mdm/devices/1/actions/lock"); err != nil {
		t.Fatalf("lock should be allowed: %v", err)
	}
	if err := mdm.CheckDestructive("GET", "/api/v1/mdm/devices/1/actions/complete_wipe"); err != nil {
		t.Fatalf("GET should be allowed: %v", err)
	}
	t.Setenv("MDM_ALLOW_DESTRUCTIVE", "1")
	if err := mdm.CheckDestructive("POST", "/api/v1/mdm/devices/1/actions/complete_wipe"); err != nil {
		t.Fatalf("override should allow: %v", err)
	}
}
