package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
	"github.com/Mandalorian007/homelab-ci/cli/internal/output"
)

// loadHostSettings re-reads the config file, so allowlist changes apply
// to the next native or compose deploy without restarting the agent.
func loadHostSettings() (*config.HostSettings, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	return cfg.Agent.HostSettings(), nil
}

const allowLong = "The native and compose templates run a repo's own code on this device with host access: a deploy\n" +
	"script as your user, or a Compose file that can mount any path. Only repos on this device's allowlist\n" +
	"may do that. The list lives in this device's config file (agent.allow); the control plane can't change\n" +
	"it. Entries are owner/repo, or owner/* for all of an owner's repos. docker deploys don't use it."

func (a *app) allowResult(allow []string) error {
	var path string
	if a.cfg.Agent != nil && a.cfg.Agent.Native != nil {
		path = a.cfg.Agent.Native.Path
	}
	if allow == nil {
		allow = []string{}
	}
	return a.p.Result(map[string]any{"allow": allow, "path": path}, func(w io.Writer) {
		if len(allow) == 0 {
			fmt.Fprintln(w, "No repos may run native or compose deploys on this device.")
		} else {
			fmt.Fprintln(w, "Repos allowed to run native and compose deploys on this device:")
			for _, e := range allow {
				fmt.Fprintf(w, "  %s\n", e)
			}
		}
		if path != "" {
			fmt.Fprintf(w, "Native deploy scripts run with PATH=%s\n", path)
		}
	})
}

func (a *app) agentSettings() *config.AgentConfig {
	if a.cfg.Agent == nil {
		a.cfg.Agent = &config.AgentConfig{}
	}
	return a.cfg.Agent
}

func (a *app) agentListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Show this device's allowlist for native and compose deploys",
		Long:  allowLong,
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			var allow []string
			if a.cfg.Agent != nil {
				allow = a.cfg.Agent.Allow
			}
			return a.allowResult(allow)
		},
	}
}

func (a *app) agentAllowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "allow <owner/repo|owner/*>...",
		Short:   "Allow repos to run native and compose deploys on this device",
		Long:    allowLong,
		Example: "  hl agent allow acme/host-tool\n  hl agent allow acme/*",
		Args:    usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			ag := a.agentSettings()
			for _, e := range args {
				e = strings.TrimSpace(e)
				if !config.ValidAllowEntry(e) {
					return output.Errorf("usage", "%q is not owner/repo or owner/*", e)
				}
				if !slices.ContainsFunc(ag.Allow, func(x string) bool { return strings.EqualFold(x, e) }) {
					ag.Allow = append(ag.Allow, e)
				}
			}
			if err := a.cfg.Save(); err != nil {
				return output.Errorf("config", "save config: %v", err)
			}
			return a.allowResult(ag.Allow)
		},
	}
}

func (a *app) agentRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <owner/repo|owner/*>...",
		Short: "Stop repos from running native and compose deploys on this device",
		Long:  allowLong,
		Args:  usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			ag := a.agentSettings()
			for _, e := range args {
				before := len(ag.Allow)
				ag.Allow = slices.DeleteFunc(ag.Allow, func(x string) bool { return strings.EqualFold(x, strings.TrimSpace(e)) })
				if len(ag.Allow) == before {
					return output.Errorf("not_found", "%s is not on the allowlist", e)
				}
			}
			if err := a.cfg.Save(); err != nil {
				return output.Errorf("config", "save config: %v", err)
			}
			return a.allowResult(ag.Allow)
		},
	}
}

// agentNativeCmd keeps the old `hl agent native allow|list|remove`
// commands working. They manage the same list as `hl agent allow`.
func (a *app) agentNativeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "native",
		Short:  "Alias of hl agent allow, list and remove",
		Long:   allowLong + "\n\nThese commands are kept for compatibility; use hl agent allow, list and remove.",
		Hidden: true,
	}
	cmd.AddCommand(a.agentListCmd(), a.agentAllowCmd(), a.agentRemoveCmd())
	return cmd
}
