// Package compose is the `compose` template: check the commit out into a
// per-deploy directory, write secrets from Infisical into env files next
// to the repo's own Compose file, check the stack doesn't keep data inside
// the checkout, then `docker compose up` it, check health, and bring the
// previous deploy's checkout back up if anything fails.
//
// Like native, a compose job runs only if the device's own allowlist
// (agent.allow in the agent config file) names the repo: a Compose file can
// mount any host path and run privileged containers, so it is as powerful
// as a host script.
package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/runner"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/templates/docker"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/templates/internal/tmpl"
	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
	"github.com/Mandalorian007/homelab-ci/cli/internal/infisical"
)

// Step names, in order.
const (
	StepClone    = "clone"
	StepEnv      = "env"
	StepConfig   = "config"
	StepUp       = "up"
	StepHealth   = "health"
	StepRollback = "rollback"
)

// DefaultFiles are the Compose files looked for, in order, when
// .homelab.yml has no `file`.
var DefaultFiles = []string{"compose.yml", "compose.yaml", "docker-compose.yml", "docker-compose.yaml"}

// Defaults for the Executor's limits.
const (
	DefaultUpTimeout       = 30 * time.Minute
	DefaultRollbackTimeout = 30 * time.Minute
	DefaultWaitTimeout     = 5 * time.Minute
	DefaultHealthWindow    = 60 * time.Second
	DefaultHealthInterval  = 2 * time.Second
	DefaultHealthAttempt   = 15 * time.Second
	DefaultKeep            = 5
)

// ErrNotAllowed is returned when the repo isn't on this device's allowlist.
var ErrNotAllowed = config.ErrNotAllowed

// ErrCheckoutMount is returned when the stack bind-mounts a path inside
// the checkout that isn't a tracked file.
var ErrCheckoutMount = errors.New("bind mount inside the checkout")

// SecretsFetcher fetches secrets from Infisical. It picks the project for
// repo (owner/name) itself and reports which one it used.
type SecretsFetcher interface {
	Fetch(ctx context.Context, creds infisical.Credentials, repo string, ref infisical.Ref) (map[string]string, infisical.Project, error)
}

// Executor runs the compose template.
type Executor struct {
	Runner    runner.Runner
	Secrets   SecretsFetcher
	Infisical *infisical.Credentials // nil when the device has no identity
	DataDir   string                 // ~/.local/share/homelab-ci

	// Settings returns the device's host-level settings (the allowlist).
	// It is called for every job. A nil result allows nothing.
	Settings func() (*config.HostSettings, error)

	// HTTPGet returns the status of a GET (tests replace it).
	HTTPGet func(ctx context.Context, url string) (int, error)

	UpTimeout       time.Duration // whole `up`, default 30m
	RollbackTimeout time.Duration // default 30m
	WaitTimeout     time.Duration // `up --wait-timeout`, default 5m
	HealthWindow    time.Duration // default 60s
	HealthInterval  time.Duration // default 2s
	HealthAttempt   time.Duration // per health-command attempt, default 15s
	Keep            int           // checkouts kept per repo, default 5 (plus current and previous)
}

var _ agent.Executor = (*Executor)(nil)

func (e *Executor) defaults() {
	if e.UpTimeout == 0 {
		e.UpTimeout = DefaultUpTimeout
	}
	if e.RollbackTimeout == 0 {
		e.RollbackTimeout = DefaultRollbackTimeout
	}
	if e.WaitTimeout == 0 {
		e.WaitTimeout = DefaultWaitTimeout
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
	if e.HTTPGet == nil {
		e.HTTPGet = tmpl.HTTPGet
	}
}

// Steps implements agent.Executor.
func (e *Executor) Steps(job *api.AgentJob) []string {
	steps := []string{StepClone, StepEnv, StepConfig, StepUp}
	if strings.TrimSpace(deref(job.Config.Health)) != "" {
		steps = append(steps, StepHealth)
	}
	return steps
}

// paths for one job.
type paths struct {
	owner, repo string
	serviceDir  string // compose/<owner>/<repo>
	checkout    string // compose/<owner>/<repo>/<deployId>-<sha12>
	stateFile   string // state/compose-<owner>-<repo>.json
}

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
	p := &paths{owner: owner, repo: repo}
	p.serviceDir = filepath.Join(dataDir, "compose", owner, repo)
	p.checkout = filepath.Join(p.serviceDir, tmpl.CheckoutName(id, sha))
	p.stateFile = filepath.Join(dataDir, "state", "compose-"+owner+"-"+repo+".json")
	return p, nil
}

