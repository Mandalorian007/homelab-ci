// Package native is the `native` template: check the commit out into a
// per-deploy directory, fetch secrets from Infisical, run the repo's own
// deploy command on the host with the secrets in its environment, check
// health, and run the repo's rollback command if anything fails.
//
// The deploy script owns activation: it builds, smoke-tests, switches the
// live version (for example a `current` symlink and a launchd or systemd
// restart) and keeps its own releases if it wants to. The agent's checkout
// is only the source the script reads from. The agent never keeps a
// competing `current` symlink.
//
// A native job runs only if the device's own allowlist (agent.native.allow
// in the agent config file) names the repo. The control plane can't change
// that list.
package native

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/runner"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/templates/internal/tmpl"
	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
	"github.com/Mandalorian007/homelab-ci/cli/internal/infisical"
)

// Step names, in order.
const (
	StepClone    = "clone"
	StepEnv      = "env"
	StepDeploy   = "deploy"
	StepHealth   = "health"
	StepRollback = "rollback"
)

// DefaultDeploy is the deploy command when .homelab.yml has no `deploy`.
const DefaultDeploy = "deploy.sh"

// Defaults for the Executor's limits.
const (
	DefaultDeployTimeout   = 30 * time.Minute
	DefaultRollbackTimeout = 10 * time.Minute
	DefaultHealthWindow    = 60 * time.Second
	DefaultHealthInterval  = 2 * time.Second
	DefaultHealthAttempt   = 15 * time.Second
	DefaultKeep            = 5
)

// ErrNotAllowed is returned when the repo isn't on this device's allowlist.
var ErrNotAllowed = errors.New("not on this device's native allowlist")

// SecretsFetcher fetches secrets from Infisical. It picks the project for
// repo (owner/name) itself and reports which one it used.
type SecretsFetcher interface {
	Fetch(ctx context.Context, creds infisical.Credentials, repo string, ref infisical.Ref) (map[string]string, infisical.Project, error)
}

// Executor runs the native template.
type Executor struct {
	Runner    runner.Runner
	Secrets   SecretsFetcher
	Infisical *infisical.Credentials // nil when the device has no identity
	DataDir   string                 // ~/.local/share/homelab-ci

	// Settings returns the device's native settings (allowlist, PATH). It
	// is called for every job, so an allowlist change applies to the next
	// deploy without restarting the agent. A nil result allows nothing.
	Settings func() (*config.NativeConfig, error)

	// LoginPath returns the user's login-shell PATH. Nil uses the real
	// login shell; tests replace it.
	LoginPath func(ctx context.Context) (string, error)

	// HTTPGet returns the status of a GET (tests replace it).
	HTTPGet func(ctx context.Context, url string) (int, error)

	DeployTimeout   time.Duration // default 30m
	RollbackTimeout time.Duration // default 10m
	HealthWindow    time.Duration // default 60s
	HealthInterval  time.Duration // default 2s
	HealthAttempt   time.Duration // per health-command attempt, default 15s
	Keep            int           // checkouts kept per repo, default 5 (plus current and previous)
}

var _ agent.Executor = (*Executor)(nil)

func (e *Executor) defaults() {
	if e.DeployTimeout == 0 {
		e.DeployTimeout = DefaultDeployTimeout
	}
	if e.RollbackTimeout == 0 {
		e.RollbackTimeout = DefaultRollbackTimeout
	}
	if e.HealthWindow == 0 {
		e.HealthWindow = DefaultHealthWindow
	}
	if e.HealthInterval == 0 {
		e.HealthInterval = DefaultHealthInterval
	}
	if e.HealthAttempt == 0 {
		e.HealthAttempt = DefaultHealthAttempt
	}
	if e.Keep <= 0 {
		e.Keep = DefaultKeep
	}
	if e.LoginPath == nil {
		e.LoginPath = LoginShellPath
	}
	if e.HTTPGet == nil {
		e.HTTPGet = httpGet
	}
}

// Steps implements agent.Executor.
func (e *Executor) Steps(job *api.AgentJob) []string {
	steps := []string{StepClone, StepEnv, StepDeploy}
	if deref(job.Config.Health) != "" {
		steps = append(steps, StepHealth)
	}
	return steps
}

