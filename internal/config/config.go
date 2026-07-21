package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	AccessToken  string
	RefreshToken string
	ClientID     string
	ClientSecret string
	BaseURL      string
	AccountsURL  string
	CredsPath    string
}

type fileCreds struct {
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	APIDomain    string `json:"api_domain,omitempty"`
	BaseURL      string `json:"base_url,omitempty"`
	AccountsURL  string `json:"accounts_url,omitempty"`
	ExpiresIn    int    `json:"expires_in,omitempty"`
}

// LoadOptions controls config resolution.
type LoadOptions struct {
	// CredsPath overrides default discovery when non-empty.
	CredsPath string
	// RequireCredsFile errors if the resolved creds file is missing.
	RequireCredsFile bool
}

func Load() (*Config, error) {
	return LoadWith(LoadOptions{})
}

func LoadWith(opts LoadOptions) (*Config, error) {
	cfg := &Config{
		AccessToken:  firstEnv("ZOHO_ACCESS_TOKEN", "MDM_ACCESS_TOKEN"),
		RefreshToken: firstEnv("ZOHO_REFRESH_TOKEN", "MDM_REFRESH_TOKEN"),
		ClientID:     firstEnv("ZOHO_CLIENT_ID", "MDM_CLIENT_ID"),
		ClientSecret: firstEnv("ZOHO_CLIENT_SECRET", "MDM_CLIENT_SECRET"),
		BaseURL:      strings.TrimRight(firstEnv("MDM_BASE_URL"), "/"),
		AccountsURL:  strings.TrimRight(firstEnv("ZOHO_ACCOUNTS_URL", "MDM_ACCOUNTS_URL"), "/"),
	}

	path, err := ResolveCredsPath(opts.CredsPath)
	if err != nil {
		return nil, err
	}
	cfg.CredsPath = path

	if st, err := os.Stat(path); err == nil {
		if st.IsDir() {
			return nil, fmt.Errorf("creds path is a directory: %s", path)
		}
		if err := enforcePrivateFile(path, st.Mode()); err != nil {
			return nil, err
		}
		if err := cfg.mergeCredsFile(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("stat creds file: %w", err)
	} else if opts.RequireCredsFile {
		return nil, fmt.Errorf("creds file not found: %s", path)
	}

	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://mdm.manageengine.com"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")

	if err := validateHTTPSOrigin(cfg.BaseURL, "MDM base URL"); err != nil {
		return nil, err
	}

	if cfg.AccountsURL == "" {
		cfg.AccountsURL = accountsURLForBase(cfg.BaseURL)
	}
	cfg.AccountsURL = strings.TrimRight(cfg.AccountsURL, "/")
	if err := validateHTTPSOrigin(cfg.AccountsURL, "accounts URL"); err != nil {
		return nil, err
	}

	if !cfg.HasAuth() {
		return nil, fmt.Errorf(
			"missing auth: set access token, or refresh_token+client_id+client_secret\n  creds file: %s\n  example: cp creds.example.json %s && chmod 600 %s",
			cfg.CredsPath, cfg.CredsPath, cfg.CredsPath,
		)
	}

	return cfg, nil
}

func (c *Config) HasAuth() bool {
	if strings.TrimSpace(c.AccessToken) != "" {
		return true
	}
	return strings.TrimSpace(c.RefreshToken) != "" &&
		strings.TrimSpace(c.ClientID) != "" &&
		strings.TrimSpace(c.ClientSecret) != ""
}

func (c *Config) CanRefresh() bool {
	return strings.TrimSpace(c.RefreshToken) != "" &&
		strings.TrimSpace(c.ClientID) != "" &&
		strings.TrimSpace(c.ClientSecret) != ""
}

func (c *Config) mergeCredsFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read creds file: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return fmt.Errorf("creds file is empty: %s", path)
	}

	var f fileCreds
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("parse creds file %s: %w", path, err)
	}

	if c.AccessToken == "" {
		c.AccessToken = strings.TrimSpace(f.AccessToken)
	}
	if c.RefreshToken == "" {
		c.RefreshToken = strings.TrimSpace(f.RefreshToken)
	}
	if c.ClientID == "" {
		c.ClientID = strings.TrimSpace(f.ClientID)
	}
	if c.ClientSecret == "" {
		c.ClientSecret = strings.TrimSpace(f.ClientSecret)
	}
	if c.BaseURL == "" {
		switch {
		case strings.TrimSpace(f.BaseURL) != "":
			c.BaseURL = strings.TrimRight(strings.TrimSpace(f.BaseURL), "/")
		case strings.TrimSpace(f.APIDomain) != "":
			c.BaseURL = baseURLFromAPIDomain(f.APIDomain)
		}
	}
	if c.AccountsURL == "" && strings.TrimSpace(f.AccountsURL) != "" {
		c.AccountsURL = strings.TrimRight(strings.TrimSpace(f.AccountsURL), "/")
	}
	return nil
}

