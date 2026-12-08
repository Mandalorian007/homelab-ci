// Package infisical fetches secrets with a Universal Auth machine identity
// over Infisical's plain HTTP API (no SDK).
package infisical

import (
	"context"
	"encoding/json"
	"errors"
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

// Credentials is a Universal Auth machine identity. ProjectID is the
// device's default project, used only when no project is named after the
// repo; it may be empty.
type Credentials struct {
	SiteURL      string
	ClientID     string
	ClientSecret string
	ProjectID    string
}

// Project is the Infisical project a deploy read its secrets from.
type Project struct {
	ID       string
	Name     string // empty when the fallback project was not in the list
	Fallback bool   // true when no project is named after the repo
}

// Client talks to one Infisical instance.
type Client struct {
	HTTP *http.Client
}

// NewClient returns a Client with a sensible timeout.
func NewClient() *Client { return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}} }

// Fetch logs in with creds, picks the project for repo (see ResolveProject)
// and returns the secrets at ref as key → value, plus the project used.
// Imported secrets are included; secrets defined at the path win.
func (c *Client) Fetch(ctx context.Context, creds Credentials, repo string, ref Ref) (map[string]string, Project, error) {
	site := strings.TrimRight(creds.SiteURL, "/")
	token, err := c.login(ctx, site, creds)
	if err != nil {
		return nil, Project{}, err
	}
	proj, err := c.resolveProject(ctx, site, token, repo, creds.ProjectID)
	if err != nil {
		return nil, Project{}, err
	}
	q := url.Values{}
	q.Set("workspaceId", proj.ID)
	q.Set("environment", ref.Environment)
	q.Set("secretPath", ref.Path)
	q.Set("include_imports", "true")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site+"/api/v3/secrets/raw?"+q.Encode(), nil)
	if err != nil {
		return nil, Project{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	var out struct {
		Secrets []secret `json:"secrets"`
		Imports []struct {
			Secrets []secret `json:"secrets"`
		} `json:"imports"`
	}
	if err := c.do(req, &out); err != nil {
		return nil, Project{}, fmt.Errorf("fetch secrets %s (%s) from project %s: %w", ref.Path, ref.Environment, proj.ID, err)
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
	return vals, proj, nil
}

// ResolveProject logs in with creds and picks the project for repo
// ("owner/name" or "name"): the project the identity can access whose
// name equals the repo name, case-insensitive; else creds.ProjectID, the
// device's default; else an error.
func (c *Client) ResolveProject(ctx context.Context, creds Credentials, repo string) (Project, error) {
	site := strings.TrimRight(creds.SiteURL, "/")
	token, err := c.login(ctx, site, creds)
	if err != nil {
		return Project{}, err
	}
	return c.resolveProject(ctx, site, token, repo, creds.ProjectID)
}

func (c *Client) resolveProject(ctx context.Context, site, token, repo, fallbackID string) (Project, error) {
	name := repo
	if i := strings.LastIndex(repo, "/"); i >= 0 {
		name = repo[i+1:]
	}
	if name == "" {
		return Project{}, fmt.Errorf("env: invalid repo name %q", repo)
	}
	projects, err := c.listProjects(ctx, site, token)
	if err != nil {
		return Project{}, fmt.Errorf("list Infisical projects: %w", err)
	}
	var exact, folded []project
	for _, p := range projects {
		if p.Type != "" && p.Type != "secret-manager" {
			continue // a PKI, KMS, SSH… project can't hold the deploy's secrets
		}
		if p.Name == name {
			exact = append(exact, p)
		} else if strings.EqualFold(p.Name, name) {
			folded = append(folded, p)
		}
	}
	matches := exact
	if len(matches) == 0 {
		matches = folded
	}
	switch {
	case len(matches) == 1:
		return Project{ID: matches[0].id(), Name: matches[0].Name}, nil
	case len(matches) > 1:
		return Project{}, fmt.Errorf("env: %d Infisical projects are named %q; rename all but one", len(matches), name)
	case fallbackID != "":
		p := Project{ID: fallbackID, Fallback: true}
		for _, q := range projects {
			if q.id() == fallbackID {
				p.Name = q.Name
			}
		}
		return p, nil
	}
	return Project{}, fmt.Errorf("env: no Infisical project named %q for repo %s, and this device has no default project. "+
		"Create an Infisical project named %q and add this device's machine identity to it (viewer is enough)", name, repo, name)
}

// project is one entry of the project list. Infisical has returned the id
// as "id" and, in older versions, also as "_id".
type project struct {
	ID    string `json:"id"`
	OldID string `json:"_id"`
	Name  string `json:"name"`
	Type  string `json:"type"`
}

func (p project) id() string {
	if p.ID != "" {
		return p.ID
	}
	return p.OldID
}

// listProjects returns every project the identity is a member of. It uses
// GET /api/v1/projects ({"projects": [...]}) and, on instances that predate
// it (404), GET /api/v1/workspace ({"workspaces": [...]}). Both page with
// limit/offset and report totalCount.
func (c *Client) listProjects(ctx context.Context, site, token string) ([]project, error) {
	const pageSize = 100
	paths := []string{"/api/v1/projects", "/api/v1/workspace"}
	var all []project
	for offset, pages := 0, 0; pages < 100; pages++ {
		q := url.Values{}
		q.Set("limit", fmt.Sprint(pageSize))
		q.Set("offset", fmt.Sprint(offset))
		var out struct {
			Projects   []project `json:"projects"`
			Workspaces []project `json:"workspaces"`
			TotalCount *int      `json:"totalCount"`
		}
		for {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, site+paths[0]+"?"+q.Encode(), nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("Authorization", "Bearer "+token)
			err = c.do(req, &out)
			if err == nil {
				break
			}
			var he *httpError
			if errors.As(err, &he) && he.Status == http.StatusNotFound && len(paths) > 1 && offset == 0 {
				paths = paths[1:]
				continue
			}
			return nil, err
		}
		page := append(out.Projects, out.Workspaces...)
		all = append(all, page...)
		offset += len(page)
		if len(page) == 0 || out.TotalCount == nil || offset >= *out.TotalCount {
			break
		}
	}
	return all, nil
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
		return &httpError{Status: resp.StatusCode, Message: e.Message}
	}
	return json.Unmarshal(b, out)
}

type httpError struct {
	Status  int
	Message string
}

func (e *httpError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message) }
