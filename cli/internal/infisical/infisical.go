// Package infisical fetches secrets with a Universal Auth machine identity
// over Infisical's plain HTTP API (no SDK).
package infisical

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Ref is where a deploy's secrets live: the control plane's parsed `env`
// (EnvSource). The server expands `infisical:/my-bot/prod` into path
// /my-bot and environment prod; the device never parses the shorthand.
type Ref struct {
	Path        string // secret path, e.g. /my-bot
	Environment string // environment slug, e.g. prod
}

// NewRef validates an EnvSource from a job. It is defence in depth: the
// server already checked it.
func NewRef(provider, path, environment string) (Ref, error) {
	if provider != "infisical" {
		return Ref{}, fmt.Errorf("env: unsupported secrets provider %q", provider)
	}
	if !strings.HasPrefix(path, "/") {
		return Ref{}, fmt.Errorf("env: secret path %q must start with /", path)
	}
	if path != "/" {
		for _, seg := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
			if seg == "" || seg == "." || seg == ".." {
				return Ref{}, fmt.Errorf("env: invalid secret path %q", path)
			}
		}
	}
	if environment == "" || strings.ContainsAny(environment, "/ \t\n") {
		return Ref{}, fmt.Errorf("env: invalid environment %q", environment)
	}
	return Ref{Path: path, Environment: environment}, nil
}

// Credentials is a Universal Auth machine identity.
type Credentials struct {
	SiteURL      string
	ClientID     string
	ClientSecret string
	ProjectID    string
}

// Client talks to one Infisical instance.
type Client struct {
	HTTP *http.Client
}

// NewClient returns a Client with a sensible timeout.
func NewClient() *Client { return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}} }

// Fetch logs in with creds and returns the secrets at ref as key → value.
// Imported secrets are included; secrets defined at the path win.
func (c *Client) Fetch(ctx context.Context, creds Credentials, ref Ref) (map[string]string, error) {
	site := strings.TrimRight(creds.SiteURL, "/")
	token, err := c.login(ctx, site, creds)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("workspaceId", creds.ProjectID)
	q.Set("environment", ref.Environment)
	q.Set("secretPath", ref.Path)
	q.Set("include_imports", "true")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site+"/api/v3/secrets/raw?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	var out struct {
		Secrets []secret `json:"secrets"`
		Imports []struct {
			Secrets []secret `json:"secrets"`
		} `json:"imports"`
	}
	if err := c.do(req, &out); err != nil {
		return nil, fmt.Errorf("fetch secrets %s (%s): %w", ref.Path, ref.Environment, err)
	}
	vals := map[string]string{}
	for _, imp := range out.Imports {
		for _, s := range imp.Secrets {
			vals[s.Key] = s.Value
		}
	}
	for _, s := range out.Secrets {
		vals[s.Key] = s.Value
	}
	return vals, nil
}

// Verify checks that creds can log in.
func (c *Client) Verify(ctx context.Context, creds Credentials) error {
	_, err := c.login(ctx, strings.TrimRight(creds.SiteURL, "/"), creds)
	return err
}

type secret struct {
	Key   string `json:"secretKey"`
	Value string `json:"secretValue"`
}

func (c *Client) login(ctx context.Context, site string, creds Credentials) (string, error) {
	body, _ := json.Marshal(map[string]string{"clientId": creds.ClientID, "clientSecret": creds.ClientSecret})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, site+"/api/v1/auth/universal-auth/login", strings.NewReader(string(body)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	var out struct {
		AccessToken string `json:"accessToken"`
	}
	if err := c.do(req, &out); err != nil {
		return "", fmt.Errorf("infisical login: %w", err)
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("infisical login: no access token in response")
	}
	return out.AccessToken, nil
}

func (c *Client) do(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// The URL never carries credentials, so the error is safe to show.
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		if e.Message == "" {
			e.Message = http.StatusText(resp.StatusCode)
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, e.Message)
	}
	return json.Unmarshal(b, out)
}