// SaveAccessToken atomically updates access_token in the creds file (mode 0600).
func (c *Config) SaveAccessToken(token string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("empty access token")
	}
	c.AccessToken = token
	if strings.TrimSpace(c.CredsPath) == "" {
		return nil
	}
	return c.updateCredsFile(func(f *fileCreds) {
		f.AccessToken = token
	})
}

func (c *Config) updateCredsFile(mutate func(*fileCreds)) error {
	path := c.CredsPath
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create creds dir: %w", err)
	}

	var f fileCreds
	if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, &f); err != nil {
			return fmt.Errorf("parse creds file before save: %w", err)
		}
	}

	mutate(&f)

	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return writeFileAtomic(path, out, 0o600)
}

// ResolveCredsPath picks the credentials file location.
// Order: explicit arg → MDM_CREDS_FILE → ./creds.json (if exists) → $XDG_CONFIG_HOME/mdm/creds.json
func ResolveCredsPath(explicit string) (string, error) {
	if p := strings.TrimSpace(explicit); p != "" {
		return expandPath(p)
	}
	if p := strings.TrimSpace(os.Getenv("MDM_CREDS_FILE")); p != "" {
		return expandPath(p)
	}

	cwd, err := os.Getwd()
	if err == nil {
		local := filepath.Join(cwd, "creds.json")
		if st, err := os.Stat(local); err == nil && !st.IsDir() {
			return local, nil
		}
	}

	return DefaultCredsPath()
}

func DefaultCredsPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "creds.json"), nil
}

func configDir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "mdm"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".config", "mdm"), nil
}

func expandPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", fmt.Errorf("empty path")
	}
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[2:])
	}
	return filepath.Abs(p)
}

func enforcePrivateFile(path string, mode os.FileMode) error {
	perm := mode.Perm()
	if perm&0o077 == 0 {
		return nil
	}
	// Tighten group/other bits; fail if we cannot.
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("creds file %s mode %04o is too open and chmod 0600 failed: %w", path, perm, err)
	}
	return nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	// Best-effort final mode (rename may preserve previous mode on some FS).
	_ = os.Chmod(path, mode)
	return nil
}

func validateHTTPSOrigin(raw, label string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("%s is empty", label)
	}
	if !strings.HasPrefix(strings.ToLower(raw), "https://") {
		return fmt.Errorf("%s must be https:// (%s)", label, raw)
	}
	// crude host check — full parse in client
	rest := strings.TrimPrefix(raw, "https://")
	rest = strings.TrimPrefix(rest, "HTTPS://")
	if rest == "" || strings.HasPrefix(rest, "/") {
		return fmt.Errorf("%s missing host (%s)", label, raw)
	}
	return nil
}

func baseURLFromAPIDomain(apiDomain string) string {
	d := strings.ToLower(apiDomain)
	switch {
	case strings.Contains(d, ".eu"):
		return "https://mdm.manageengine.eu"
	case strings.Contains(d, ".in"):
		return "https://mdm.manageengine.in"
	case strings.Contains(d, ".com.au"), strings.Contains(d, "australia"):
		return "https://mdm.manageengine.com.au"
	case strings.Contains(d, ".jp"):
		return "https://mdm.manageengine.jp"
	case strings.Contains(d, ".ca"):
		return "https://mdm.manageengine.ca"
	case strings.Contains(d, ".cn"):
		return "https://mdm.manageengine.cn"
	case strings.Contains(d, ".sa"):
		return "https://mdm.manageengine.sa"
	case strings.Contains(d, ".uk"):
		return "https://mdm.manageengine.uk"
	default:
		return "https://mdm.manageengine.com"
	}
}

func accountsURLForBase(base string) string {
	b := strings.ToLower(base)
	switch {
	case strings.Contains(b, ".eu"):
		return "https://accounts.zoho.eu"
	case strings.Contains(b, ".in"):
		return "https://accounts.zoho.in"
	case strings.Contains(b, ".com.au"):
		return "https://accounts.zoho.com.au"
	case strings.Contains(b, ".jp"):
		return "https://accounts.zoho.jp"
	case strings.Contains(b, ".ca"):
		return "https://accounts.zohocloud.ca"
	case strings.Contains(b, ".cn"):
		return "https://accounts.zoho.com.cn"
	case strings.Contains(b, ".sa"):
		return "https://accounts.zoho.sa"
	case strings.Contains(b, ".uk"):
		return "https://accounts.zoho.uk"
	default:
		return "https://accounts.zoho.com"
	}
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}
