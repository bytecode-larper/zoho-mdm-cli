package mdm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bytecode-larper/zoho-mdm-cli/internal/config"
)

const maxResponseBytes = 16 << 20 // 16 MiB

type Client struct {
	cfg        *config.Config
	httpClient *http.Client
	mu         sync.Mutex
	base       *url.URL
}

type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

func New(cfg *config.Config) (*Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("nil config")
	}
	base, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse base URL: %w", err)
	}
	if err := validateAPIBase(base); err != nil {
		return nil, err
	}

	return &Client{
		cfg:  cfg,
		base: base,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return fmt.Errorf("too many redirects")
				}
				// Never send OAuth token to a different origin.
				if req.URL.Scheme != via[0].URL.Scheme || req.URL.Host != via[0].URL.Host {
					return fmt.Errorf("refusing redirect to different origin %s", req.URL.Host)
				}
				return nil
			},
		},
	}, nil
}

func (c *Client) BaseURL() string {
	return c.cfg.BaseURL
}

func (c *Client) CredsPath() string {
	return c.cfg.CredsPath
}

func (c *Client) CanRefresh() bool {
	return c.cfg.CanRefresh()
}

// Do sends an authenticated request to the MDM API.
// path must be a root-relative API path (optionally with ?query), or an absolute
// URL on the configured MDM host.
func (c *Client) Do(ctx context.Context, method, path string, body []byte) (*Response, error) {
	return c.do(ctx, method, path, body, true)
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, retryAuth bool) (*Response, error) {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		return nil, fmt.Errorf("method required")
	}

	full, err := c.resolveURL(path)
	if err != nil {
		return nil, err
	}

	// Ensure we still have a token; try refresh if only refresh creds exist.
	if strings.TrimSpace(c.cfg.AccessToken) == "" {
		if err := c.refreshToken(ctx); err != nil {
			return nil, err
		}
	}

	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, full, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Zoho-oauthtoken "+c.cfg.AccessToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "zoho-mdm-cli/1.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer res.Body.Close()

	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("response too large (>%d bytes)", maxResponseBytes)
	}

	if res.StatusCode == http.StatusUnauthorized && retryAuth && c.cfg.CanRefresh() {
		if err := c.refreshToken(ctx); err == nil {
			return c.do(ctx, method, path, body, false)
		}
	}

	out := &Response{
		StatusCode: res.StatusCode,
		Header:     res.Header.Clone(),
		Body:       data,
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return out, fmt.Errorf("HTTP %d %s %s: %s", res.StatusCode, method, sanitizePath(path), truncateErrBody(data))
	}
	return out, nil
}

func (c *Client) resolveURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("path required")
	}

	// Absolute URL: only same origin as configured MDM base.
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", fmt.Errorf("invalid URL: %w", err)
		}
		if err := validateAPIBase(u); err != nil {
			return "", err
		}
		if !sameOrigin(c.base, u) {
			return "", fmt.Errorf("refusing request to %s (configured host is %s)", u.Host, c.base.Host)
		}
		return u.String(), nil
	}

	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}

	// Disallow weirdness that could confuse proxies or logs.
	if strings.Contains(raw, "\\") || strings.Contains(raw, "\n") || strings.Contains(raw, "\r") {
		return "", fmt.Errorf("invalid path characters")
	}

	rel, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}
	if rel.Scheme != "" || rel.Host != "" {
		return "", fmt.Errorf("path must not embed a host")
	}

	out := *c.base
	// Join path carefully preserving query from raw.
	basePath := strings.TrimRight(c.base.Path, "/")
	relPath := rel.Path
	if !strings.HasPrefix(relPath, "/") {
		relPath = "/" + relPath
	}
	out.Path = basePath + relPath
	out.RawQuery = rel.RawQuery
	out.Fragment = ""
	return out.String(), nil
}

func (c *Client) refreshToken(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.cfg.CanRefresh() {
		return fmt.Errorf("cannot refresh token: need refresh_token, client_id, and client_secret in creds")
	}

	form := url.Values{}
	form.Set("refresh_token", c.cfg.RefreshToken)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("grant_type", "refresh_token")

	endpoint := strings.TrimRight(c.cfg.AccountsURL, "/") + "/oauth/v2/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "zoho-mdm-cli/1.0")

	res, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("token refresh request failed: %w", err)
	}
	defer res.Body.Close()

	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("token refresh read failed: %w", err)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("token refresh failed: HTTP %d: %s", res.StatusCode, truncateErrBody(data))
	}

	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		APIDomain   string `json:"api_domain"`
		Error       string `json:"error"`
		ErrorDesc   string `json:"error_description"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return fmt.Errorf("token refresh: invalid JSON")
	}
	if out.AccessToken == "" {
		msg := out.Error
		if out.ErrorDesc != "" {
			if msg != "" {
				msg += ": "
			}
			msg += out.ErrorDesc
		}
		if msg == "" {
			msg = "empty access_token"
		}
		return fmt.Errorf("token refresh failed: %s", msg)
	}

	c.cfg.AccessToken = out.AccessToken
	if err := c.cfg.SaveAccessToken(out.AccessToken); err != nil {
		// Token is usable in-memory even if persist fails.
		return fmt.Errorf("token refreshed but failed to save creds file: %w", err)
	}
	return nil
}

func validateAPIBase(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("nil URL")
	}
	if u.Scheme != "https" {
		return fmt.Errorf("only https is allowed (got %q)", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("URL missing host")
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("URL missing host")
	}
	// Block obvious local/metadata targets even if somehow configured.
	if isForbiddenHost(host) {
		return fmt.Errorf("refusing forbidden host %q", host)
	}
	return nil
}

func isForbiddenHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	switch h {
	case "localhost", "localhost.", "0.0.0.0", "::1", "metadata.google.internal":
		return true
	}
	if strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func sanitizePath(p string) string {
	p = strings.TrimSpace(p)
	if len(p) > 200 {
		return p[:200] + "…"
	}
	return p
}

func truncateErrBody(b []byte) string {
	s := strings.TrimSpace(string(b))
	s = strings.ReplaceAll(s, "\n", " ")
	// Never echo anything that looks like a token back into logs.
	lower := strings.ToLower(s)
	if strings.Contains(lower, "access_token") || strings.Contains(lower, "refresh_token") {
		return "[redacted response]"
	}
	if len(s) > 400 {
		return s[:400] + "…"
	}
	return s
}

// PrettyJSON formats raw JSON for display; non-JSON is returned unchanged.
func PrettyJSON(raw []byte) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(b)
}

// RedactToken returns a display-safe token preview.
func RedactToken(tok string) string {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return "(none)"
	}
	if len(tok) <= 12 {
		return "***"
	}
	return tok[:4] + "…" + tok[len(tok)-4:]
}
