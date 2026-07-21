package mdm

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"strings"
)

// Destructive actions that erase device data or remove management irreversibly.
var blockedActions = map[string]string{
	"complete_wipe":  "factory-resets the device and erases all data",
	"corporate_wipe": "removes corporate data / unenrolls the device",
}

// Path fragments that imply mass or irreversible destruction.
var blockedPathSubstrings = []string{
	"/actions/complete_wipe",
	"/actions/corporate_wipe",
	"/knox_actions/complete_wipe",
	"/knox_actions/corporate_wipe",
}

func AllowDestructive() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("MDM_ALLOW_DESTRUCTIVE")))
	return v == "1" || v == "true" || v == "yes"
}

// CheckDestructive blocks wipe/nuke-class mutating calls unless MDM_ALLOW_DESTRUCTIVE is set.
// Safe methods (GET, HEAD, OPTIONS) always pass.
func CheckDestructive(method, rawPath string) error {
	method = strings.ToUpper(strings.TrimSpace(method))
	switch method {
	case "GET", "HEAD", "OPTIONS":
		return nil
	}

	if AllowDestructive() {
		return nil
	}

	p := normalizePath(rawPath)
	lower := strings.ToLower(p)

	for _, sub := range blockedPathSubstrings {
		if strings.Contains(lower, sub) {
			action := path.Base(p)
			return blockedError(action, blockedActions[strings.ToLower(action)])
		}
	}

	// /api/v1/mdm/devices/{id}/actions/{action}
	// /api/v1/mdm/actions/{command}  (bulk)
	// /api/v1/mdm/devices/{id}/knox_actions/{action}
	if action, ok := extractActionName(lower); ok {
		if reason, blocked := blockedActions[action]; blocked {
			return blockedError(action, reason)
		}
	}

	return nil
}

func extractActionName(lowerPath string) (string, bool) {
	markers := []string{
		"/actions/",
		"/knox_actions/",
	}
	for _, m := range markers {
		idx := strings.LastIndex(lowerPath, m)
		if idx < 0 {
			continue
		}
		rest := lowerPath[idx+len(m):]
		rest = strings.SplitN(rest, "?", 2)[0]
		rest = strings.Trim(rest, "/")
		if rest == "" {
			continue
		}
		// bulk: /api/v1/mdm/actions/{command} — single segment
		// device: .../actions/{action} — single segment
		seg := strings.Split(rest, "/")[0]
		if seg != "" {
			return seg, true
		}
	}
	return "", false
}

func normalizePath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		u, err := url.Parse(raw)
		if err == nil {
			return u.EscapedPath()
		}
	}
	if i := strings.Index(raw, "?"); i >= 0 {
		raw = raw[:i]
	}
	return raw
}

func blockedError(action, reason string) error {
	if reason == "" {
		reason = "destructive MDM operation"
	}
	return fmt.Errorf(
		"blocked destructive action %q (%s)\nset MDM_ALLOW_DESTRUCTIVE=1 to override",
		action,
		reason,
	)
}
