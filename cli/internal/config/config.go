// Package config reads and writes the hl config file and resolves local paths.
//
// The file lives at $XDG_CONFIG_HOME/homelab-ci/config.json (default
// ~/.config/homelab-ci/config.json) and is always written with mode 0600,
// because it holds the session token, the agent token and Infisical
// credentials.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config is the whole config file.
type Config struct {
	Server string       `json:"server,omitempty"`
	Token  string       `json:"token,omitempty"` // user session token from hl login
	Agent  *AgentConfig `json:"agent,omitempty"`
}

// AgentConfig is written by hl agent enroll and hl agent infisical login.
type AgentConfig struct {
	DeviceID       string           `json:"deviceId,omitempty"`
	Name           string           `json:"name,omitempty"`
	Labels         []string         `json:"labels,omitempty"`
	InstallationID int64            `json:"installationId,omitempty"`
	AgentToken     string           `json:"agentToken,omitempty"`
	Infisical      *InfisicalConfig `json:"infisical,omitempty"`

	// Allow lists the repos that may run host-level deploys (the native and
	// compose templates) on this device: "owner/repo", or "owner/*" for
	// every repo of an owner. Matching ignores case. An empty list allows
	// nothing. Only the device's owner can change it: the control plane
	// never sends it and can't widen it.
	Allow []string `json:"allow,omitempty"`

	Native *NativeConfig `json:"native,omitempty"`
}

// NativeConfig is this device's own settings for the native template.
type NativeConfig struct {
	// Allow is the old home of the allowlist (agent.native.allow). Loading
	// the config moves its entries into AgentConfig.Allow, so it is empty
	// after a load and is never written again.
	Allow []string `json:"allow,omitempty"`
	// Path, when set, is the PATH native deploy scripts run with. When
	// empty, the agent uses the user's login-shell PATH plus common tool
	// directories (see the native template docs).
	Path string `json:"path,omitempty"`
}

// HostSettings is what the host-level templates read from the config file
// at the start of every job, so a change applies without a restart.
type HostSettings struct {
	Allow      []string // agent.allow
	NativePath string   // agent.native.path
}

// HostSettings returns a's host-level settings. A nil a allows nothing.
func (a *AgentConfig) HostSettings() *HostSettings {
	s := &HostSettings{}
	if a == nil {
		return s
	}
	s.Allow = append(s.Allow, a.Allow...)
	if a.Native != nil {
		s.NativePath = a.Native.Path
	}
	return s
}

// migrate moves the pre-compose allowlist, agent.native.allow, into
// agent.allow: one list for both host-level templates. Entries are merged
// without duplicates (ignoring case). It reports whether anything moved.
func (c *Config) migrate() bool {
	if c.Agent == nil || c.Agent.Native == nil || len(c.Agent.Native.Allow) == 0 {
		return false
	}
	for _, e := range c.Agent.Native.Allow {
		if e = strings.TrimSpace(e); e != "" && !containsFold(c.Agent.Allow, e) {
			c.Agent.Allow = append(c.Agent.Allow, e)
		}
	}
	c.Agent.Native.Allow = nil
	if c.Agent.Native.Path == "" {
		c.Agent.Native = nil
	}
	return true
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// ValidAllowEntry reports whether s is "owner/repo" or "owner/*".
func ValidAllowEntry(s string) bool {
	owner, repo, ok := strings.Cut(s, "/")
	if !ok || !nameRe(owner) {
		return false
	}
	return repo == "*" || nameRe(repo)
}

// RepoAllowed reports whether allow permits host-level deploys of repo
// ("owner/name"). Invalid entries match nothing.
func RepoAllowed(allow []string, repo string) bool {
	owner, _, ok := strings.Cut(repo, "/")
	if !ok {
		return false
	}
	for _, e := range allow {
		e = strings.TrimSpace(e)
		if !ValidAllowEntry(e) {
			continue
		}
		if strings.EqualFold(e, repo) || strings.EqualFold(e, owner+"/*") {
			return true
		}
	}
	return false
}

// ErrNotAllowed is returned by a host-level template (native, compose)
// when the repo isn't on this device's allowlist.
var ErrNotAllowed = errors.New("not on this device's allowlist")

func nameRe(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > 100 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// InfisicalConfig holds the device's Infisical Universal Auth machine identity.
type InfisicalConfig struct {
	SiteURL      string `json:"siteUrl,omitempty"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	ProjectID    string `json:"projectId,omitempty"` // default project; optional
}

// DefaultInfisicalURL is used when no site URL is configured.
const DefaultInfisicalURL = "https://app.infisical.com"

// Dir returns the config directory.
func Dir() (string, error) {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "homelab-ci"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "homelab-ci"), nil
}

// Path returns the config file path.
func Path() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.json"), nil
}

// DataDir returns where the agent keeps releases and state
// ($XDG_DATA_HOME/homelab-ci, default ~/.local/share/homelab-ci).
func DataDir() (string, error) {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "homelab-ci"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "homelab-ci"), nil
}

// Load reads the config file. A missing file is an empty config, not an error.
func Load() (*Config, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	return LoadFile(p)
}

// LoadFile reads the config from path.
func LoadFile(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	// Older configs keep the allowlist under agent.native.allow. It moves
	// in memory here, so every reader sees agent.allow; the next save
	// writes the new layout.
	c.migrate()
	return &c, nil
}

// Save writes the config file atomically with mode 0600.
func (c *Config) Save() error {
	p, err := Path()
	if err != nil {
		return err
	}
	return c.SaveFile(p)
}

// SaveFile writes the config to path atomically with mode 0600.
func (c *Config) SaveFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// NormalizeServer trims whitespace and trailing slashes from a server URL.
func NormalizeServer(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}
