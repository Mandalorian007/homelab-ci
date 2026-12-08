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
	Native         *NativeConfig    `json:"native,omitempty"`
}

// NativeConfig is this device's own settings for the native template. Only
// the device's owner can change it: the control plane never sends it and
// can't widen it.
type NativeConfig struct {
	// Allow lists the repos that may run native deploys here: "owner/repo",
	// or "owner/*" for every repo of an owner. Matching ignores case. An
	// empty list allows nothing.
	Allow []string `json:"allow,omitempty"`
	// Path, when set, is the PATH native deploy scripts run with. When
	// empty, the agent uses the user's login-shell PATH plus common tool
	// directories (see the native template docs).
	Path string `json:"path,omitempty"`
}

// ValidNativeAllowEntry reports whether s is "owner/repo" or "owner/*".
func ValidNativeAllowEntry(s string) bool {
	owner, repo, ok := strings.Cut(s, "/")
	if !ok || !nameRe(owner) {
		return false
	}
	return repo == "*" || nameRe(repo)
}

// NativeAllowed reports whether allow permits native deploys of repo
// ("owner/name"). Invalid entries match nothing.
func NativeAllowed(allow []string, repo string) bool {
	owner, _, ok := strings.Cut(repo, "/")
	if !ok {
		return false
	}
	for _, e := range allow {
		e = strings.TrimSpace(e)
		if !ValidNativeAllowEntry(e) {
			continue
		}
		if strings.EqualFold(e, repo) || strings.EqualFold(e, owner+"/*") {
			return true
		}
	}
	return false
}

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
