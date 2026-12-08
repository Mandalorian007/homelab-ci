package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/runner"
	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
	"github.com/Mandalorian007/homelab-ci/cli/internal/infisical"
	"github.com/Mandalorian007/homelab-ci/cli/internal/mask"
)

// fakeRunner records commands and fails those matching a prefix.
type fakeRunner struct {
	mu       sync.Mutex
	cmds     []runner.Cmd
	failOn   map[string]error  // "docker build" → error
	stdout   map[string]string // prefix → output to write
	failOnce map[string]bool   // fail only the first matching command
}

func (f *fakeRunner) Run(_ context.Context, c runner.Cmd) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cmds = append(f.cmds, c)
	line := c.String()
	for prefix, out := range f.stdout {
		if strings.HasPrefix(line, prefix) && c.Stdout != nil {
			_, _ = io.WriteString(c.Stdout, out)
		}
	}
	for prefix, err := range f.failOn {
		if strings.HasPrefix(line, prefix) {
			if f.failOnce[prefix] {
				delete(f.failOn, prefix)
			}
			return err
		}
	}
	return nil
}

func (f *fakeRunner) lines() []string {
	var out []string
	for _, c := range f.cmds {
		out = append(out, c.String())
	}
	return out
}

// fakeReporter records steps and masked logs.
type fakeReporter struct {
	mu     sync.Mutex
	masker *mask.Masker
	events []string // "clone:running", "clone:succeeded", …
	logs   []string
}

func newReporter() *fakeReporter { return &fakeReporter{masker: mask.New()} }

func (r *fakeReporter) ev(s string) { r.mu.Lock(); r.events = append(r.events, s); r.mu.Unlock() }

func (r *fakeReporter) Step(name string, fn func() error) error {
	r.ev(name + ":running")
	err := fn()
	if err != nil {
		r.ev(name + ":failed")
	} else {
		r.ev(name + ":succeeded")
	}
	return err
}
func (r *fakeReporter) Skip(name string)    { r.ev(name + ":skipped") }
func (r *fakeReporter) AddStep(name string) { r.ev(name + ":added") }
func (r *fakeReporter) Logf(format string, args ...any) {
	r.mu.Lock()
	r.logs = append(r.logs, r.masker.Mask(fmt.Sprintf(format, args...)))
	r.mu.Unlock()
}
func (r *fakeReporter) Output(api.LogStream) io.WriteCloser {
	return mask.NewLineWriter(r.masker, func(l string) { r.mu.Lock(); r.logs = append(r.logs, l); r.mu.Unlock() })
}
func (r *fakeReporter) Mask(v ...string) { r.masker.Add(v...) }

type fakeSecrets struct{ vals map[string]string }

func (f fakeSecrets) Fetch(_ context.Context, _ infisical.Credentials, repo string, _ infisical.Ref) (map[string]string, infisical.Project, error) {
	if repo != "Acme/My-Bot" {
		return nil, infisical.Project{}, fmt.Errorf("unexpected repo %q", repo)
	}
	return f.vals, infisical.Project{ID: "proj-id", Name: "my-bot"}, nil
}

const (
	sha1 = "1111111111111111111111111111111111111111"
	sha2 = "2222222222222222222222222222222222222222"
)

func newExec(t *testing.T, fr *fakeRunner, healthErr error) *Executor {
	t.Helper()
	return &Executor{
		Runner:    fr,
		Secrets:   fakeSecrets{vals: map[string]string{"DISCORD_TOKEN": "discord-secret-value", "PORT": "3000"}},
		Infisical: &infisical.Credentials{SiteURL: "https://infisical.example.com", ClientID: "c", ClientSecret: "s", ProjectID: "p"},
		DataDir:   t.TempDir(),
		Health: func(c *Checker) {
			c.Sleep = func(context.Context, time.Duration) error { return nil }
			c.Get = func(context.Context, string) (int, error) {
				if healthErr != nil {
					return 0, healthErr
				}
				return 200, nil
			}
			c.HTTPWindow = time.Nanosecond
		},
	}
}

func ptr[T any](v T) *T { return &v }

