package mdm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rkj/zoho-mdm/internal/config"
)

type Client struct {
	cfg        *config.Config
	httpClient *http.Client
	mu         sync.Mutex
}

type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

func New(cfg *config.Config) *Client {
	return &Client{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 60 * time.Second,
		},
	}
}

func (c *Client) BaseURL() string {
	return c.cfg.BaseURL
}

// Do sends an authenticated request to the MDM API.
// path may be absolute under the host ("/api/v1/mdm/devices") and may include a query string.
// body is sent as-is when non-nil (typically JSON bytes).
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
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}

	if res.StatusCode == http.StatusUnauthorized && retryAuth {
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
		msg := strings.TrimSpace(string(data))
		if msg == "" {
			msg = res.Status
		}
		return out, fmt.Errorf("HTTP %d %s %s: %s", res.StatusCode, method, path, msg)
	}
	return out, nil
}

func (c *Client) resolveURL(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("path required")
	}
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path, nil
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	base := strings.TrimRight(c.cfg.BaseURL, "/")
	u, err := url.Parse(base + path)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

func (c *Client) refreshToken(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.cfg.RefreshToken == "" || c.cfg.ClientID == "" || c.cfg.ClientSecret == "" {
		return fmt.Errorf("cannot refresh token: missing refresh_token/client_id/client_secret")
	}

	form := url.Values{}
	form.Set("refresh_token", c.cfg.RefreshToken)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("grant_type", "refresh_token")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.AccountsURL+"/oauth/v2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	res, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("token refresh failed: %s", strings.TrimSpace(string(data)))
	}

	var out struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	if out.AccessToken == "" {
		if out.Error != "" {
			return fmt.Errorf("token refresh failed: %s", out.Error)
		}
		return fmt.Errorf("token refresh failed: empty access_token")
	}

	c.cfg.AccessToken = out.AccessToken
	_ = c.cfg.SaveAccessToken(out.AccessToken)
	return nil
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
