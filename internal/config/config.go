package config

import (
	"encoding/json"
	"fmt"
	"os"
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

type credsFile struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	APIDomain    string `json:"api_domain"`
	BaseURL      string `json:"base_url"`
	AccountsURL  string `json:"accounts_url"`
}

func Load() (*Config, error) {
	cfg := &Config{
		AccessToken:  env("ZOHO_ACCESS_TOKEN", env("MDM_ACCESS_TOKEN", "")),
		RefreshToken: env("ZOHO_REFRESH_TOKEN", env("MDM_REFRESH_TOKEN", "")),
		ClientID:     env("ZOHO_CLIENT_ID", env("MDM_CLIENT_ID", "")),
		ClientSecret: env("ZOHO_CLIENT_SECRET", env("MDM_CLIENT_SECRET", "")),
		BaseURL:      strings.TrimRight(env("MDM_BASE_URL", ""), "/"),
		AccountsURL:  strings.TrimRight(env("ZOHO_ACCOUNTS_URL", ""), "/"),
		CredsPath:    env("MDM_CREDS_FILE", "creds.json"),
	}

	if _, err := os.Stat(cfg.CredsPath); err == nil {
		if err := cfg.mergeCredsFile(cfg.CredsPath); err != nil {
			return nil, err
		}
	}

	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://mdm.manageengine.com"
	}
	if cfg.AccountsURL == "" {
		cfg.AccountsURL = accountsURLForBase(cfg.BaseURL)
	}

	if cfg.AccessToken == "" && (cfg.RefreshToken == "" || cfg.ClientID == "" || cfg.ClientSecret == "") {
		return nil, fmt.Errorf("missing auth: set ZOHO_ACCESS_TOKEN, or refresh credentials (token + client_id + client_secret), or provide %s", cfg.CredsPath)
	}

	return cfg, nil
}

func (c *Config) mergeCredsFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read creds file: %w", err)
	}
	var f credsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("parse creds file: %w", err)
	}
	if c.AccessToken == "" {
		c.AccessToken = f.AccessToken
	}
	if c.RefreshToken == "" {
		c.RefreshToken = f.RefreshToken
	}
	if c.ClientID == "" {
		c.ClientID = f.ClientID
	}
	if c.ClientSecret == "" {
		c.ClientSecret = f.ClientSecret
	}
	if c.BaseURL == "" {
		if f.BaseURL != "" {
			c.BaseURL = strings.TrimRight(f.BaseURL, "/")
		} else if f.APIDomain != "" {
			c.BaseURL = baseURLFromAPIDomain(f.APIDomain)
		}
	}
	if c.AccountsURL == "" && f.AccountsURL != "" {
		c.AccountsURL = strings.TrimRight(f.AccountsURL, "/")
	}
	return nil
}

func (c *Config) SaveAccessToken(token string) error {
	c.AccessToken = token
	if c.CredsPath == "" {
		return nil
	}
	data, err := os.ReadFile(c.CredsPath)
	if err != nil {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	raw["access_token"] = token
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.CredsPath, out, 0o600)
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

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