// job is an AgentJob as the server sends it: config is the parsed
// .homelab.yml, env already expanded into an EnvSource.
func job(sha string) *api.AgentJob {
	return &api.AgentJob{
		Id: 7, Repo: "Acme/My-Bot", Sha: sha, Ref: "refs/heads/main", Trigger: "push",
		CloneToken: "ghs_jobtoken123", CloneUrl: "https://github.com/Acme/My-Bot.git",
		CloneTokenExpiresAt: time.Now().Add(time.Hour),
		Config: api.HomelabConfig{
			Template: api.TemplateDocker, Target: "mini",
			Env:    &api.EnvSource{Provider: api.EnvProviderInfisical, Path: "/my-bot", Environment: "prod"},
			Health: ptr("http://localhost:3000/health"), Ports: []string{"3000:3000"}, Volumes: []string{"data:/app/data"},
		},
	}
}

func TestExecuteHappyPathStepOrder(t *testing.T) {
	fr := &fakeRunner{}
	e := newExec(t, fr, nil)
	rep := newReporter()
	out := e.Execute(context.Background(), job(sha1), rep)
	if out.Status != api.JobSucceeded || out.Err != nil {
		t.Fatalf("outcome %+v", out)
	}
	wantEvents := []string{
		"clone:running", "clone:succeeded", "build:running", "build:succeeded",
		"env:running", "env:succeeded", "up:running", "up:succeeded", "health:running", "health:succeeded",
	}
	if strings.Join(rep.events, " ") != strings.Join(wantEvents, " ") {
		t.Fatalf("events:\n got %v\nwant %v", rep.events, wantEvents)
	}

	release := filepath.Join(e.DataDir, "work", "Acme", "My-Bot", sha1)
	compose := filepath.Join(release, "compose.yml")
	wantCmds := []string{
		"git init -q",
		"git fetch --depth 1 --no-tags https://github.com/Acme/My-Bot.git " + sha1,
		"git checkout -q --detach FETCH_HEAD",
		"docker build -t homelab/acme-my-bot:" + sha1 + " --label homelab-ci.repo=Acme/My-Bot .",
		"docker compose -p hl-acme-my-bot -f " + compose + " up -d --remove-orphans",
	}
	if strings.Join(fr.lines(), "\n") != strings.Join(wantCmds, "\n") {
		t.Fatalf("commands:\n got %q\nwant %q", fr.lines(), wantCmds)
	}

	// The token never appears in argv; it goes through env as a header.
	for _, c := range fr.cmds {
		if strings.Contains(c.String(), "ghs_jobtoken123") {
			t.Fatalf("token in argv: %s", c.String())
		}
	}
	fetch := fr.cmds[1]
	if !containsPrefix(fetch.Env, "GIT_CONFIG_VALUE_0=AUTHORIZATION: basic ") || fetch.Dir != filepath.Join(release, "src") {
		t.Fatalf("fetch env/dir: %v %s", fetch.Env, fetch.Dir)
	}

	// .env is 0600 and holds the secrets; compose.yml references it.
	st, err := os.Stat(filepath.Join(release, ".env"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf(".env: %v %v", err, st)
	}
	env, _ := os.ReadFile(filepath.Join(release, ".env"))
	if !strings.Contains(string(env), "DISCORD_TOKEN='discord-secret-value'") {
		t.Fatalf(".env = %s", env)
	}
	cy, _ := os.ReadFile(compose)
	if !strings.Contains(string(cy), `"`+filepath.Join(release, ".env")+`"`) {
		t.Fatalf("compose.yml missing env_file:\n%s", cy)
	}

	// Secrets are registered with the masker.
	if got := rep.masker.Mask("x discord-secret-value ghs_jobtoken123"); strings.Contains(got, "secret") || strings.Contains(got, "jobtoken") {
		t.Fatalf("not masked: %s", got)
	}

	// The deploy log names the Infisical project used.
	if !strings.Contains(strings.Join(rep.logs, "\n"), "used Infisical project my-bot (proj-id)") {
		t.Fatalf("project not logged: %v", rep.logs)
	}

	// State records the release.
	s, _ := loadState(filepath.Join(e.DataDir, "state", "Acme-My-Bot.json"))
	if s.Current == nil || s.Current.Sha != sha1 || s.Previous != nil {
		t.Fatalf("state %+v", s)
	}
}

func containsPrefix(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func TestBuildFailureDoesNotTouchRunningVersion(t *testing.T) {
	fr := &fakeRunner{failOn: map[string]error{"docker build": errors.New("exit status 1")}}
	e := newExec(t, fr, nil)
	rep := newReporter()
	out := e.Execute(context.Background(), job(sha1), rep)
	if out.Status != api.JobFailed || out.Err == nil {
		t.Fatalf("outcome %+v", out)
	}
	for _, l := range fr.lines() {
		if strings.HasPrefix(l, "docker compose") {
			t.Fatalf("compose ran after a build failure: %s", l)
		}
	}
	if strings.Contains(strings.Join(rep.events, " "), "rollback") {
		t.Fatal("rollback should not run before up")
	}
}

func TestEnvWithoutInfisicalIdentityFails(t *testing.T) {
	fr := &fakeRunner{}
	e := newExec(t, fr, nil)
	e.Infisical = nil
	out := e.Execute(context.Background(), job(sha1), newReporter())
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "hl agent infisical login") {
		t.Fatalf("outcome %+v", out)
	}
}

func TestNoEnvSkipsEnvStep(t *testing.T) {
	fr := &fakeRunner{}
	e := newExec(t, fr, nil)
	j := job(sha1)
	j.Config.Env = nil
	rep := newReporter()
	if out := e.Execute(context.Background(), j, rep); out.Status != api.JobSucceeded {
		t.Fatalf("outcome %+v", out)
	}
	if !strings.Contains(strings.Join(rep.events, " "), "env:skipped") {
		t.Fatalf("events %v", rep.events)
	}
}

func TestHealthFailureRollsBackToPreviousRelease(t *testing.T) {
	fr := &fakeRunner{}
	e := newExec(t, fr, nil)
	// First deploy succeeds.
	if out := e.Execute(context.Background(), job(sha1), newReporter()); out.Status != api.JobSucceeded {
		t.Fatalf("first deploy %+v", out)
	}
	// Second deploy fails its health check.
	fr.cmds = nil
	e.Health = func(c *Checker) {
		c.Sleep = func(context.Context, time.Duration) error { return nil }
		c.Get = func(context.Context, string) (int, error) { return 503, nil }
		c.HTTPWindow = time.Nanosecond
	}
	rep := newReporter()
	out := e.Execute(context.Background(), job(sha2), rep)
	if out.Status != api.JobRolledBack {
		t.Fatalf("outcome %+v", out)
	}
	if !strings.Contains(out.Err.Error(), "rolled back to 1111111") || !strings.Contains(out.Err.Error(), "HTTP 503") {
		t.Fatalf("err = %v", out.Err)
	}
	wantTail := []string{"health:running", "health:failed", "rollback:added", "rollback:running", "rollback:succeeded"}
	ev := rep.events[len(rep.events)-len(wantTail):]
	if strings.Join(ev, " ") != strings.Join(wantTail, " ") {
		t.Fatalf("events %v", rep.events)
	}
	prevCompose := filepath.Join(e.DataDir, "work", "Acme", "My-Bot", sha1, "compose.yml")
	last := fr.lines()[len(fr.cmds)-1]
	if last != "docker compose -p hl-acme-my-bot -f "+prevCompose+" up -d --remove-orphans" {
		t.Fatalf("rollback command %q", last)
	}
	// State still points at the good release.
	s, _ := loadState(filepath.Join(e.DataDir, "state", "Acme-My-Bot.json"))
	if s.Current.Sha != sha1 {
		t.Fatalf("state %+v", s.Current)
	}
}

func TestUpFailureRollsBack(t *testing.T) {
	fr := &fakeRunner{}
	e := newExec(t, fr, nil)
	if out := e.Execute(context.Background(), job(sha1), newReporter()); out.Status != api.JobSucceeded {
		t.Fatal(out)
	}
	fr.failOn = map[string]error{"docker compose -p hl-acme-my-bot -f " + filepath.Join(e.DataDir, "work", "Acme", "My-Bot", sha2): errors.New("port in use")}
	out := e.Execute(context.Background(), job(sha2), newReporter())
	if out.Status != api.JobRolledBack {
		t.Fatalf("outcome %+v", out)
	}
}

func TestFirstDeployFailureStopsAndFails(t *testing.T) {
	fr := &fakeRunner{}
	e := newExec(t, fr, errors.New("connection refused"))
	rep := newReporter()
	out := e.Execute(context.Background(), job(sha1), rep)
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "no previous release") {
		t.Fatalf("outcome %+v", out)
	}
	last := fr.lines()[len(fr.cmds)-1]
	if !strings.HasSuffix(last, " down") {
		t.Fatalf("expected compose down, got %q", last)
	}
}

