package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/output"
)

// statusRow is one line of hl status, and its --json shape.
type statusRow struct {
	Service   string     `json:"service"`
	Template  string     `json:"template"`
	Target    string     `json:"target"`
	Device    string     `json:"device,omitempty"`  // device of the latest deploy
	Version   string     `json:"version,omitempty"` // sha of the current (last successful) deploy
	State     string     `json:"state"`             // the server's ServiceState
	DeployID  int        `json:"deployId,omitempty"`
	Sha       string     `json:"sha,omitempty"` // sha of the latest deploy
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	Error     string     `json:"error,omitempty"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func toStatusRow(s api.Service) statusRow {
	r := statusRow{Service: s.FullName, Template: string(s.Template), Target: s.Target, State: string(s.State)}
	if s.CurrentDeploy != nil {
		r.Version = s.CurrentDeploy.Sha
	}
	d := s.LatestDeploy
	if d == nil {
		return r
	}
	r.DeployID, r.Sha, r.Error = d.Id, d.Sha, str(d.Error)
	if d.Device != nil {
		r.Device = d.Device.Name
	}
	t := d.CreatedAt
	if d.FinishedAt != nil {
		t = *d.FinishedAt
	}
	r.UpdatedAt = &t
	return r
}

// stateLabel is how hl status prints a ServiceState.
func stateLabel(s string) string { return strings.ReplaceAll(s, "_", " ") }

func (a *app) statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show every service with its device, version and state",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.userClient()
			if err != nil {
				return err
			}
			svcs, err := c.ListServices(cmd.Context())
			if err != nil {
				return err
			}
			rows := make([]statusRow, 0, len(svcs))
			for _, s := range svcs {
				rows = append(rows, toStatusRow(s))
			}
			return a.p.Result(rows, func(w io.Writer) {
				if len(rows) == 0 {
					fmt.Fprintln(w, "No services yet: add a .homelab.yml to a repo the GitHub App can see.")
					return
				}
				now := a.now()
				var table [][]string
				for _, r := range rows {
					age := "-"
					if r.UpdatedAt != nil {
						age = output.Age(now, *r.UpdatedAt)
					}
					note := ""
					if r.Error != "" && (r.State == string(api.StateFailed) || r.State == string(api.StateRolledBack)) {
						note = fmt.Sprintf("(%s %s)", output.ShortSha(r.Sha), output.Truncate(r.Error, 50))
					}
					table = append(table, []string{r.Service, output.Dash(r.Device), output.Dash(output.ShortSha(r.Version)), stateLabel(r.State), age, note})
				}
				output.Table(w, []string{"SERVICE", "DEVICE", "VERSION", "STATE", "AGE", ""}, table)
			})
		},
	}
}

// resolveRepo accepts owner/repo, or a bare repo name that matches exactly
// one service.
func resolveRepo(ctx context.Context, c api.UserAPI, arg string) (string, string, error) {
	if owner, repo, ok := strings.Cut(arg, "/"); ok {
		if owner == "" || repo == "" || strings.Contains(repo, "/") {
			return "", "", output.Errorf("usage", "expected owner/repo, got %q", arg)
		}
		return owner, repo, nil
	}
	svcs, err := c.ListServices(ctx)
	if err != nil {
		return "", "", err
	}
	var matches []string
	for _, s := range svcs {
		if _, name, _ := strings.Cut(s.FullName, "/"); strings.EqualFold(name, arg) {
			matches = append(matches, s.FullName)
		}
	}
	switch len(matches) {
	case 0:
		return "", "", output.Errorf("not_found", "no service named %q", arg)
	case 1:
		owner, repo, _ := strings.Cut(matches[0], "/")
		return owner, repo, nil
	default:
		return "", "", output.Errorf("ambiguous", "%q matches %s; use owner/repo", arg, strings.Join(matches, ", "))
	}
}

func deployDuration(d api.Deploy) string {
	if d.StartedAt == nil || d.FinishedAt == nil {
		return "-"
	}
	return output.Duration(d.FinishedAt.Sub(*d.StartedAt))
}

func (a *app) deploysCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "deploys <owner/repo>",
		Short: "List recent deploys of a service",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.userClient()
			if err != nil {
				return err
			}
			owner, repo, err := resolveRepo(cmd.Context(), c, args[0])
			if err != nil {
				return err
			}
			svc, err := c.GetService(cmd.Context(), owner, repo)
			if err != nil {
				return err
			}
			deploys := svc.Deploys
			if deploys == nil {
				deploys = []api.Deploy{}
			}
			return a.p.Result(deploys, func(w io.Writer) {
				if len(deploys) == 0 {
					fmt.Fprintf(w, "No deploys of %s/%s yet.\n", owner, repo)
					return
				}
				now := a.now()
				var rows [][]string
				for _, d := range deploys {
					device := ""
					if d.Device != nil {
						device = d.Device.Name
					}
					rows = append(rows, []string{
						"#" + strconv.Itoa(d.Id), output.ShortSha(d.Sha), string(d.Status), output.Dash(string(d.Trigger)),
						output.Dash(device), output.Age(now, d.CreatedAt), deployDuration(d),
						output.Truncate(firstLine(str(d.CommitMessage)), 50),
					})
				}
				output.Table(w, []string{"DEPLOY", "SHA", "STATUS", "TRIGGER", "DEVICE", "AGE", "DURATION", "MESSAGE"}, rows)
			})
		},
	}
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func parseDeployID(s string) (int, error) {
	id, err := strconv.Atoi(strings.TrimPrefix(s, "#"))
	if err != nil || id <= 0 {
		return 0, output.Errorf("usage", "invalid deploy id %q", s)
	}
	return id, nil
}

func (a *app) logsCmd() *cobra.Command {
	var follow bool
	var interval time.Duration
	cmd := &cobra.Command{
		Use:   "logs <deploy-id>",
		Short: "Print a deploy's logs (-f to follow until it finishes)",
		Long: "Print a deploy's logs. With --json, prints an array of lines; " +
			"with --json -f, prints one JSON object per line (NDJSON) as they arrive.",
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := parseDeployID(args[0])
			if err != nil {
				return err
			}
			c, err := a.userClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			after := 0
			var all []api.DeployLogLine
			emit := func(lines []api.DeployLogLine) {
				for _, l := range lines {
					switch {
					case a.json && follow:
						b, _ := json.Marshal(l)
						fmt.Fprintln(a.out, string(b))
					case a.json:
						all = append(all, l)
					default:
						fmt.Fprintf(a.out, "%s %s\n", l.Ts.Local().Format("15:04:05"), l.Line)
					}
				}
			}
			// drain fetches pages until the server has nothing newer. It
			// reports done: the deploy finished and every line was sent.
			drain := func() (bool, error) {
				for {
					page, err := c.GetDeployLogs(ctx, id, after)
					if err != nil {
						return false, err
					}
					emit(page.Lines)
					if page.Done {
						return true, nil
					}
					if len(page.Lines) == 0 || page.NextAfter <= after {
						return false, nil
					}
					after = page.NextAfter
				}
			}
			done, err := drain()
			if err != nil {
				return err
			}
			for follow && !done {
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(interval):
				}
				if done, err = drain(); err != nil {
					return err
				}
			}
			if follow && !a.json {
				if d, err := c.GetDeploy(ctx, id); err == nil {
					fmt.Fprintf(a.errw, "deploy #%d %s\n", id, d.Status)
				}
			}
			if a.json && !follow {
				if all == nil {
					all = []api.DeployLogLine{}
				}
				return output.WriteJSON(a.out, all)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing new lines until the deploy finishes")
	cmd.Flags().DurationVar(&interval, "interval", 2*time.Second, "poll interval with --follow")
	_ = cmd.Flags().MarkHidden("interval")
	return cmd
}

func (a *app) printQueued(d *api.Deploy, owner, repo string) error {
	return a.p.Result(d, func(w io.Writer) {
		fmt.Fprintf(w, "Queued deploy #%d of %s/%s at %s.\nFollow it with: hl logs %d -f\n", d.Id, owner, repo, output.ShortSha(d.Sha), d.Id)
	})
}

func (a *app) redeployCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "redeploy <owner/repo>",
		Short: "Deploy the currently deployed sha again (e.g. after rotating a secret)",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.userClient()
			if err != nil {
				return err
			}
			owner, repo, err := resolveRepo(cmd.Context(), c, args[0])
			if err != nil {
				return err
			}
			d, err := c.RedeployService(cmd.Context(), owner, repo)
			if err != nil {
				return err
			}
			return a.printQueued(d, owner, repo)
		},
	}
}

// rollbackShaRe matches RollbackRequest.sha: a full sha or a 7+ char prefix.
var rollbackShaRe = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)

func (a *app) rollbackCmd() *cobra.Command {
	var sha string
	cmd := &cobra.Command{
		Use:   "rollback <owner/repo>",
		Short: "Deploy the previous successful sha (or --sha)",
		Args:  usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.userClient()
			if err != nil {
				return err
			}
			owner, repo, err := resolveRepo(cmd.Context(), c, args[0])
			if err != nil {
				return err
			}
			req := api.RollbackRequest{}
			if sha != "" {
				if !rollbackShaRe.MatchString(sha) {
					return output.Errorf("usage", "--sha %q: expected 7 to 40 hex characters", sha)
				}
				s := strings.ToLower(sha)
				req.Sha = &s
			}
			d, err := c.RollbackService(cmd.Context(), owner, repo, req)
			if err != nil {
				return err
			}
			return a.printQueued(d, owner, repo)
		},
	}
	cmd.Flags().StringVar(&sha, "sha", "", "commit (7-40 hex chars, a prefix is fine) to roll back to (default: the previous successful deploy)")
	return cmd
}
