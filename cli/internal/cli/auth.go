package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/auth"
	"github.com/Mandalorian007/homelab-ci/cli/internal/output"
)

func (a *app) loginCmd() *cobra.Command {
	var noBrowser bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Sign in with the device flow (opens the browser)",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			server, err := a.serverURL()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			flow := auth.NewDeviceFlow(server)
			code, err := flow.RequestCode(ctx)
			if err != nil {
				return output.Errorf("login_failed", "start login: %v", err)
			}
			// The prompt is for a person; in JSON mode it goes to stderr.
			a.p.Infof("Open %s\nand confirm the code: %s", code.URL(), code.UserCode)
			if !noBrowser {
				_ = a.openBrowser(code.URL())
			}
			a.p.Infof("Waiting for approval…")
			tok, err := flow.Poll(ctx, code)
			if err != nil {
				return output.Errorf("login_failed", "%v", err)
			}
			a.cfg.Server = server
			a.cfg.Token = tok.AccessToken
			if err := a.cfg.Save(); err != nil {
				return output.Errorf("config", "save config: %v", err)
			}
			result := map[string]any{"server": server, "user": nil}
			var me *api.Me
			if c, err := a.userClient(); err == nil {
				if m, err := c.GetMe(ctx); err == nil {
					me = m
					result["user"] = m.User
				}
			}
			return a.p.Result(result, func(w io.Writer) {
				if me != nil {
					fmt.Fprintf(w, "✓ Logged in to %s as %s\n", server, displayUser(me.User))
				} else {
					fmt.Fprintf(w, "✓ Logged in to %s\n", server)
				}
			})
		},
	}
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "print the URL without opening a browser")
	return cmd
}

func displayUser(u api.User) string {
	switch {
	case str(u.GithubLogin) != "":
		return "@" + *u.GithubLogin
	case u.Name != "":
		return u.Name
	case u.Email != "":
		return u.Email
	}
	return u.Id
}

func (a *app) logoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Sign out and forget the saved session",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if a.cfg.Token != "" {
				if server, err := a.serverURL(); err == nil {
					signOut(cmd.Context(), server, a.cfg.Token)
				}
			}
			a.cfg.Token = ""
			if err := a.cfg.Save(); err != nil {
				return output.Errorf("config", "save config: %v", err)
			}
			return a.p.Result(map[string]bool{"loggedOut": true}, func(w io.Writer) {
				fmt.Fprintln(w, "Logged out.")
			})
		},
	}
}

// signOut revokes the session server-side. It is best effort.
func signOut(ctx context.Context, server, token string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server+"/api/auth/sign-out", nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
	}
}

func (a *app) whoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the signed-in user and their installations",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.userClient()
			if err != nil {
				return err
			}
			me, err := c.GetMe(cmd.Context())
			if err != nil {
				return err
			}
			server, _ := a.serverURL()
			res := map[string]any{"server": server, "user": me.User, "installations": me.Installations}
			return a.p.Result(res, func(w io.Writer) {
				fmt.Fprintf(w, "%s on %s\n", displayUser(me.User), server)
				if len(me.Installations) == 0 {
					fmt.Fprintln(w, "\nNo installations: install the GitHub App on an account first.")
					return
				}
				fmt.Fprintln(w)
				rows := [][]string{}
				for _, in := range me.Installations {
					rows = append(rows, []string{in.AccountLogin, output.Dash(string(in.AccountType)), fmt.Sprint(in.Id)})
				}
				output.Table(w, []string{"INSTALLATION", "TYPE", "ID"}, rows)
			})
		},
	}
}
