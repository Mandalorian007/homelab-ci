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

// loadNativeSettings re-reads the config file, so allowlist changes apply
// to the next native deploy without restarting the agent.
func loadNativeSettings() (*config.NativeConfig, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if cfg.Agent == nil {
		return nil, nil
	}
	return cfg.Agent.Native, nil
}

func (a *app) agentNativeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "native",
		Short: "Manage which repos may run native deploys on this device",
		Long: "The native template runs a repo's own script on this device, as your user. Only repos on this\n" +
			"device's allowlist may do that. The list lives in this device's config file; the control plane\n" +
			"can't change it. Entries are owner/repo, or owner/* for all of an owner's repos.",
	}
	cmd.AddCommand(a.agentNativeListCmd(), a.agentNativeAllowCmd(), a.agentNativeRemoveCmd())
	return cmd
}

func (a *app) nativeResult(allow []string, path string) error {
	if allow == nil {
		allow = []string{}
	}
	return a.p.Result(map[string]any{"allow": allow, "path": path}, func(w io.Writer) {
		if len(allow) == 0 {
			fmt.Fprintln(w, "No repos may run native deploys on this device.")
		} else {
			fmt.Fprintln(w, "Repos allowed to run native deploys on this device:")
			for _, e := range allow {
				fmt.Fprintf(w, "  %s\n", e)
			}
		}
		if path != "" {
			fmt.Fprintf(w, "Deploy scripts run with PATH=%s\n", path)
		}
	})
}

func (a *app) nativeSettings() *config.NativeConfig {
	if a.cfg.Agent == nil {
		a.cfg.Agent = &config.AgentConfig{}
	}
	if a.cfg.Agent.Native == nil {
		a.cfg.Agent.Native = &config.NativeConfig{}
	}
	return a.cfg.Agent.Native
}

func (a *app) agentNativeListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "Show this device's native allowlist",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(*cobra.Command, []string) error {
			var n config.NativeConfig
			if a.cfg.Agent != nil && a.cfg.Agent.Native != nil {
				n = *a.cfg.Agent.Native
			}
			return a.nativeResult(n.Allow, n.Path)
		},
	}
}

func (a *app) agentNativeAllowCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "allow <owner/repo|owner/*>...",
		Short:   "Allow repos to run native deploys on this device",
		Example: "  hl agent native allow acme/host-tool\n  hl agent native allow acme/*",
		Args:    usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			n := a.nativeSettings()
			for _, e := range args {
				e = strings.TrimSpace(e)
				if !config.ValidNativeAllowEntry(e) {
					return output.Errorf("usage", "%q is not owner/repo or owner/*", e)
				}
				if !slices.ContainsFunc(n.Allow, func(x string) bool { return strings.EqualFold(x, e) }) {
					n.Allow = append(n.Allow, e)
				}
			}
			if err := a.cfg.Save(); err != nil {
				return output.Errorf("config", "save config: %v", err)
			}
			return a.nativeResult(n.Allow, n.Path)
		},
	}
}

func (a *app) agentNativeRemoveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <owner/repo|owner/*>...",
		Short: "Stop repos from running native deploys on this device",
		Args:  usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(_ *cobra.Command, args []string) error {
			n := a.nativeSettings()
			for _, e := range args {
				before := len(n.Allow)
				n.Allow = slices.DeleteFunc(n.Allow, func(x string) bool { return strings.EqualFold(x, strings.TrimSpace(e)) })
				if len(n.Allow) == before {
					return output.Errorf("not_found", "%s is not on the allowlist", e)
				}
			}
			if err := a.cfg.Save(); err != nil {
				return output.Errorf("config", "save config: %v", err)
			}
			return a.nativeResult(n.Allow, n.Path)
		},
	}
}
