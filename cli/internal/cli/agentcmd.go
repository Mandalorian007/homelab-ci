package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/runner"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/templates/compose"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/templates/docker"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/templates/native"
	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
	"github.com/Mandalorian007/homelab-ci/cli/internal/infisical"
	"github.com/Mandalorian007/homelab-ci/cli/internal/output"
)

func (a *app) agentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Enroll this device and run the deploy agent",
	}
	inf := &cobra.Command{Use: "infisical", Short: "Configure this device's Infisical identity"}
	inf.AddCommand(a.agentInfisicalLoginCmd())
	cmd.AddCommand(a.agentEnrollCmd(), a.agentRunCmd(), inf, a.agentAllowCmd(), a.agentListCmd(), a.agentRemoveCmd(), a.agentNativeCmd())
	return cmd
}

func platform() string { return runtime.GOOS + "/" + runtime.GOARCH }

func splitLabels(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, ",") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func defaultDeviceName() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	h, _, _ = strings.Cut(h, ".")
	return strings.ToLower(h)
}

func (a *app) agentEnrollCmd() *cobra.Command {
	var name, labels, installation string
	var force bool
	cmd := &cobra.Command{
		Use:   "enroll",
		Short: "Register this device with the control plane and store its agent token",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if a.cfg.Agent != nil && a.cfg.Agent.AgentToken != "" && !force {
				return output.Errorf("already_enrolled", "this device is already enrolled as %q; pass --force to enroll again", a.cfg.Agent.Name)
			}
			if name == "" {
				name = defaultDeviceName()
			}
			if name == "" {
				return output.Errorf("usage", "--name is required")
			}
			c, err := a.userClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			me, err := c.GetMe(ctx)
			if err != nil {
				return err
			}
			inst, err := pickInstallation(me.Installations, installation)
			if err != nil {
				return err
			}
			res, err := c.CreateDevice(ctx, api.CreateDeviceRequest{InstallationId: inst.Id, Name: name, Labels: splitLabels(labels)})
			if err != nil {
				return ownerOnly(err, fmt.Sprintf("enroll %q", name), inst.AccountLogin)
			}
			if res.AgentToken == "" {
				return output.Errorf("bad_response", "the server returned no agent token")
			}
			prev := a.cfg.Agent
			a.cfg.Agent = &config.AgentConfig{
				DeviceID: res.Device.Id.String(), Name: res.Device.Name, Labels: res.Device.Labels,
				InstallationID: int64(inst.Id), AgentToken: res.AgentToken,
			}
			if prev != nil {
				a.cfg.Agent.Infisical = prev.Infisical
			}
			if a.cfg.Server == "" {
				a.cfg.Server, _ = a.serverURL()
			}
			if err := a.cfg.Save(); err != nil {
				return output.Errorf("config", "save config: %v", err)
			}
			// Never print the agent token.
			return a.p.Result(map[string]any{"device": res.Device, "installation": inst}, func(w io.Writer) {
				fmt.Fprintf(w, "✓ Enrolled as %q in %s  labels: [%s]\n", res.Device.Name, inst.AccountLogin, strings.Join(res.Device.Labels, ", "))
				fmt.Fprintln(w, "Next: hl agent infisical login (if your services use env:), then hl agent run")
			})
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "device name (default: the hostname)")
	cmd.Flags().StringVar(&labels, "labels", "", "comma-separated labels, e.g. macos,arm64")
	cmd.Flags().StringVar(&installation, "installation", "", "GitHub account login of the installation (needed if you have several)")
	cmd.Flags().BoolVar(&force, "force", false, "enroll again, replacing the stored agent token")
	return cmd
}

func pickInstallation(insts []api.Installation, login string) (api.Installation, error) {
	if login != "" {
		for _, in := range insts {
			if strings.EqualFold(in.AccountLogin, login) {
				return in, nil
			}
		}
		return api.Installation{}, output.Errorf("not_found", "no installation for account %q", login)
	}
	switch len(insts) {
	case 0:
		return api.Installation{}, output.Errorf("no_installation", "you have no GitHub App installations: install the App first")
	case 1:
		return insts[0], nil
	}
	var names []string
	for _, in := range insts {
		names = append(names, in.AccountLogin)
	}
	return api.Installation{}, output.Errorf("usage", "pick an installation with --installation (one of: %s)", strings.Join(names, ", "))
}