var (
	projectRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	pathSegmentRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	notProjectRe  = regexp.MustCompile(`[^a-z0-9_-]+`)
)

// ValidRepoPath reports whether p is a safe path inside the repo: forward
// slashes, no leading /, no empty, . or .. segments, nothing under .git.
// It matches the server's rule.
func ValidRepoPath(p string) bool {
	if p == "" || len(p) > 200 {
		return false
	}
	segs := strings.Split(p, "/")
	if segs[0] == ".git" {
		return false
	}
	for _, s := range segs {
		if s == "." || s == ".." || !pathSegmentRe.MatchString(s) {
			return false
		}
	}
	return true
}

// DefaultProject is the project name used when .homelab.yml has no
// `project`: the repo name, lowercased, with anything outside a-z0-9_-
// replaced by -. It matches the server's.
func DefaultProject(repo string) string {
	s := notProjectRe.ReplaceAllString(strings.ToLower(repo), "-")
	s = strings.TrimLeftFunc(s, func(r rune) bool { return r == '-' || r == '_' })
	if len(s) > 63 {
		s = s[:63]
	}
	return s
}

// plan is a validated compose config.
type plan struct {
	file      string // "" means look for DefaultFiles
	project   string
	env       *api.EnvSource
	envFiles  map[string]api.EnvSource
	healthURL string
	healthCmd string
}

// validateConfig re-checks the server-validated config (defence in depth).
func validateConfig(cfg api.HomelabConfig, repo string) (*plan, error) {
	if cfg.Template != api.TemplateCompose {
		return nil, fmt.Errorf("template %q is not the compose template", cfg.Template)
	}
	if len(cfg.Ports) > 0 || len(cfg.Volumes) > 0 {
		return nil, errors.New("ports and volumes are docker only; put them in the Compose file")
	}
	if cfg.Deploy != nil || cfg.Rollback != nil {
		return nil, errors.New("deploy and rollback are native only")
	}
	pl := &plan{file: deref(cfg.File), project: deref(cfg.Project), env: cfg.Env, envFiles: cfg.EnvFiles}
	if pl.file != "" && !ValidRepoPath(pl.file) {
		return nil, fmt.Errorf("file %q must be a path inside the repo, like compose.yml", pl.file)
	}
	if pl.project == "" {
		pl.project = DefaultProject(repo)
	}
	if !projectRe.MatchString(pl.project) {
		return nil, fmt.Errorf("project %q must be lowercase letters, digits, '_' or '-'", pl.project)
	}
	if len(pl.envFiles) > 16 {
		return nil, errors.New("env_files: at most 16 files")
	}
	if pl.env != nil {
		if _, err := envRef(*pl.env); err != nil {
			return nil, err
		}
	}
	for p, src := range pl.envFiles {
		if !ValidRepoPath(p) {
			return nil, fmt.Errorf("env_files: %q must be a path inside the repo, like web/.env", p)
		}
		if _, err := envRef(src); err != nil {
			return nil, fmt.Errorf("env_files %s: %w", p, err)
		}
	}
	var err error
	if pl.healthURL, pl.healthCmd, err = tmpl.ParseHealth(deref(cfg.Health)); err != nil {
		return nil, err
	}
	return pl, nil
}

