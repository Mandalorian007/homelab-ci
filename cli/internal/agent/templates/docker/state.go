package docker

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Release is one deployed sha on this device.
type Release struct {
	Sha         string    `json:"sha"`
	Image       string    `json:"image"`
	Dir         string    `json:"dir"`
	ComposeFile string    `json:"composeFile"`
	DeployedAt  time.Time `json:"deployedAt"`
}

// State is state/<owner>-<repo>.json: what is running now and what ran
// before it, so a failed deploy can be rolled back without the network.
type State struct {
	Current  *Release `json:"current,omitempty"`
	Previous *Release `json:"previous,omitempty"`
}

func loadState(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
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
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// promote records rel as current. The old current becomes previous unless
// it is the same sha (a redeploy).
func (s *State) promote(rel Release) {
	if s.Current != nil && s.Current.Sha != rel.Sha {
		s.Previous = s.Current
	}
	s.Current = &rel
}

// rollbackTarget is the release to restore when deploying sha fails.
func (s *State) rollbackTarget(sha string) *Release {
	if s.Current != nil && s.Current.Sha != sha {
		return s.Current
	}
	if s.Previous != nil && s.Previous.Sha != sha {
		return s.Previous
	}
	return nil
}