// paths for one job.
type paths struct {
	owner, repo string
	serviceDir  string // native/<owner>/<repo>
	checkout    string // native/<owner>/<repo>/<deployId>-<sha12>
	stateFile   string // state/native-<owner>-<repo>.json
}

var checkoutRe = regexp.MustCompile(`^([0-9]+)-[0-9a-f]{7,64}$`)

func newPaths(dataDir, fullName string, id int, sha string) (*paths, error) {
	owner, repo, err := tmpl.SplitRepo(fullName)
	if err != nil {
		return nil, err
	}
	if !tmpl.ValidSha(sha) {
		return nil, fmt.Errorf("invalid commit sha %q", sha)
	}
	if id <= 0 {
		return nil, fmt.Errorf("invalid deploy id %d", id)
	}
	short := sha
	if len(short) > 12 {
		short = short[:12]
	}
	p := &paths{owner: owner, repo: repo}
	p.serviceDir = filepath.Join(dataDir, "native", owner, repo)
	p.checkout = filepath.Join(p.serviceDir, strconv.Itoa(id)+"-"+short)
	p.stateFile = filepath.Join(dataDir, "state", "native-"+owner+"-"+repo+".json")
	return p, nil
}

// command is a parsed `deploy` or `rollback` value.
type command struct {
	Path string // relative to the repo root, with forward slashes
	Args []string
}

func (c command) String() string { return strings.Join(append([]string{c.Path}, c.Args...), " ") }

var (
	scriptPathRe = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)
	scriptArgRe  = regexp.MustCompile(`^[A-Za-z0-9._/=:,@+-]{1,200}$`)
)

// parseCommand applies the server's rules for `deploy` and `rollback`
// again: a repo-relative script path, then plain arguments; no shell.
func parseCommand(field, s string) (command, error) {
	words := strings.Fields(s)
	if len(words) == 0 || len(words) > 16 {
		return command{}, fmt.Errorf("%s %q: must be a script path and up to 15 arguments", field, s)
	}
	p := words[0]
	bad := !scriptPathRe.MatchString(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "-") || strings.HasSuffix(p, "/")
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			bad = true
		}
	}
	if bad {
		return command{}, fmt.Errorf("%s %q: the script must be a path inside the repo, like scripts/release.sh", field, s)
	}
	for _, a := range words[1:] {
		if !scriptArgRe.MatchString(a) {
			return command{}, fmt.Errorf("%s %q: argument %q has characters that aren't allowed", field, s, a)
		}
	}
	return command{Path: p, Args: words[1:]}, nil
}

// plan is a validated native config.
type plan struct {
	deploy    command
	rollback  *command
	healthURL string
	healthCmd string
	env       *infisical.Ref
}

func isHTTPURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// validateConfig re-checks the server-validated config (defence in depth).
func validateConfig(cfg api.HomelabConfig) (*plan, error) {
	if cfg.Template != api.TemplateNative {
		return nil, fmt.Errorf("template %q is not the native template", cfg.Template)
	}
	if len(cfg.Ports) > 0 || len(cfg.Volumes) > 0 {
		return nil, errors.New("ports and volumes are docker only")
	}
	pl := &plan{}
	d := deref(cfg.Deploy)
	if strings.TrimSpace(d) == "" {
		d = DefaultDeploy
	}
	var err error
	if pl.deploy, err = parseCommand("deploy", d); err != nil {
		return nil, err
	}
	if r := deref(cfg.Rollback); strings.TrimSpace(r) != "" {
		c, err := parseCommand("rollback", r)
		if err != nil {
			return nil, err
		}
		pl.rollback = &c
	}
	if h := strings.TrimSpace(deref(cfg.Health)); h != "" {
		if isHTTPURL(h) {
			u, err := url.Parse(h)
			if err != nil || u.Host == "" {
				return nil, fmt.Errorf("health %q must be a valid http(s) URL", h)
			}
			pl.healthURL = h
		} else {
			pl.healthCmd = h
		}
	}
	if cfg.Env != nil {
		ref, err := infisical.NewRef(string(cfg.Env.Provider), cfg.Env.Path, cfg.Env.Environment)
		if err != nil {
			return nil, err
		}
		pl.env = &ref
	}
	return pl, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func failed(err error) agent.Outcome { return agent.Outcome{Status: api.JobFailed, Err: err} }

// Execute implements agent.Executor.
func (e *Executor) Execute(ctx context.Context, job *api.AgentJob, rep agent.Reporter) agent.Outcome {
	e.defaults()
	p, err := newPaths(e.DataDir, job.Repo, job.Id, job.Sha)
	if err != nil {
		return failed(err)
	}
	pl, err := validateConfig(job.Config)
	if err != nil {
		return failed(fmt.Errorf(".homelab.yml: %w", err))
	}

	// The allowlist is checked before anything touches the device.
	var settings config.NativeConfig
	if e.Settings != nil {
		s, err := e.Settings()
		if err != nil {
			return failed(fmt.Errorf("read this device's native settings: %w", err))
		}
		if s != nil {
			settings = *s
		}
	}
	if !config.NativeAllowed(settings.Allow, job.Repo) {
		rep.Logf("refusing: %s is not on this device's native allowlist; nothing was run", job.Repo)
		return failed(fmt.Errorf("%s is %w. The device's owner can allow it with: hl agent native allow %s", job.Repo, ErrNotAllowed, job.Repo))
	}

	remote, err := tmpl.Remote(job.CloneUrl, p.owner, p.repo)
	if err != nil {
		return failed(err)
	}
	st, err := loadState(p.stateFile)
	if err != nil {
		return failed(fmt.Errorf("read state %s: %w", p.stateFile, err))
	}
	if st.Current != nil && st.Current.Dir == p.checkout {
		return failed(fmt.Errorf("checkout %s is the live one; refusing to replace it", p.checkout))
	}
	defer e.prune(rep, p, st)

	if err := rep.Step(StepClone, func() error {
		return tmpl.Fetch(ctx, e.Runner, rep, remote, job.Sha, job.CloneToken, p.checkout)
	}); err != nil {
		return failed(err)
	}

	var secrets map[string]string
	if pl.env == nil {
		rep.Skip(StepEnv)
	} else if err := rep.Step(StepEnv, func() error {
		secrets, err = e.fetchSecrets(ctx, rep, *pl.env, p)
		return err
	}); err != nil {
		return failed(err)
	}

	pathVal, source := e.resolvePath(ctx, settings)
	rep.Logf("PATH (%s): %s", source, pathVal)
	env := buildEnv(rep, secrets, standardEnv(job, p, st), pathVal)

	// From here on the script may have changed the live version, so a
	// failure runs the rollback command.
	var version string
	cause := rep.Step(StepDeploy, func() error {
		dctx, cancel := context.WithTimeout(ctx, e.DeployTimeout)
		defer cancel()
		v, err := e.runScript(dctx, rep, p.checkout, pl.deploy, env)
		if err != nil && errors.Is(dctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("deploy command timed out after %s: %w", e.DeployTimeout, err)
		}
		version = v
		return err
	})
	if cause == nil && (pl.healthURL != "" || pl.healthCmd != "") {
		cause = rep.Step(StepHealth, func() error { return e.health(ctx, rep, pl, p.checkout, env) })
	}
	if cause != nil {
		return e.rollback(ctx, rep, pl, p, st, env, cause)
	}

	if version != "" {
		rep.Logf("deployed version: %s", version)
	}
	st.promote(Release{Sha: job.Sha, Dir: p.checkout, DeployID: job.Id, Version: version, DeployedAt: time.Now().UTC()})
	if err := saveState(p.stateFile, st); err != nil {
		rep.Logf("warning: could not save state: %v", err)
	}
	return agent.Outcome{Status: api.JobSucceeded}
}

func (e *Executor) fetchSecrets(ctx context.Context, rep agent.Reporter, ref infisical.Ref, p *paths) (map[string]string, error) {
	if e.Infisical == nil || e.Secrets == nil {
		return nil, errors.New("this device has no Infisical identity; run hl agent infisical login on it, or remove env from .homelab.yml")
	}
	rep.Logf("fetching secrets from Infisical: path %s, environment %s", ref.Path, ref.Environment)
	vals, proj, err := e.Secrets.Fetch(ctx, *e.Infisical, p.owner+"/"+p.repo, ref)
	if err != nil {
		return nil, err
	}
	for _, v := range vals {
		rep.Mask(v)
	}
	if proj.Fallback {
		label := proj.ID
		if proj.Name != "" {
			label = proj.Name + " (" + proj.ID + ")"
		}
		rep.Logf("no Infisical project is named %q; used this device's default project %s", p.repo, label)
	} else {
		rep.Logf("used Infisical project %s (%s), named after the repo", proj.Name, proj.ID)
	}
	rep.Logf("fetched %d secrets; they are passed to the script as environment variables, never written to disk", len(vals))
	return vals, nil
}

// standardEnv is the HOMELAB_* variables every script gets.
func standardEnv(job *api.AgentJob, p *paths, st *State) map[string]string {
	m := map[string]string{
		"HOMELAB_SHA":                 job.Sha,
		"HOMELAB_REPO":                p.owner + "/" + p.repo,
		"HOMELAB_DEPLOY_ID":           strconv.Itoa(job.Id),
		"HOMELAB_DEPLOY_DIR":          p.checkout,
		"HOMELAB_TRIGGER":             string(job.Trigger),
		"HOMELAB_PREVIOUS_SHA":        "",
		"HOMELAB_PREVIOUS_VERSION":    "",
		"HOMELAB_PREVIOUS_DEPLOY_DIR": "",
	}
	if st.Current != nil {
		m["HOMELAB_PREVIOUS_SHA"] = st.Current.Sha
		m["HOMELAB_PREVIOUS_VERSION"] = st.Current.Version
		if fi, err := os.Stat(st.Current.Dir); err == nil && fi.IsDir() {
			m["HOMELAB_PREVIOUS_DEPLOY_DIR"] = st.Current.Dir
		}
	} else if job.PreviousSha != nil {
		m["HOMELAB_PREVIOUS_SHA"] = *job.PreviousSha
	}
	return m
}

var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// buildEnv merges secrets, the standard variables and PATH. Secrets can't
// override PATH or any HOMELAB_* variable.
func buildEnv(rep agent.Reporter, secrets, std map[string]string, pathVal string) []string {
	var env []string
	keys := make([]string, 0, len(secrets))
	for k := range secrets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch {
		case !envNameRe.MatchString(k):
			rep.Logf("warning: skipped secret %q: not a valid variable name", k)
		case k == "PATH" || strings.HasPrefix(k, "HOMELAB_"):
			rep.Logf("warning: skipped secret %q: the agent sets that variable", k)
		default:
			env = append(env, k+"="+secrets[k])
		}
	}
	keys = keys[:0]
	for k := range std {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+std[k])
	}
	return append(env, "PATH="+pathVal)
}