func TestRedeploySameShaPromotesWithoutLosingPrevious(t *testing.T) {
	fr := &fakeRunner{}
	e := newExec(t, fr, nil)
	for _, s := range []string{sha1, sha2, sha2} {
		if out := e.Execute(context.Background(), job(s), newReporter()); out.Status != api.JobSucceeded {
			t.Fatal(out)
		}
	}
	st, _ := loadState(filepath.Join(e.DataDir, "state", "Acme-My-Bot.json"))
	if st.Current.Sha != sha2 || st.Previous == nil || st.Previous.Sha != sha1 {
		t.Fatalf("state %+v %+v", st.Current, st.Previous)
	}
	// Old releases beyond current and previous are pruned.
	entries, _ := os.ReadDir(filepath.Join(e.DataDir, "work", "Acme", "My-Bot"))
	if len(entries) != 2 {
		t.Fatalf("releases on disk: %d", len(entries))
	}
}

func TestRollbackFailureIsFailed(t *testing.T) {
	fr := &fakeRunner{}
	e := newExec(t, fr, nil)
	if out := e.Execute(context.Background(), job(sha1), newReporter()); out.Status != api.JobSucceeded {
		t.Fatal(out)
	}
	// Remove the previous compose file so rollback can't work.
	_ = os.Remove(filepath.Join(e.DataDir, "work", "Acme", "My-Bot", sha1, "compose.yml"))
	e.Health = func(c *Checker) {
		c.Sleep = func(context.Context, time.Duration) error { return nil }
		c.Get = func(context.Context, string) (int, error) { return 500, nil }
		c.HTTPWindow = time.Nanosecond
	}
	out := e.Execute(context.Background(), job(sha2), newReporter())
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "rollback to 1111111 failed") {
		t.Fatalf("outcome %+v", out)
	}
}

