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