// resolveScript finds a command's script in the checkout and checks it is
// an executable regular file that stays inside the checkout.
func resolveScript(checkout string, c command) (string, error) {
	full := filepath.Join(checkout, filepath.FromSlash(c.Path))
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", fmt.Errorf("script %s is not in the repo at this commit", c.Path)
	}
	root, err := filepath.EvalSymlinks(checkout)
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(root, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("script %s points outside the repo", c.Path)
	}
	fi, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("script %s is not a regular file", c.Path)
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("script %s is not executable; run `git update-index --chmod=+x %s` and commit", c.Path, c.Path)
	}
	return full, nil
}

// runScript runs a repo script in the checkout and returns the last
// non-empty line it printed on stdout (the version, by convention).
func (e *Executor) runScript(ctx context.Context, rep agent.Reporter, checkout string, c command, env []string) (string, error) {
	script, err := resolveScript(checkout, c)
	if err != nil {
		return "", err
	}
	stdout := rep.Output(api.StreamStdout)
	defer stdout.Close()
	var last tmpl.LastLine
	err = tmpl.Run(ctx, e.Runner, rep, runner.Cmd{
		Dir: checkout, Name: script, Args: c.Args, Env: env,
		Stdout: io.MultiWriter(stdout, &last),
	})
	if err != nil {
		return "", err
	}
	return last.String(), nil
}

