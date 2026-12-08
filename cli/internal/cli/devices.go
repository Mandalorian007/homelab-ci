package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/output"
)

func (a *app) devicesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "List enrolled devices",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.userClient()
			if err != nil {
				return err
			}
			devs, err := c.ListDevices(cmd.Context())
			if err != nil {
				return err
			}
			return a.p.Result(devs, func(w io.Writer) {
				if len(devs) == 0 {
					fmt.Fprintln(w, "No devices yet. On the device, run: hl login, then hl agent enroll --name <name> --labels a,b")
					return
				}
				now := a.now()
				var rows [][]string
				for _, d := range devs {
					state, seen := "offline", "never"
					if d.Online { // the server decides (last seen within its window)
						state = "online"
					}
					if d.LastSeenAt != nil {
						seen = output.Age(now, *d.LastSeenAt) + " ago"
					}
					rows = append(rows, []string{d.Name, state, output.Dash(strings.Join(d.Labels, ",")),
						output.Dash(str(d.Platform)), output.Dash(str(d.AgentVersion)), seen})
				}
				output.Table(w, []string{"DEVICE", "STATE", "LABELS", "PLATFORM", "VERSION", "LAST SEEN"}, rows)
			})
		},
	}
	cmd.AddCommand(a.devicesRmCmd())
	return cmd
}

func (a *app) devicesRmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm <name-or-id>",
		Short: "Revoke a device's agent token",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.userClient()
			if err != nil {
				return err
			}
			devs, err := c.ListDevices(cmd.Context())
			if err != nil {
				return err
			}
			var matches []api.Device
			for _, d := range devs {
				if d.Id.String() == strings.ToLower(args[0]) || d.Name == args[0] {
					matches = append(matches, d)
				}
			}
			switch len(matches) {
			case 0:
				return output.Errorf("not_found", "no device %q", args[0])
			case 1:
			default:
				return output.Errorf("ambiguous", "%d devices are named %q; pass the id", len(matches), args[0])
			}
			d := matches[0]
			if err := c.DeleteDevice(cmd.Context(), d.Id.String()); err != nil {
				return ownerOnly(err, fmt.Sprintf("revoke device %q", d.Name), d.InstallationLogin)
			}
			return a.p.Result(map[string]any{"deleted": d}, func(w io.Writer) {
				fmt.Fprintf(w, "Revoked device %q.\n", d.Name)
			})
		},
	}
}

// ownerOnly turns a 403 from createDevice/deleteDevice into an error that
// says what's needed: only the installation's owner (the account itself for
// a user installation, an org admin for an organization) manages devices.
func ownerOnly(err error, action, account string) error {
	if !api.IsStatus(err, 403) {
		return err
	}
	_, msg := output.ErrorCode(err)
	return output.Errorf("forbidden", "cannot %s: only the owner of the %s installation (the account itself, or an org admin) can enroll or revoke devices (%s)",
		action, account, msg)
}