func TestInvalidJobRejected(t *testing.T) {
	e := newExec(t, &fakeRunner{}, nil)
	mod := func(f func(j *api.AgentJob)) *api.AgentJob { j := job(sha1); f(j); return j }
	for name, j := range map[string]*api.AgentJob{
		"bad repo":         mod(func(j *api.AgentJob) { j.Repo = "../etc" }),
		"bad sha":          mod(func(j *api.AgentJob) { j.Sha = "--upload-pack=evil" }),
		"native template":  mod(func(j *api.AgentJob) { j.Config.Template = api.TemplateNative }),
		"relative volume":  mod(func(j *api.AgentJob) { j.Config.Volumes = []string{"./data:/data"} }),
		"host path volume": mod(func(j *api.AgentJob) { j.Config.Volumes = []string{"/srv/media:/media:ro"} }),
		"bad port":         mod(func(j *api.AgentJob) { j.Config.Ports = []string{"3000:3000\nprivileged: true"} }),
		"bad health":       mod(func(j *api.AgentJob) { j.Config.Health = ptr("file:///etc/passwd") }),
		"bad env provider": mod(func(j *api.AgentJob) { j.Config.Env.Provider = "vault" }),
		"bad env path":     mod(func(j *api.AgentJob) { j.Config.Env.Path = "/../x" }),
		"clone url host":   mod(func(j *api.AgentJob) { j.CloneUrl = "http://github.com/Acme/My-Bot.git" }),
		"clone url repo":   mod(func(j *api.AgentJob) { j.CloneUrl = "https://evil.example/other/repo.git" }),
		"clone url creds":  mod(func(j *api.AgentJob) { j.CloneUrl = "https://u:p@github.com/Acme/My-Bot.git" }),
	} {
		fr := &fakeRunner{}
		e.Runner = fr
		if out := e.Execute(context.Background(), j, newReporter()); out.Status != api.JobFailed {
			t.Errorf("%s: outcome %+v", name, out)
		}
		if len(fr.cmds) != 0 {
			t.Errorf("%s: ran commands before rejecting: %v", name, fr.cmds)
		}
	}
}

func TestLastLine(t *testing.T) {
	var l lastLine
	if l.String() != "" {
		t.Fatalf("empty: got %q", l.String())
	}
	_, _ = l.Write([]byte("warning: one\nfatal: could not"))
	_, _ = l.Write([]byte(" read Username\n\n  \n"))
	if got := l.String(); got != "fatal: could not read Username" {
		t.Fatalf("got %q", got)
	}
	_, _ = l.Write([]byte("partial without newline"))
	if got := l.String(); got != "partial without newline" {
		t.Fatalf("got %q", got)
	}
	l = lastLine{}
	_, _ = l.Write([]byte(strings.Repeat("x", 2000)))
	if got := l.String(); len(got) != maxTailLine+3 {
		t.Fatalf("not capped: len %d", len(got))
	}
}
