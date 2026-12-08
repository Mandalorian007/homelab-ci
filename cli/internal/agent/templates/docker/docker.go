// Package docker is the `docker` template: clone, build an image tagged by
// sha on this device, write .env from Infisical, compose up, health check,
// and roll back to the previous release on failure.
package docker

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/runner"
	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/infisical"
)

// Step names, in order.
const (
	StepClone    = "clone"
	StepBuild    = "build"
	StepEnv      = "env"
	StepUp       = "up"
	StepHealth   = "health"
	StepRollback = "rollback"
)

// SecretsFetcher fetches secrets from Infisical. It picks the project for
// repo (owner/name) itself and reports which one it used.
type SecretsFetcher interface {
	Fetch(ctx context.Context, creds infisical.Credentials, repo string, ref infisical.Ref) (map[string]string, infisical.Project, error)
}

// Executor runs the docker template.
type Executor struct {
	Runner    runner.Runner
	Secrets   SecretsFetcher
	Infisical *infisical.Credentials // nil when the device has no identity
	DataDir   string                 // ~/.local/share/homelab-ci

	// Health, when set, configures the checker (tests use it for fakes).
	Health func(c *Checker)
}

var _ agent.Executor = (*Executor)(nil)

// Steps implements agent.Executor.
func (e *Executor) Steps(*api.AgentJob) []string {
	return []string{StepClone, StepBuild, StepEnv, StepUp, StepHealth}
}

// paths and names for one job.
type names struct {
	owner, repo string
	release     string // work/<owner>/<repo>/<sha>
	src         string // release/src
	envFile     string // release/.env
	composeFile string // release/compose.yml
	stateFile   string // state/<owner>-<repo>.json
	repoWorkDir string // work/<owner>/<repo>
	image       string // homelab/<owner>-<repo>:<sha>
	project     string // hl-<owner>-<repo>, also the container name
}

var (
	ghNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	shaRe    = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	slugRe   = regexp.MustCompile(`[^a-z0-9]+`)
)