func envRef(src api.EnvSource) (infisical.Ref, error) {
	return infisical.NewRef(string(src.Provider), src.Path, src.Environment)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func failed(err error) agent.Outcome { return agent.Outcome{Status: api.JobFailed, Err: err} }

// stack is one Compose deployment: a checkout, its file and project.
type stack struct {
	dir     string // the checkout
	file    string // repo-relative
	project string
}

func (s stack) fileAbs() string    { return filepath.Join(s.dir, filepath.FromSlash(s.file)) }
func (s stack) projectDir() string { return filepath.Dir(s.fileAbs()) }

// dotEnv is the repo-relative path of the `.env` next to the Compose file.
func (s stack) dotEnv() string { return path.Join(path.Dir(s.file), ".env") }

func (s stack) args(sub ...string) []string {
	return append([]string{"compose", "-p", s.project, "-f", s.fileAbs(), "--project-directory", s.projectDir()}, sub...)
}

// Execute implements agent.Executor.
func (e *Executor) Execute(ctx context.Context, job *api.AgentJob, rep agent.Reporter) agent.Outcome {
	e.defaults()
	p, err := newPaths(e.DataDir, job.Repo, job.Id, job.Sha)
	if err != nil {
		return failed(err)
	}
	pl, err := validateConfig(job.Config, p.repo)
	if err != nil {
		return failed(fmt.Errorf(".homelab.yml: %w", err))
	}

	// The allowlist is checked before anything touches the device.
	if _, err := tmpl.CheckAllowed(e.Settings, rep, job.Repo, "compose"); err != nil {
		return failed(err)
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

	s := stack{dir: p.checkout, file: pl.file, project: pl.project}
	if err := rep.Step(StepClone, func() error {
		if err := tmpl.Fetch(ctx, e.Runner, rep, remote, job.Sha, job.CloneToken, p.checkout); err != nil {
			return err
		}
		s.file, err = findFile(p.checkout, pl.file)
		if err != nil {
			return err
		}
		rep.Logf("compose file %s, project %s", s.file, s.project)
		return nil
	}); err != nil {
		return failed(err)
	}
	if st.Current != nil && st.Current.Project != s.project {
		rep.Logf("warning: the previous deploy used project %q; its containers keep running. Stop them with: docker compose -p %s down", st.Current.Project, st.Current.Project)
	}

	var written []string
	if pl.env == nil && len(pl.envFiles) == 0 {
		rep.Skip(StepEnv)
	} else if err := rep.Step(StepEnv, func() error {
		written, err = e.writeEnv(ctx, rep, p, s, pl.env, pl.envFiles, false)
		return err
	}); err != nil {
		return failed(err)
	}

	// `docker compose config` resolves the file the way `up` will, so the
	// mount check sees the same paths. Nothing has changed on the device
	// yet, so a failure here needs no rollback.
	if err := rep.Step(StepConfig, func() error { return e.checkConfig(ctx, rep, s, written) }); err != nil {
		return failed(err)
	}

	var wait bool
	cause := rep.Step(StepUp, func() error {
		uctx, cancel := context.WithTimeout(ctx, e.UpTimeout)
		defer cancel()
		var err error
		wait, err = e.up(uctx, rep, s)
		if err != nil && errors.Is(uctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("docker compose up timed out after %s: %w", e.UpTimeout, err)
		}
		return err
	})
	if cause == nil && !wait && pl.healthURL == "" && pl.healthCmd == "" {
		rep.Logf("warning: this docker compose has no `up --wait` and .homelab.yml has no health check, so the deploy is green once the containers start")
	}
	if cause == nil && (pl.healthURL != "" || pl.healthCmd != "") {
		cause = rep.Step(StepHealth, func() error { return e.health(ctx, rep, pl, s, job) })
	}
	if cause != nil {
		return e.rollback(ctx, rep, p, st, cause)
	}

	st.promote(Release{
		Sha: job.Sha, Dir: p.checkout, DeployID: job.Id, File: s.file, Project: s.project,
		Env: pl.env, EnvFiles: pl.envFiles, DeployedAt: time.Now().UTC(),
	})
	if err := saveState(p.stateFile, st); err != nil {
		rep.Logf("warning: could not save state: %v", err)
	}
	return agent.Outcome{Status: api.JobSucceeded}
}

// findFile picks the Compose file in the checkout and checks it is a
// regular file that stays inside it.
func findFile(checkout, file string) (string, error) {
	if file == "" {
		for _, f := range DefaultFiles {
			if fi, err := os.Lstat(filepath.Join(checkout, f)); err == nil && fi.Mode().IsRegular() {
				return f, nil
			}
		}
		return "", fmt.Errorf("no Compose file at the repo root (looked for %s); add one, or set file in .homelab.yml", strings.Join(DefaultFiles, ", "))
	}
	full := filepath.Join(checkout, filepath.FromSlash(file))
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", fmt.Errorf("compose file %s is not in the repo at this commit", file)
	}
	root, err := filepath.EvalSymlinks(checkout)
	if err != nil {
		return "", err
	}
	if !within(root, real) {
		return "", fmt.Errorf("compose file %s points outside the repo", file)
	}
	if fi, err := os.Stat(real); err != nil || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("compose file %s is not a regular file", file)
	}
	return file, nil
}

