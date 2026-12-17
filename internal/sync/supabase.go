package sync

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type authUser struct {
	ID string `json:"id"`
}

type tokenResponse struct {
	AccessToken  string   `json:"access_token"`
	RefreshToken string   `json:"refresh_token"`
	ExpiresIn    int      `json:"expires_in"`
	ExpiresAt    int64    `json:"expires_at"`
	User         authUser `json:"user"`
}

type apiClient struct {
	baseURL      string
	anonKey      string
	accessToken  string
	refreshToken string
	expiresAt    time.Time
	http         *http.Client
	onTokens     func(access, refresh string, expiresAt time.Time)
}

func newAPIClient(baseURL, anonKey string) *apiClient {
	return &apiClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		anonKey: strings.TrimSpace(anonKey),
		http:    &http.Client{Timeout: 45 * time.Second},
	}
}

func normalizeSupabaseURL(raw string) (string, error) {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return "", fmt.Errorf("Supabase project URL is required")
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("invalid Supabase project URL")
	}
	return u, nil
}

func (c *apiClient) authRequest(grantType, email, password, refreshToken string) (tokenResponse, error) {
	var out tokenResponse
	body := map[string]string{}
	if grantType == "password" {
		body["email"] = email
		body["password"] = password
	} else {
		body["refresh_token"] = refreshToken
	}
	raw, _ := json.Marshal(body)
	endpoint := c.baseURL + "/auth/v1/token?grant_type=" + url.QueryEscape(grantType)
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", c.anonKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return out, fmt.Errorf("connect to Supabase: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return out, fmt.Errorf("Supabase sign-in failed: %s", parseSupabaseError(resp.StatusCode, data))
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("invalid Supabase auth response: %w", err)
	}
	if out.AccessToken == "" {
		return out, fmt.Errorf("Supabase did not return an access token")
	}
	if out.ExpiresIn > 0 && out.ExpiresAt == 0 {
		out.ExpiresAt = time.Now().Unix() + int64(out.ExpiresIn)
	}
	return out, nil
}

func (c *apiClient) signIn(email, password string) (tokenResponse, error) {
	return c.authRequest("password", email, password, "")
}

func (c *apiClient) setTokens(resp tokenResponse) {
	c.accessToken = resp.AccessToken
	if resp.RefreshToken != "" {
		c.refreshToken = resp.RefreshToken
	}
	if resp.ExpiresAt > 0 {
		c.expiresAt = time.Unix(resp.ExpiresAt, 0)
	} else if resp.ExpiresIn > 0 {
		c.expiresAt = time.Now().Add(time.Duration(resp.ExpiresIn) * time.Second)
	} else if resp.AccessToken != "" {
		c.expiresAt = time.Now().Add(50 * time.Minute)
	}
	if c.onTokens != nil {
		c.onTokens(c.accessToken, c.refreshToken, c.expiresAt)
	}
}

func (c *apiClient) refresh() error {
	if c.refreshToken == "" {
		return fmt.Errorf("Supabase session expired; reconnect the sync account")
	}
	resp, err := c.authRequest("refresh_token", "", "", c.refreshToken)
	if err != nil {
		return err
	}
	c.setTokens(resp)
	return nil
}

func (c *apiClient) ensureAuth() error {
	if c.accessToken == "" && c.refreshToken == "" {
		return fmt.Errorf("not signed in to Supabase sync")
	}
	if c.accessToken == "" || (!c.expiresAt.IsZero() && time.Now().After(c.expiresAt.Add(-time.Minute))) {
		return c.refresh()
	}
	return nil
}

func (c *apiClient) rest(method, path string, query url.Values, body any, prefer string) ([]byte, error) {
	if err := c.ensureAuth(); err != nil {
		return nil, err
	}
	data, status, err := c.doREST(method, path, query, body, prefer)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		if refreshErr := c.refresh(); refreshErr != nil {
			return nil, refreshErr
		}
		data, status, err = c.doREST(method, path, query, body, prefer)
		if err != nil {
			return nil, err
		}
	}
	if status >= 400 {
		return nil, fmt.Errorf("%s", parseSupabaseError(status, data))
	}
	return data, nil
}

func (c *apiClient) doREST(method, path string, query url.Values, body any, prefer string) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequest(method, endpoint, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("apikey", c.anonKey)
	req.Header.Set("Authorization", "Bearer "+c.accessToken)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if prefer != "" {
		req.Header.Set("Prefer", prefer)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("Supabase request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, 0, err
	}
	return data, resp.StatusCode, nil
}

func parseSupabaseError(status int, data []byte) string {
	var payload map[string]any
	if json.Unmarshal(data, &payload) == nil {
		for _, key := range []string{"message", "error_description", "msg", "error", "details", "hint"} {
			if v, ok := payload[key].(string); ok && strings.TrimSpace(v) != "" {
				if key == "error" && payload["error_description"] != nil {
					continue
				}
				return strings.TrimSpace(v)
			}
		}
	}
	text := strings.TrimSpace(string(data))
	if text != "" {
		if len(text) > 300 {
			text = text[:300]
		}
		return fmt.Sprintf("Supabase error (%d): %s", status, text)
	}
	return fmt.Sprintf("Supabase error (%d)", status)
}