func (a *app) agentInfisicalLoginCmd() *cobra.Command {
	var clientID, clientSecret, projectID, siteURL string
	var noVerify bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Store this device's Infisical Universal Auth machine identity",
		Long: "Store this device's Infisical Universal Auth machine identity in the local config (mode 0600).\n" +
			"The client secret can come from --client-secret, $INFISICAL_CLIENT_SECRET, or stdin (--client-secret -),\n" +
			"so it needn't appear in shell history.\n\n" +
			"Each deploy reads its secrets from the Infisical project named after the repo (case-insensitive),\n" +
			"so add this identity to every such project (viewer is enough). --project-id is optional: it names\n" +
			"a default project, used when no project is named after the repo.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if clientSecret == "" {
				clientSecret = os.Getenv("INFISICAL_CLIENT_SECRET")
			}
			if clientSecret == "-" || clientSecret == "" {
				a.p.Infof("Client secret: ")
				line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
				if err != nil && line == "" {
					return output.Errorf("usage", "no client secret given")
				}
				clientSecret = strings.TrimSpace(line)
			}
			if clientID == "" || clientSecret == "" {
				return output.Errorf("usage", "--client-id and --client-secret are required")
			}
			if siteURL == "" {
				siteURL = config.DefaultInfisicalURL
			}
			creds := &config.InfisicalConfig{SiteURL: config.NormalizeServer(siteURL), ClientID: clientID, ClientSecret: clientSecret, ProjectID: projectID}
			if !noVerify {
				err := infisical.NewClient().Verify(cmd.Context(), infisical.Credentials{SiteURL: creds.SiteURL, ClientID: clientID, ClientSecret: clientSecret})
				if err != nil {
					return output.Errorf("infisical_login_failed", "%v", err)
				}
			}
			if a.cfg.Agent == nil {
				a.cfg.Agent = &config.AgentConfig{}
			}
			a.cfg.Agent.Infisical = creds
			if err := a.cfg.Save(); err != nil {
				return output.Errorf("config", "save config: %v", err)
			}
			res := map[string]any{"siteUrl": creds.SiteURL, "clientId": clientID, "projectId": projectID, "verified": !noVerify}
			return a.p.Result(res, func(w io.Writer) {
				fmt.Fprintf(w, "✓ Stored the Infisical identity (%s)\n", creds.SiteURL)
				if projectID != "" {
					fmt.Fprintf(w, "  Default project %s, used when no project is named after the repo\n", projectID)
				} else {
					fmt.Fprintln(w, "  Deploys use the project named after each repo; no default project")
				}
			})
		},
	}
	cmd.Flags().StringVar(&clientID, "client-id", "", "Universal Auth client ID")
	cmd.Flags().StringVar(&clientSecret, "client-secret", "", "Universal Auth client secret, or - to read it from stdin")
	cmd.Flags().StringVar(&projectID, "project-id", "", "optional default Infisical project ID, used when no project is named after the repo")
	cmd.Flags().StringVar(&siteURL, "site-url", "", "Infisical URL (default "+config.DefaultInfisicalURL+")")
	cmd.Flags().BoolVar(&noVerify, "no-verify", false, "store without testing the login")
	return cmd
}

func (a *app) agentRunCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "run",
		Short: "Run the agent: heartbeat, claim jobs and deploy them one at a time",
		Long: "Run the agent in the foreground. It heartbeats every 15 s, claims a job every 5 s and runs one at a time.\n" +
			"The first SIGINT/SIGTERM stops claiming and lets the current job finish; a second one aborts it.\n" +
			"With --json, the agent's own log is NDJSON on stdout.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			ag := a.cfg.Agent
			if ag == nil || ag.AgentToken == "" {
				return output.Errorf("not_enrolled", "this device is not enrolled: run hl agent enroll")
			}
			server, err := a.serverURL()
			if err != nil {
				return err
			}
			dataDir, err := config.DataDir()
			if err != nil {
				return err
			}

			var handler slog.Handler = slog.NewTextHandler(a.errw, nil)
			if a.json {
				handler = slog.NewJSONHandler(a.out, nil)
			}
			log := slog.New(handler)
			if _, err := exec.LookPath("docker"); err != nil {
				log.Warn("docker is not on PATH; docker jobs will fail")
			}

			var creds *infisical.Credentials
			if ag.Infisical != nil {
				creds = &infisical.Credentials{SiteURL: ag.Infisical.SiteURL, ClientID: ag.Infisical.ClientID,
					ClientSecret: ag.Infisical.ClientSecret, ProjectID: ag.Infisical.ProjectID}
				if creds.SiteURL == "" {
					creds.SiteURL = config.DefaultInfisicalURL
				}
			}

			client := a.newClient(server, ag.AgentToken)
			agt := &agent.Agent{
				API:      client,
				Name:     ag.Name,
				Version:  Version,
				Platform: platform(),
				Labels:   ag.Labels,
				Log:      log,
				Executors: map[api.Template]agent.Executor{
					api.TemplateDocker: &docker.Executor{Runner: runner.Exec{}, Secrets: infisical.NewClient(), Infisical: creds, DataDir: dataDir},
					api.TemplateNative: &native.Executor{Runner: runner.Exec{}, Secrets: infisical.NewClient(), Infisical: creds, DataDir: dataDir,
						Settings: loadHostSettings},
					api.TemplateCompose: &compose.Executor{Runner: runner.Exec{}, Secrets: infisical.NewClient(), Infisical: creds, DataDir: dataDir,
						Settings: loadHostSettings},
				},
			}

			// cmd.Context() is cancelled on the first signal (see Main): stop
			// claiming. A second signal cancels hard: abort the running job.
			soft := cmd.Context()
			hard, abort := context.WithCancel(context.Background())
			defer abort()
			sigs := make(chan os.Signal, 2)
			signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
			defer signal.Stop(sigs)
			go func() {
				<-sigs
				log.Info("stopping: finishing the current job (signal again to abort it)")
				select {
				case <-sigs:
					log.Warn("aborting the current job")
					abort()
				case <-hard.Done():
				}
			}()

			if err := agt.Run(soft, hard); err != nil {
				if errors.Is(err, agent.ErrUnauthorized) {
					return output.Errorf("unauthorized", "%v", err)
				}
				return err
			}
			return nil
		},
	}
}