func slug(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

func newNames(dataDir, fullName, sha string) (*names, error) {
	owner, repo, ok := strings.Cut(fullName, "/")
	if !ok || !ghNameRe.MatchString(owner) || !ghNameRe.MatchString(repo) ||
		owner == "." || owner == ".." || repo == "." || repo == ".." {
		return nil, fmt.Errorf("invalid repo name %q", fullName)
	}
	if !shaRe.MatchString(sha) {
		return nil, fmt.Errorf("invalid commit sha %q", sha)
	}
	n := &names{owner: owner, repo: repo}
	n.repoWorkDir = filepath.Join(dataDir, "work", owner, repo)
	n.release = filepath.Join(n.repoWorkDir, sha)
	n.src = filepath.Join(n.release, "src")
	n.envFile = filepath.Join(n.release, ".env")
	n.composeFile = filepath.Join(n.release, "compose.yml")
	n.stateFile = filepath.Join(dataDir, "state", owner+"-"+repo+".json")
	n.image = "homelab/" + slug(owner) + "-" + slug(repo) + ":" + sha
	n.project = "hl-" + slug(owner) + "-" + slug(repo)
	return n, nil
}

func failed(err error) agent.Outcome { return agent.Outcome{Status: api.JobFailed, Err: err} }

// Execute implements agent.Executor. The deploy config is job.Config, the
// .homelab.yml the server parsed and validated at this sha; the device
// never reads the file itself.
func (e *Executor) Execute(ctx context.Context, job *api.AgentJob, rep agent.Reporter) agent.Outcome {
	n, err := newNames(e.DataDir, job.Repo, job.Sha)
	if err != nil {
		return failed(err)
	}
	cfg := job.Config
	if err := validateConfig(cfg); err != nil {
		return failed(fmt.Errorf(".homelab.yml: %w", err))
	}
	remote, err := cloneRemote(job.CloneUrl, n)
	if err != nil {
		return failed(err)
	}
	st, err := loadState(n.stateFile)
	if err != nil {
		return failed(fmt.Errorf("read state %s: %w", n.stateFile, err))
	}

	// Before `up`, a failure never touches the running version.
	if err := rep.Step(StepClone, func() error { return e.clone(ctx, rep, remote, job, n) }); err != nil {
		return failed(err)
	}
	if err := rep.Step(StepBuild, func() error { return e.build(ctx, rep, n) }); err != nil {
		return failed(err)
	}
	envFile := ""
	if cfg.Env == nil {
		rep.Skip(StepEnv)
	} else {
		if err := rep.Step(StepEnv, func() error { return e.env(ctx, rep, *cfg.Env, n) }); err != nil {
			return failed(err)
		}
		envFile = n.envFile
	}

	// From `up` on, a failure rolls back.
	var cause error
	cause = rep.Step(StepUp, func() error { return e.up(ctx, rep, cfg, n, envFile) })
	if cause == nil {
		cause = rep.Step(StepHealth, func() error { return e.health(ctx, rep, deref(cfg.Health), n) })
	}
	if cause != nil {
		return e.rollback(ctx, rep, n, st, job.Sha, cause)
	}

	st.promote(Release{Sha: job.Sha, Image: n.image, Dir: n.release, ComposeFile: n.composeFile, DeployedAt: time.Now().UTC()})
	if err := saveState(n.stateFile, st); err != nil {
		rep.Logf("warning: could not save state (rollback to this release may not work): %v", err)
	}
	e.prune(rep, n, st)
	return agent.Outcome{Status: api.JobSucceeded}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// validateConfig re-checks the server-validated config before anything runs
// on the device (defence in depth), with the server's .homelab.yml rules.
func validateConfig(cfg api.HomelabConfig) error {
	if cfg.Template != api.TemplateDocker {
		return fmt.Errorf("template %q is not the docker template", cfg.Template)
	}
	if err := ValidatePorts(cfg.Ports); err != nil {
		return err
	}
	for _, v := range cfg.Volumes {
		if err := ValidateVolume(v); err != nil {
			return err
		}
	}
	if h := deref(cfg.Health); h != "" {
		u, err := url.Parse(h)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("health %q must be an http(s) URL", h)
		}
	}
	if cfg.Env != nil {
		if _, err := envRef(*cfg.Env); err != nil {
			return err
		}
	}
	return nil
}

func envRef(src api.EnvSource) (infisical.Ref, error) {
	return infisical.NewRef(string(src.Provider), src.Path, src.Environment)
}

// cloneRemote checks the job's cloneUrl: https, no credentials, and a path
// that is exactly the job's repo, so a bad URL can't send the clone (and
// the token) somewhere else.
func cloneRemote(cloneURL string, n *names) (*url.URL, error) {
	u, err := url.Parse(cloneURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("invalid clone URL %q", cloneURL)
	}
	if want := "/" + n.owner + "/" + n.repo + ".git"; !strings.EqualFold(u.Path, want) {
		return nil, fmt.Errorf("clone URL %q does not match repo %s/%s", cloneURL, n.owner, n.repo)
	}
	return u, nil
}

// run logs and runs one command with masked output. On failure the error
// carries the command's last stderr line (e.g. git's "fatal: ..."), so the
// deploy error says why, not just "exit status 128". The agent masks the
// final error before reporting it.
func (e *Executor) run(ctx context.Context, rep agent.Reporter, c runner.Cmd) error {
	rep.Logf("$ %s", c.String())
	stdout, stderr := rep.Output(api.StreamStdout), rep.Output(api.StreamStderr)
	var tail lastLine
	if c.Stdout == nil {
		c.Stdout = stdout
	}
	if c.Stderr == nil {
		c.Stderr = io.MultiWriter(stderr, &tail)
	}
	err := e.Runner.Run(ctx, c)
	stdout.Close()
	stderr.Close()
	if err != nil {
		sub := c.Name
		if len(c.Args) > 0 {
			sub += " " + c.Args[0]
		}
		if line := tail.String(); line != "" {
			return fmt.Errorf("%s: %w: %s", sub, err, line)
		}
		return fmt.Errorf("%s: %w", sub, err)
	}
	return nil
}

// lastLine keeps the last non-empty line written to it, capped in length.
type lastLine struct {
	buf  []byte
	last string
}

const maxTailLine = 300

func (l *lastLine) Write(p []byte) (int, error) {
	l.buf = append(l.buf, p...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			break
		}
		if s := strings.TrimSpace(string(l.buf[:i])); s != "" {
			l.last = s
		}
		l.buf = l.buf[i+1:]
	}
	if len(l.buf) > 4*maxTailLine {
		l.buf = l.buf[len(l.buf)-4*maxTailLine:]
	}
	return len(p), nil
}