func (e *Executor) health(ctx context.Context, rep agent.Reporter, pl *plan, checkout string, env []string) error {
	deadline := time.Now().Add(e.HealthWindow)
	if pl.healthURL != "" {
		rep.Logf("waiting up to %s for %s to return 2xx", e.HealthWindow, pl.healthURL)
	} else {
		rep.Logf("waiting up to %s for the health command to exit 0: %s", e.HealthWindow, pl.healthCmd)
	}
	last := "no response"
	for attempt := 1; ; attempt++ {
		if pl.healthURL != "" {
			code, err := e.HTTPGet(ctx, pl.healthURL)
			switch {
			case err == nil && code >= 200 && code <= 299:
				rep.Logf("health ok: HTTP %d", code)
				return nil
			case err != nil:
				last = err.Error()
			default:
				last = fmt.Sprintf("HTTP %d", code)
			}
		} else {
			actx, cancel := context.WithTimeout(ctx, e.HealthAttempt)
			err := tmpl.Run(actx, e.Runner, rep, runner.Cmd{Dir: checkout, Name: "/bin/sh", Args: []string{"-c", pl.healthCmd}, Env: env})
			cancel()
			if err == nil {
				rep.Logf("health ok: the command exited 0 (attempt %d)", attempt)
				return nil
			}
			last = err.Error()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !time.Now().Add(e.HealthInterval).Before(deadline) {
			what := pl.healthURL + " did not return 2xx"
			if pl.healthURL == "" {
				what = "the health command did not exit 0"
			}
			return fmt.Errorf("health check failed: %s within %s (last: %s)", what, e.HealthWindow, last)
		}
		if err := sleepCtx(ctx, e.HealthInterval); err != nil {
			return err
		}
	}
}

// rollback runs the repo's rollback command after the deploy command or
// the health check failed.
func (e *Executor) rollback(ctx context.Context, rep agent.Reporter, pl *plan, p *paths, st *State, env []string, cause error) agent.Outcome {
	if pl.rollback == nil {
		rep.Logf("no rollback command is configured; the deploy script is trusted to have left the previous version running")
		return failed(fmt.Errorf("%w; no rollback command configured", cause))
	}
	rep.AddStep(StepRollback)
	if errors.Is(ctx.Err(), context.Canceled) {
		rep.Skip(StepRollback)
		return failed(fmt.Errorf("%w; the deploy was aborted, so the rollback command did not run", cause))
	}
	// The rollback runs even if the deploy used up the job's time.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.RollbackTimeout)
	defer cancel()
	target := "the previous version"
	if st.Current != nil {
		target = tmpl.ShortSha(st.Current.Sha)
	}
	rerr := rep.Step(StepRollback, func() error {
		rep.Logf("rolling back to %s: %s", target, pl.rollback.String())
		_, err := e.runScript(rctx, rep, p.checkout, *pl.rollback, env)
		if err != nil && errors.Is(rctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("rollback command timed out after %s: %w", e.RollbackTimeout, err)
		}
		return err
	})
	if rerr != nil {
		return failed(fmt.Errorf("%w; rollback also failed: %v", cause, rerr))
	}
	return agent.Outcome{Status: api.JobRolledBack, Err: fmt.Errorf("%w; rolled back to %s", cause, target)}
}

// prune removes the agent's old checkouts of this repo: it keeps the
// newest Keep, plus the current and previous releases. Anything else in
// the service directory (not named <deployId>-<sha>) is left alone.
func (e *Executor) prune(rep agent.Reporter, p *paths, st *State) {
	keep := map[string]bool{}
	for _, r := range []*Release{st.Current, st.Previous} {
		if r != nil {
			keep[filepath.Base(r.Dir)] = true
		}
	}
	entries, err := os.ReadDir(p.serviceDir)
	if err != nil {
		return
	}
	type co struct {
		name string
		id   int
	}
	var all []co
	for _, ent := range entries {
		m := checkoutRe.FindStringSubmatch(ent.Name())
		if !ent.IsDir() || m == nil {
			continue
		}
		id, _ := strconv.Atoi(m[1])
		all = append(all, co{ent.Name(), id})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].id > all[j].id })
	for i, c := range all {
		if i < e.Keep || keep[c.name] {
			continue
		}
		if err := os.RemoveAll(filepath.Join(p.serviceDir, c.name)); err != nil {
			rep.Logf("warning: could not remove old checkout %s: %v", c.name, err)
		}
	}
}

var healthClient = &http.Client{Timeout: 5 * time.Second}

func httpGet(ctx context.Context, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := healthClient.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