// within reports whether p is root or inside it. Both must be clean.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// writeEnv fetches each secret source and writes its file (mode 0600) into
// the checkout: `env` to the .env next to the Compose file, env_files to
// their paths. With replace it first removes files it wrote before (a
// rollback re-fetching secrets); otherwise a file the repo already has is
// an error, so a secret never overwrites a tracked file. It returns the
// repo-relative paths written.
func (e *Executor) writeEnv(ctx context.Context, rep agent.Reporter, p *paths, s stack, env *api.EnvSource, files map[string]api.EnvSource, replace bool) ([]string, error) {
	targets := map[string]api.EnvSource{}
	for k, v := range files {
		targets[k] = v
	}
	if env != nil {
		if _, dup := targets[s.dotEnv()]; dup {
			return nil, fmt.Errorf("env_files names %s, which env already writes; use env or this entry, not both", s.dotEnv())
		}
		targets[s.dotEnv()] = *env
	}
	if len(targets) > 0 && (e.Infisical == nil || e.Secrets == nil) {
		return nil, errors.New("this device has no Infisical identity; run hl agent infisical login on it, or remove env and env_files from .homelab.yml")
	}
	keys := make([]string, 0, len(targets))
	for k := range targets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var written []string
	for _, rel := range keys {
		ref, err := envRef(targets[rel])
		if err != nil {
			return written, fmt.Errorf("%s: %w", rel, err)
		}
		rep.Logf("fetching secrets for %s from Infisical: path %s, environment %s", rel, ref.Path, ref.Environment)
		vals, proj, err := e.Secrets.Fetch(ctx, *e.Infisical, p.owner+"/"+p.repo, ref)
		if err != nil {
			return written, fmt.Errorf("%s: %w", rel, err)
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
		content, skipped := docker.RenderEnv(vals)
		for _, k := range skipped {
			rep.Logf("warning: skipped secret %q: not a valid variable name", k)
		}
		if err := writeSecretFile(s.dir, rel, content, replace); err != nil {
			return written, err
		}
		written = append(written, rel)
		rep.Logf("wrote %d secrets to %s (mode 0600)", len(vals)-len(skipped), rel)
	}
	return written, nil
}

// writeSecretFile writes content to rel inside checkout with mode 0600.
// No directory on the way may be a symlink, and the file must not exist
// (unless replace, when a regular file is removed first).
func writeSecretFile(checkout, rel, content string, replace bool) error {
	if !ValidRepoPath(rel) {
		return fmt.Errorf("%s is not a path inside the repo", rel)
	}
	segs := strings.Split(rel, "/")
	dir := checkout
	for _, seg := range segs[:len(segs)-1] {
		dir = filepath.Join(dir, seg)
		fi, err := os.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Mkdir(dir, 0o700); err != nil {
				return err
			}
		case err != nil:
			return err
		case !fi.IsDir():
			return fmt.Errorf("can't write %s: %s is not a directory in the repo", rel, filepath.Base(dir))
		}
	}
	full := filepath.Join(checkout, filepath.FromSlash(rel))
	if replace {
		if fi, err := os.Lstat(full); err == nil && fi.Mode().IsRegular() {
			if err := os.Remove(full); err != nil {
				return err
			}
		}
	}
	f, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("the repo already has %s; secrets are never written over a committed file, so remove it from git or write the secrets to another path", rel)
	}
	if err != nil {
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// resolved is the part of `docker compose config --format json` the mount
// check reads.
type resolved struct {
	Services map[string]struct {
		Volumes []struct {
			Type   string `json:"type"`
			Source string `json:"source"`
		} `json:"volumes"`
	} `json:"services"`
	Configs map[string]struct {
		File string `json:"file"`
	} `json:"configs"`
	Secrets map[string]struct {
		File string `json:"file"`
	} `json:"secrets"`
}

// checkConfig validates the Compose file with `docker compose config` and
// rejects bind mounts of paths inside the checkout, other than tracked
// files and the env files the agent wrote: checkouts are replaced on every
// deploy and pruned, so data kept there would be lost.
func (e *Executor) checkConfig(ctx context.Context, rep agent.Reporter, s stack, written []string) error {
	// The resolved config has the secrets interpolated into it, so it is
	// captured, never logged.
	var out bytes.Buffer
	if err := tmpl.Run(ctx, e.Runner, rep, runner.Cmd{
		Dir: s.projectDir(), Name: "docker", Args: s.args("config", "--format", "json"), Stdout: &out,
	}); err != nil {
		return fmt.Errorf("the Compose file is not valid: %w", err)
	}
	var cfg resolved
	if err := json.Unmarshal(out.Bytes(), &cfg); err != nil {
		return fmt.Errorf("read docker compose config output: %w", err)
	}

	var tracked bytes.Buffer
	if err := tmpl.Run(ctx, e.Runner, rep, runner.Cmd{
		Dir: s.dir, Name: "git", Args: []string{"ls-files", "-z"}, Stdout: &tracked,
	}); err != nil {
		return err
	}
	allowed := map[string]bool{}
	for _, f := range strings.Split(tracked.String(), "\x00") {
		if f != "" {
			allowed[f] = true
		}
	}
	for _, f := range written {
		allowed[f] = true
	}

	roots := []string{filepath.Clean(s.dir)}
	if real, err := filepath.EvalSymlinks(s.dir); err == nil && real != roots[0] {
		roots = append(roots, real)
	}
	type mount struct{ owner, source string }
	var mounts []mount
	names := make([]string, 0, len(cfg.Services))
	for n := range cfg.Services {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		for _, v := range cfg.Services[n].Volumes {
			if v.Type == "bind" {
				mounts = append(mounts, mount{"service " + n, v.Source})
			}
		}
	}
	for n, c := range cfg.Configs {
		if c.File != "" {
			mounts = append(mounts, mount{"config " + n, c.File})
		}
	}
	for n, c := range cfg.Secrets {
		if c.File != "" {
			mounts = append(mounts, mount{"secret " + n, c.File})
		}
	}

	var bad []string
	for _, m := range mounts {
		if !filepath.IsAbs(m.source) {
			continue // compose makes bind sources absolute; anything else isn't a host path
		}
		src := filepath.Clean(m.source)
		for _, root := range roots {
			if !within(root, src) {
				continue
			}
			rel, _ := filepath.Rel(root, src)
			rel = filepath.ToSlash(rel)
			if allowed[rel] && isRegular(filepath.Join(s.dir, filepath.FromSlash(rel))) {
				break
			}
			show := "./" + rel
			if rel == "." {
				show = "the checkout itself"
			}
			bad = append(bad, fmt.Sprintf("%s mounts %s", m.owner, show))
			break
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("%w: %s. Each deploy gets a fresh checkout and old ones are deleted, so anything written there is lost. "+
			"Use an absolute host path (/srv/my-stack/data), a path from an environment variable (${DATA_DIR}/data), or a named volume. "+
			"Mounting a single file committed to the repo is fine", ErrCheckoutMount, strings.Join(bad, "; "))
	}
	rep.Logf("config ok: %d services, no bind mounts into the checkout except committed files", len(cfg.Services))
	return nil
}

func isRegular(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().IsRegular()
}

// upFlags asks `docker compose up --help` which of --wait and
// --wait-timeout this Compose version supports.
func (e *Executor) upFlags(ctx context.Context, rep agent.Reporter) (wait, waitTimeout bool) {
	var out bytes.Buffer
	err := e.Runner.Run(ctx, runner.Cmd{Name: "docker", Args: []string{"compose", "up", "--help"}, Stdout: &out, Stderr: &bytes.Buffer{}})
	if err != nil {
		rep.Logf("warning: docker compose up --help failed (%v); not using --wait", err)
		return false, false
	}
	help := out.String()
	return strings.Contains(help, "--wait "), strings.Contains(help, "--wait-timeout")
}

// up runs `docker compose up` for s and reports whether it used --wait.
func (e *Executor) up(ctx context.Context, rep agent.Reporter, s stack) (bool, error) {
	wait, waitTimeout := e.upFlags(ctx, rep)
	args := s.args("up", "-d", "--build", "--remove-orphans")
	if wait {
		args = append(args, "--wait")
		if waitTimeout {
			args = append(args, "--wait-timeout", fmt.Sprint(int(e.WaitTimeout.Seconds())))
		}
	}
	return wait, tmpl.Run(ctx, e.Runner, rep, runner.Cmd{
		Dir: s.projectDir(), Name: "docker", Args: args, Env: []string{"BUILDKIT_PROGRESS=plain"},
	})
}

// health runs the `health` check. A command gets the Compose project and
// file in its environment (so plain `docker compose ps` works), but no
// secrets.
func (e *Executor) health(ctx context.Context, rep agent.Reporter, pl *plan, s stack, job *api.AgentJob) error {
	return tmpl.Health{
		URL: pl.healthURL, Command: pl.healthCmd, Dir: s.projectDir(),
		Env: []string{
			"COMPOSE_PROJECT_NAME=" + s.project,
			"COMPOSE_FILE=" + s.fileAbs(),
			"HOMELAB_SHA=" + job.Sha,
			"HOMELAB_REPO=" + job.Repo,
		},
		Window: e.HealthWindow, Interval: e.HealthInterval, Attempt: e.HealthAttempt, Get: e.HTTPGet,
	}.Wait(ctx, e.Runner, rep)
}

// rollback brings the last good deploy's checkout back up after `up` or
// the health check failed. With no last good deploy it does nothing: a
// `down` could stop a stack this repo just adopted.
func (e *Executor) rollback(ctx context.Context, rep agent.Reporter, p *paths, st *State, cause error) agent.Outcome {
	prev := st.Current
	if prev == nil {
		rep.Logf("no earlier successful deploy on this device to roll back to; the stack is left as docker compose up left it")
		return failed(fmt.Errorf("%w; nothing to roll back to", cause))
	}
	if fi, err := os.Stat(prev.Dir); err != nil || !fi.IsDir() {
		rep.Logf("the checkout of %s is gone (%s); can't roll back", tmpl.ShortSha(prev.Sha), prev.Dir)
		return failed(fmt.Errorf("%w; the previous checkout is gone, so it could not roll back", cause))
	}
	rep.AddStep(StepRollback)
	if errors.Is(ctx.Err(), context.Canceled) {
		rep.Skip(StepRollback)
		return failed(fmt.Errorf("%w; the deploy was aborted, so it did not roll back", cause))
	}
	// The rollback runs even if the deploy used up the job's time.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), e.RollbackTimeout)
	defer cancel()
	target := tmpl.ShortSha(prev.Sha)
	s := stack{dir: prev.Dir, file: prev.File, project: prev.Project}
	rerr := rep.Step(StepRollback, func() error {
		rep.Logf("rolling back to %s (%s)", target, prev.Dir)
		if prev.Env != nil || len(prev.EnvFiles) > 0 {
			if _, err := e.writeEnv(rctx, rep, p, s, prev.Env, prev.EnvFiles, true); err != nil {
				rep.Logf("warning: could not re-fetch secrets (%v); using the env files from that deploy", err)
			}
		}
		_, err := e.up(rctx, rep, s)
		if err != nil && errors.Is(rctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("rollback timed out after %s: %w", e.RollbackTimeout, err)
		}
		return err
	})
	if rerr != nil {
		return failed(fmt.Errorf("%w; rollback also failed: %v", cause, rerr))
	}
	return agent.Outcome{Status: api.JobRolledBack, Err: fmt.Errorf("%w; rolled back to %s", cause, target)}
}

// prune removes old checkouts of this repo (and the secret files in them):
// it keeps the newest Keep, plus the current and previous releases.
func (e *Executor) prune(rep agent.Reporter, p *paths, st *State) {
	var keep []string
	for _, r := range []*Release{st.Current, st.Previous} {
		if r != nil {
			keep = append(keep, r.Dir)
		}
	}
	tmpl.PruneCheckouts(rep, p.serviceDir, e.Keep, keep...)
}