func (l *lastLine) String() string {
	s := strings.TrimSpace(string(l.buf))
	if s == "" {
		s = l.last
	}
	if len(s) > maxTailLine {
		s = s[:maxTailLine] + "..."
	}
	return s
}

// clone shallow-fetches exactly job.Sha into release/src. The token is
// passed to git through GIT_CONFIG_* environment variables as an HTTP
// header, so it never appears in argv, the remote URL, .git/config or logs.
func (e *Executor) clone(ctx context.Context, rep agent.Reporter, remoteURL *url.URL, job *api.AgentJob, n *names) error {
	if err := os.RemoveAll(n.release); err != nil {
		return err
	}
	if err := os.MkdirAll(n.src, 0o700); err != nil {
		return err
	}
	remote := remoteURL.String()
	base := remoteURL.Scheme + "://" + remoteURL.Host
	env := []string{"GIT_TERMINAL_PROMPT=0"}
	if job.CloneToken != "" {
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + job.CloneToken))
		rep.Mask(job.CloneToken, basic)
		env = append(env,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=http."+base+"/.extraheader",
			"GIT_CONFIG_VALUE_0=AUTHORIZATION: basic "+basic,
		)
	}
	steps := []runner.Cmd{
		{Name: "git", Args: []string{"init", "-q"}},
		{Name: "git", Args: []string{"fetch", "--depth", "1", "--no-tags", remote, job.Sha}, Env: env},
		{Name: "git", Args: []string{"checkout", "-q", "--detach", "FETCH_HEAD"}},
	}
	for _, c := range steps {
		c.Dir = n.src
		if err := e.run(ctx, rep, c); err != nil {
			return err
		}
	}
	return nil
}

func (e *Executor) build(ctx context.Context, rep agent.Reporter, n *names) error {
	return e.run(ctx, rep, runner.Cmd{
		Dir:  n.src,
		Name: "docker",
		Args: []string{"build", "-t", n.image, "--label", "homelab-ci.repo=" + n.owner + "/" + n.repo, "."},
		Env:  []string{"BUILDKIT_PROGRESS=plain"},
	})
}

func (e *Executor) env(ctx context.Context, rep agent.Reporter, src api.EnvSource, n *names) error {
	ref, err := envRef(src)
	if err != nil {
		return err
	}
	if e.Infisical == nil || e.Secrets == nil {
		return errors.New("this device has no Infisical identity; run hl agent infisical login on it")
	}
	rep.Logf("fetching secrets from Infisical: path %s, environment %s", ref.Path, ref.Environment)
	vals, proj, err := e.Secrets.Fetch(ctx, *e.Infisical, n.owner+"/"+n.repo, ref)
	if err != nil {
		return err
	}
	for _, v := range vals {
		rep.Mask(v)
	}
	if proj.Fallback {
		label := proj.ID
		if proj.Name != "" {
			label = proj.Name + " (" + proj.ID + ")"
		}
		rep.Logf("no Infisical project is named %q; used this device's default project %s", n.repo, label)
	} else {
		rep.Logf("used Infisical project %s (%s), named after the repo", proj.Name, proj.ID)
	}
	content, skipped := RenderEnv(vals)
	for _, k := range skipped {
		rep.Logf("warning: skipped secret %q: not a valid variable name", k)
	}
	if err := writeFile0600(n.envFile, content); err != nil {
		return fmt.Errorf("write .env: %w", err)
	}
	rep.Logf("wrote %d secrets to .env (mode 0600)", len(vals)-len(skipped))
	return nil
}

