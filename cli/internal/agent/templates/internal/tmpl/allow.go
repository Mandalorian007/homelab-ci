package tmpl

import (
	"fmt"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
)

// CheckAllowed is the allowlist gate of the host-level templates (native
// and compose). It runs before anything touches the device. settings is
// read on every call, so an allowlist change applies to the next deploy
// without restarting the agent; a nil func or result allows nothing.
func CheckAllowed(settings func() (*config.HostSettings, error), rep agent.Reporter, repo, template string) (*config.HostSettings, error) {
	s := &config.HostSettings{}
	if settings != nil {
		got, err := settings()
		if err != nil {
			return nil, fmt.Errorf("read this device's allowlist: %w", err)
		}
		if got != nil {
			s = got
		}
	}
	if !config.RepoAllowed(s.Allow, repo) {
		rep.Logf("refusing: %s is not on this device's allowlist, which %s deploys need; nothing was run", repo, template)
		return nil, fmt.Errorf("%s is %w. The device's owner can allow it with: hl agent allow %s", repo, config.ErrNotAllowed, repo)
	}
	return s, nil
}
