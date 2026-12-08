package compose

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
)

// Release is one successful compose deploy. It records where the secrets
// came from, never their values, so a rollback can fetch them again.
type Release struct {
	Sha        string                   `json:"sha"`
	Dir        string                   `json:"dir"`
	DeployID   int                      `json:"deployId"`
	File       string                   `json:"file"`
	Project    string                   `json:"project"`
	Env        *api.EnvSource           `json:"env,omitempty"`
	EnvFiles   map[string]api.EnvSource `json:"envFiles,omitempty"`
	DeployedAt time.Time                `json:"deployedAt"`
}

// State is what the agent remembers about a repo's compose deploys.
type State struct {
	Current  *Release `json:"current,omitempty"`
	Previous *Release `json:"previous,omitempty"`
}

func (s *State) promote(r Release) {
	s.Previous, s.Current = s.Current, &r
}

func loadState(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &State{}, nil
	}
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func saveState(path string, s *State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