func writeFile0600(path, content string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func (e *Executor) up(ctx context.Context, rep agent.Reporter, cfg api.HomelabConfig, n *names, envFile string) error {
	compose, err := RenderCompose(ComposeSpec{
		Project: n.project, Image: n.image, Container: n.project,
		EnvFile: envFile, Ports: cfg.Ports, Volumes: cfg.Volumes,
	})
	if err != nil {
		return err
	}
	if err := writeFile0600(n.composeFile, compose); err != nil {
		return fmt.Errorf("write compose.yml: %w", err)
	}
	return e.composeUp(ctx, rep, n.project, n.composeFile)
}

func (e *Executor) composeUp(ctx context.Context, rep agent.Reporter, project, file string) error {
	return e.run(ctx, rep, runner.Cmd{
		Dir:  filepath.Dir(file),
		Name: "docker",
		Args: []string{"compose", "-p", project, "-f", file, "up", "-d", "--remove-orphans"},
	})
}

func (e *Executor) health(ctx context.Context, rep agent.Reporter, healthURL string, n *names) error {
	c := &Checker{
		Logf: rep.Logf,
		Inspect: func(ctx context.Context) (string, int, error) {
			var out bytes.Buffer
			err := e.Runner.Run(ctx, runner.Cmd{
				Name: "docker", Args: []string{"inspect", "-f", "{{.State.Status}} {{.RestartCount}}", n.project},
				Stdout: &out, Stderr: &bytes.Buffer{},
			})
			if err != nil {
				return "", 0, err
			}
			return parseInspect(out.String())
		},
	}
	if e.Health != nil {
		e.Health(c)
	}
	return c.Check(ctx, healthURL)
}

func parseInspect(s string) (string, int, error) {
	f := strings.Fields(s)
	if len(f) != 2 {
		return "", 0, fmt.Errorf("unexpected docker inspect output %q", strings.TrimSpace(s))
	}
	n, err := strconv.Atoi(f[1])
	if err != nil {
		return "", 0, fmt.Errorf("unexpected restart count %q", f[1])
	}
	return f[0], n, nil
}

// rollback restores the previous release after a failure at or after `up`.
func (e *Executor) rollback(ctx context.Context, rep agent.Reporter, n *names, st *State, sha string, cause error) agent.Outcome {
	rep.AddStep(StepRollback)
	target := st.rollbackTarget(sha)
	if target == nil {
		rerr := rep.Step(StepRollback, func() error {
			rep.Logf("no previous release on this device; stopping the failed release")
			return e.run(ctx, rep, runner.Cmd{
				Dir: n.release, Name: "docker",
				Args: []string{"compose", "-p", n.project, "-f", n.composeFile, "down"},
			})
		})
		if rerr != nil {
			return failed(fmt.Errorf("%w; stopping the failed release also failed: %v", cause, rerr))
		}
		return failed(fmt.Errorf("%w; no previous release to roll back to", cause))
	}
	rerr := rep.Step(StepRollback, func() error {
		rep.Logf("rolling back to %s (%s)", shortSha(target.Sha), target.Image)
		if _, err := os.Stat(target.ComposeFile); err != nil {
			return fmt.Errorf("previous compose file is missing: %w", err)
		}
		return e.composeUp(ctx, rep, n.project, target.ComposeFile)
	})
	if rerr != nil {
		return failed(fmt.Errorf("%w; rollback to %s failed: %v", cause, shortSha(target.Sha), rerr))
	}
	return agent.Outcome{Status: api.JobRolledBack, Err: fmt.Errorf("%w; rolled back to %s", cause, shortSha(target.Sha))}
}

// prune removes release directories other than current and previous.
func (e *Executor) prune(rep agent.Reporter, n *names, st *State) {
	keep := map[string]bool{}
	for _, r := range []*Release{st.Current, st.Previous} {
		if r != nil {
			keep[r.Sha] = true
		}
	}
	entries, err := os.ReadDir(n.repoWorkDir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() && !keep[ent.Name()] {
			if err := os.RemoveAll(filepath.Join(n.repoWorkDir, ent.Name())); err != nil {
				rep.Logf("warning: could not remove old release %s: %v", ent.Name(), err)
			}
		}
	}
}

func shortSha(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}
