// Package cli wires the hl cobra commands.
package cli

import (
	"context"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
	"github.com/Mandalorian007/homelab-ci/cli/internal/output"
)

// Version is set at build time with -ldflags "-X .../internal/cli.Version=v0.1.0".
var Version = "dev"

// app is shared state for one hl invocation.
type app struct {
	json   bool
	server string

	out, errw io.Writer
	p         *output.Printer
	cfg       *config.Config

	// Hooks replaced in tests.
	newClient   func(server, token string) api.API
	openBrowser func(url string) error
	now         func() time.Time
}

func newApp(stdout, stderr io.Writer) *app {
	a := &app{out: stdout, errw: stderr, now: time.Now, openBrowser: openBrowser}
	a.newClient = func(server, token string) api.API {
		return api.New(server, token, userAgent())
	}
	return a
}

func userAgent() string {
	return "hl/" + Version + " (" + runtime.GOOS + "/" + runtime.GOARCH + ")"
}

// Main runs hl with args and returns the process exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a := newApp(stdout, stderr)
	root := a.rootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.ExecuteContext(ctx); err != nil {
		jsonMode := a.json || slices.Contains(args, "--json")
		output.PrintError(stderr, jsonMode, err)
		return 1
	}
	return 0
}

func (a *app) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "hl",
		Short:         "homelab-ci: merge to main, and the right box at home deploys it",
		Version:       Version,
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			a.p = &output.Printer{JSON: a.json, Out: a.out, Err: a.errw}
			cfg, err := config.Load()
			if err != nil {
				return output.Errorf("config", "%v", err)
			}
			a.cfg = cfg
			return nil
		},
	}
	root.PersistentFlags().BoolVar(&a.json, "json", false, "machine-readable output on stdout; errors as JSON on stderr")
	root.PersistentFlags().StringVar(&a.server, "server", "", "control plane URL (default $HL_SERVER, then the saved server)")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return output.Errorf("usage", "%v", err)
	})

	root.AddCommand(
		a.loginCmd(), a.logoutCmd(), a.whoamiCmd(),
		a.statusCmd(), a.deploysCmd(), a.logsCmd(), a.redeployCmd(), a.rollbackCmd(),
		a.devicesCmd(), a.agentCmd(),
	)
	return root
}

// usageArgs wraps a cobra.PositionalArgs so its errors get the usage code.
func usageArgs(f cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := f(cmd, args); err != nil {
			return output.Errorf("usage", "%v", err)
		}
		return nil
	}
}

// serverURL resolves the control plane: --server, then HL_SERVER, then config.
func (a *app) serverURL() (string, error) {
	for _, s := range []string{a.server, os.Getenv("HL_SERVER"), a.cfg.Server} {
		if s = config.NormalizeServer(s); s != "" {
			if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
				return "", output.Errorf("usage", "server %q must start with https:// or http://", s)
			}
			return s, nil
		}
	}
	return "", output.Errorf("no_server", "no server configured: pass --server, set HL_SERVER, or run hl login --server URL")
}

// userClient returns a client authenticated with the saved session.
func (a *app) userClient() (api.API, error) {
	s, err := a.serverURL()
	if err != nil {
		return nil, err
	}
	if a.cfg.Token == "" {
		return nil, output.Errorf("not_logged_in", "not logged in: run hl login")
	}
	return a.newClient(s, a.cfg.Token), nil
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() //nolint:errcheck
	return nil
}
