package compose

import (
	"context"
	"encoding/json"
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
	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
	"github.com/Mandalorian007/homelab-ci/cli/internal/infisical"
	"github.com/Mandalorian007/homelab-ci/cli/internal/mask"
)

const waitHelp = "Usage:  docker compose up [OPTIONS] [SERVICE...]\n      --wait                       Wait for services to be running|healthy.\n      --wait-timeout int           Maximum duration to wait\n"

// fakeDocker fakes git and docker. `git checkout` writes files into the
// checkout, `git ls-files` lists them, `docker compose config` prints the
// binds as compose would resolve them, and `up` records where it ran.
type fakeDocker struct {
	mu       sync.Mutex
	files    map[string]string // repo files, all tracked
	binds    []string          // "source:target", relative sources resolve from the project directory
	help     string
	upFail   func(projectDir string) error
	health   error
	cmds     []string
	ups      []string // project directories `up` ran in
	upArgs   [][]string
	envSeen  map[string]string // .env content seen by each `up`, by project directory
	healthEn []string
}

func (f *fakeDocker) Run(_ context.Context, c runner.Cmd) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cmds = append(f.cmds, c.String())
	switch {
	case c.Name == "git" && c.Args[0] == "checkout":
		for p, content := range f.files {
			full := filepath.Join(c.Dir, p)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				return err
			}
		}
	case c.Name == "git" && c.Args[0] == "ls-files":
		for p := range f.files {
			fmt.Fprintf(c.Stdout, "%s\x00", p)
		}
	case c.Name == "git":
	case c.Name == "docker" && len(c.Args) == 3 && c.Args[1] == "up" && c.Args[2] == "--help":
		io.WriteString(c.Stdout, f.help)
	case c.Name == "docker" && contains(c.Args, "config"):
		dir := argAfter(c.Args, "--project-directory")
		var vols []map[string]string
		for _, b := range f.binds {
			src, target, _ := strings.Cut(b, ":")
			typ := "volume"
			if strings.HasPrefix(src, "./") || strings.HasPrefix(src, "/") {
				typ = "bind"
				if !filepath.IsAbs(src) {
					src = filepath.Join(dir, src)
				}
			}
			vols = append(vols, map[string]string{"type": typ, "source": src, "target": target})
		}
		env, _ := os.ReadFile(filepath.Join(dir, ".env"))
		out := map[string]any{"services": map[string]any{"web": map[string]any{
			"volumes": vols, "environment": map[string]string{"FROM_ENV": strings.TrimSpace(string(env))},
		}}}
		return json.NewEncoder(c.Stdout).Encode(out)
	case c.Name == "docker" && contains(c.Args, "up"):
		dir := argAfter(c.Args, "--project-directory")
		f.ups = append(f.ups, dir)
		f.upArgs = append(f.upArgs, c.Args)
		env, _ := os.ReadFile(filepath.Join(dir, ".env"))
		if f.envSeen == nil {
			f.envSeen = map[string]string{}
		}
		f.envSeen[dir] = string(env)
		fmt.Fprintln(c.Stdout, "Container web Started")
		if f.upFail != nil {
			if err := f.upFail(dir); err != nil {
				fmt.Fprintln(c.Stderr, "service web is unhealthy")
				return err
			}
		}
	case c.Name == "/bin/sh":
		f.healthEn = c.Env
		return f.health
	default:
		return fmt.Errorf("unexpected command %s", c.String())
	}
	return nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func argAfter(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func (f *fakeDocker) ran(sub string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cmds {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

type fakeReporter struct {
	mu     sync.Mutex
	masker *mask.Masker
	events []string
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
func (r *fakeReporter) log() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.logs, "\n")
}
func (r *fakeReporter) evs() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.events, " ")
}

// fakeSecrets returns different values per path, and a new value on every
// call for /my-stack, so a rollback's re-fetch is visible.
type fakeSecrets struct {
	calls int
	fail  bool
}

func (f *fakeSecrets) Fetch(_ context.Context, _ infisical.Credentials, repo string, ref infisical.Ref) (map[string]string, infisical.Project, error) {
	f.calls++
	if repo != "acme/my-stack" {
		return nil, infisical.Project{}, fmt.Errorf("unexpected repo %q", repo)
	}
	if f.fail {
		return nil, infisical.Project{}, errors.New("infisical is down")
	}
	switch ref.Path {
	case "/my-stack":
		return map[string]string{"DB_PASSWORD": fmt.Sprintf("hunter2-secret-%d", f.calls)}, infisical.Project{ID: "p", Name: "my-stack"}, nil
	case "/my-stack/worker":
		return map[string]string{"WORKER_KEY": "worker-secret-value", "bad name": "x"}, infisical.Project{ID: "p", Name: "my-stack"}, nil
	}
	return nil, infisical.Project{}, fmt.Errorf("unexpected path %s", ref.Path)
}

const (
	sha1 = "1111111111111111111111111111111111111111"
	sha2 = "2222222222222222222222222222222222222222"
)

func ptr[T any](v T) *T { return &v }

type setup struct {
	ex      *Executor
	fd      *fakeDocker
	secrets *fakeSecrets
	allow   []string
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	s := &setup{
		fd: &fakeDocker{
			files: map[string]string{"compose.yml": "services: {}\n", "config/app.toml": "x = 1\n"},
			help:  waitHelp,
		},
		secrets: &fakeSecrets{},
		allow:   []string{"acme/my-stack"},
	}
	s.ex = &Executor{
		Runner:         s.fd,
		Secrets:        s.secrets,
		Infisical:      &infisical.Credentials{SiteURL: "https://infisical.example.com", ClientID: "c", ClientSecret: "s", ProjectID: "p"},
		DataDir:        t.TempDir(),
		Settings:       func() (*config.HostSettings, error) { return &config.HostSettings{Allow: s.allow}, nil },
		HealthWindow:   200 * time.Millisecond,
		HealthInterval: 50 * time.Millisecond,
		HealthAttempt:  time.Second,
	}
	return s
}

func job(id int, sha string, cfg api.HomelabConfig) *api.AgentJob {
	return &api.AgentJob{
		Id: id, Repo: "acme/my-stack", Sha: sha, Ref: "refs/heads/main", Trigger: "push",
		CloneToken: "ghs_jobtoken123", CloneUrl: "https://github.com/acme/my-stack.git",
		CloneTokenExpiresAt: time.Now().Add(time.Hour),
		Config:              cfg,
	}
}

func composeCfg() api.HomelabConfig {
	return api.HomelabConfig{
		Template: api.TemplateCompose, Target: "mini",
		Env: &api.EnvSource{Provider: api.EnvProviderInfisical, Path: "/my-stack", Environment: "prod"},
	}
}

func TestRefusesRepoNotOnAllowlist(t *testing.T) {
	s := newSetup(t)
	s.allow = []string{"acme/other"}
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, composeCfg()), rep)
	if out.Status != api.JobFailed || !errors.Is(out.Err, ErrNotAllowed) {
		t.Fatalf("outcome %+v", out)
	}
	if len(s.fd.cmds) != 0 || s.secrets.calls != 0 || rep.evs() != "" {
		t.Fatalf("something ran: cmds=%v secrets=%d events=%q", s.fd.cmds, s.secrets.calls, rep.evs())
	}
	if !strings.Contains(out.Err.Error(), "hl agent allow acme/my-stack") {
		t.Fatalf("no hint: %v", out.Err)
	}
}

func TestDeploySucceeds(t *testing.T) {
	s := newSetup(t)
	s.fd.files["deploy/compose.yml"] = "services: {}\n"
	s.fd.binds = []string{"/srv/my-stack/data:/data", "dbdata:/var/lib/postgresql", "./.env:/app/.env", "./../config/app.toml:/app.toml"}
	cfg := composeCfg()
	cfg.File = ptr("deploy/compose.yml")
	cfg.EnvFiles = map[string]api.EnvSource{"worker/secrets.env": {Provider: api.EnvProviderInfisical, Path: "/my-stack/worker", Environment: "prod"}}
	cfg.Health = ptr("docker compose ps")
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(7, sha1, cfg), rep)
	if out.Status != api.JobSucceeded {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
	if got := rep.evs(); got != "clone:running clone:succeeded env:running env:succeeded config:running config:succeeded up:running up:succeeded health:running health:succeeded" {
		t.Fatalf("events %q", got)
	}

	checkout := filepath.Join(s.ex.DataDir, "compose", "acme", "my-stack", "7-111111111111")
	for rel, want := range map[string]string{
		"deploy/.env":        "DB_PASSWORD='hunter2-secret-1'",
		"worker/secrets.env": "WORKER_KEY='worker-secret-value'",
	} {
		full := filepath.Join(checkout, rel)
		b, err := os.ReadFile(full)
		if err != nil || !strings.Contains(string(b), want) {
			t.Fatalf("%s = %q, %v", rel, b, err)
		}
		if fi, _ := os.Stat(full); fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", rel, fi.Mode())
		}
	}
	log := rep.log()
	for _, secret := range []string{"hunter2-secret-1", "worker-secret-value", "ghs_jobtoken123"} {
		if strings.Contains(log, secret) {
			t.Fatalf("log leaks %q:\n%s", secret, log)
		}
	}
	if !strings.Contains(log, `skipped secret "bad name"`) {
		t.Fatalf("no warning for the bad name:\n%s", log)
	}

	projectDir := filepath.Join(checkout, "deploy")
	if len(s.fd.ups) != 1 || s.fd.ups[0] != projectDir {
		t.Fatalf("ups %v", s.fd.ups)
	}
	args := strings.Join(s.fd.upArgs[0], " ")
	want := "compose -p my-stack -f " + filepath.Join(projectDir, "compose.yml") + " --project-directory " + projectDir + " up -d --build --remove-orphans --wait --wait-timeout 300"
	if args != want {
		t.Fatalf("up args\n got %s\nwant %s", args, want)
	}
	if !contains(s.fd.healthEn, "COMPOSE_PROJECT_NAME=my-stack") || strings.Contains(strings.Join(s.fd.healthEn, " "), "hunter2") {
		t.Fatalf("health env %v", s.fd.healthEn)
	}

	st, err := loadState(filepath.Join(s.ex.DataDir, "state", "compose-acme-my-stack.json"))
	if err != nil || st.Current == nil || st.Current.Dir != checkout || st.Current.File != "deploy/compose.yml" || st.Current.Project != "my-stack" || st.Current.EnvFiles["worker/secrets.env"].Path != "/my-stack/worker" {
		t.Fatalf("state %+v %v", st, err)
	}
	b, _ := os.ReadFile(filepath.Join(s.ex.DataDir, "state", "compose-acme-my-stack.json"))
	if strings.Contains(string(b), "hunter2") {
		t.Fatal("state holds a secret")
	}
}

func TestDefaultFileAndProject(t *testing.T) {
	s := newSetup(t)
	s.fd.files = map[string]string{"docker-compose.yaml": "services: {}\n"}
	cfg := api.HomelabConfig{Template: api.TemplateCompose, Target: "mini"}
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, cfg), rep)
	if out.Status != api.JobSucceeded {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
	if !strings.Contains(rep.evs(), "env:skipped") || s.secrets.calls != 0 {
		t.Fatalf("env ran: %s", rep.evs())
	}
	if !strings.Contains(strings.Join(s.fd.upArgs[0], " "), "-p my-stack -f "+filepath.Join(s.fd.ups[0], "docker-compose.yaml")) {
		t.Fatalf("up args %v", s.fd.upArgs[0])
	}
	if DefaultProject("My.Stack") != "my-stack" || DefaultProject("_api_service") != "api_service" {
		t.Fatal("DefaultProject")
	}

	s.fd.files = map[string]string{"README.md": "hi\n"}
	out = s.ex.Execute(context.Background(), job(2, sha2, cfg), newReporter())
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "no Compose file") {
		t.Fatalf("outcome %+v", out)
	}
}

func TestRejectsBindMountInsideCheckout(t *testing.T) {
	for _, bind := range []string{"./data:/data", "./config:/config", "./:/src", "./compose-new.yml:/x"} {
		t.Run(bind, func(t *testing.T) {
			s := newSetup(t)
			s.fd.binds = []string{"/srv/ok:/ok", bind}
			rep := newReporter()
			out := s.ex.Execute(context.Background(), job(1, sha1, composeCfg()), rep)
			if out.Status != api.JobFailed || !errors.Is(out.Err, ErrCheckoutMount) {
				t.Fatalf("outcome %+v\n%s", out, rep.log())
			}
			msg := out.Err.Error()
			for _, hint := range []string{"service web mounts", "absolute host path", "environment variable", "named volume"} {
				if !strings.Contains(msg, hint) {
					t.Fatalf("error lacks %q: %s", hint, msg)
				}
			}
			if s.fd.ran(" up -d") {
				t.Fatal("up ran after the mount check failed")
			}
			if strings.Contains(rep.log(), "hunter2") {
				t.Fatal("config output leaked")
			}
		})
	}
}

func TestAllowsTrackedFileAndEnvFileMounts(t *testing.T) {
	s := newSetup(t)
	s.fd.binds = []string{"./config/app.toml:/etc/app.toml:ro", "./.env:/app/.env", "/var/run/docker.sock:/var/run/docker.sock"}
	rep := newReporter()
	if out := s.ex.Execute(context.Background(), job(1, sha1, composeCfg()), rep); out.Status != api.JobSucceeded {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
}

func TestRefusesToOverwriteCommittedEnvFile(t *testing.T) {
	s := newSetup(t)
	s.fd.files[".env"] = "DEFAULTS=1\n"
	out := s.ex.Execute(context.Background(), job(1, sha1, composeCfg()), newReporter())
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "already has .env") {
		t.Fatalf("outcome %+v", out)
	}

	s = newSetup(t)
	cfg := composeCfg()
	cfg.Env = nil
	cfg.EnvFiles = map[string]api.EnvSource{"config/app.toml/x.env": {Provider: api.EnvProviderInfisical, Path: "/my-stack", Environment: "prod"}}
	out = s.ex.Execute(context.Background(), job(1, sha1, cfg), newReporter())
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "not a directory") {
		t.Fatalf("outcome %+v", out)
	}
}

func TestRollbackOnUpFailure(t *testing.T) {
	s := newSetup(t)
	if out := s.ex.Execute(context.Background(), job(1, sha1, composeCfg()), newReporter()); out.Status != api.JobSucceeded {
		t.Fatalf("first deploy: %+v", out)
	}
	first := s.fd.ups[0]
	s.fd.upFail = func(dir string) error {
		if dir != first {
			return errors.New("exit status 1")
		}
		return nil
	}
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(2, sha2, composeCfg()), rep)
	if out.Status != api.JobRolledBack || !strings.Contains(out.Err.Error(), "rolled back to 1111111") {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
	if !strings.Contains(out.Err.Error(), "service web is unhealthy") {
		t.Fatalf("error lacks compose's reason: %v", out.Err)
	}
	if got := rep.evs(); !strings.HasSuffix(got, "up:running up:failed rollback:added rollback:running rollback:succeeded") {
		t.Fatalf("events %q", got)
	}
	if len(s.fd.ups) != 3 || s.fd.ups[2] != first {
		t.Fatalf("ups %v", s.fd.ups)
	}
	// The rollback fetched the secrets again (call 3) and wrote them back.
	if s.fd.envSeen[first] != "DB_PASSWORD='hunter2-secret-3'\n" {
		t.Fatalf("rollback .env %q", s.fd.envSeen[first])
	}
	st, _ := loadState(filepath.Join(s.ex.DataDir, "state", "compose-acme-my-stack.json"))
	if st.Current == nil || st.Current.Sha != sha1 || st.Previous != nil {
		t.Fatalf("state changed: %+v", st)
	}
}

func TestRollbackKeepsOldEnvWhenFetchFails(t *testing.T) {
	s := newSetup(t)
	s.ex.Execute(context.Background(), job(1, sha1, composeCfg()), newReporter())
	first := s.fd.ups[0]
	s.fd.upFail = func(dir string) error {
		if dir != first {
			s.secrets.fail = true
			return errors.New("exit status 1")
		}
		return nil
	}
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(2, sha2, composeCfg()), rep)
	if out.Status != api.JobRolledBack || s.fd.envSeen[first] != "DB_PASSWORD='hunter2-secret-1'\n" {
		t.Fatalf("outcome %+v env %q\n%s", out, s.fd.envSeen[first], rep.log())
	}
	if !strings.Contains(rep.log(), "using the env files from that deploy") {
		t.Fatalf("no warning:\n%s", rep.log())
	}
}

func TestHealthFailure(t *testing.T) {
	s := newSetup(t)
	cfg := composeCfg()
	cfg.Health = ptr("curl -fsS http://localhost:8080/")
	s.fd.health = errors.New("exit status 7")

	// No earlier deploy: failed, and nothing is torn down.
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, cfg), rep)
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "health check failed") || !strings.Contains(out.Err.Error(), "nothing to roll back to") {
		t.Fatalf("outcome %+v", out)
	}
	if s.fd.ran(" down") || strings.Contains(rep.evs(), "rollback") {
		t.Fatalf("rolled back or downed: %s %v", rep.evs(), s.fd.cmds)
	}

	// With an earlier deploy: rolled back to it.
	s.fd.health = nil
	if out := s.ex.Execute(context.Background(), job(2, sha1, cfg), newReporter()); out.Status != api.JobSucceeded {
		t.Fatalf("second deploy: %+v", out)
	}
	s.fd.health = errors.New("exit status 7")
	out = s.ex.Execute(context.Background(), job(3, sha2, cfg), newReporter())
	if out.Status != api.JobRolledBack {
		t.Fatalf("outcome %+v", out)
	}

	// A URL health check uses HTTPGet.
	s.ex.HTTPGet = func(context.Context, string) (int, error) { return 503, nil }
	cfg.Health = ptr("http://localhost:8080/healthz")
	out = s.ex.Execute(context.Background(), job(4, sha2, cfg), newReporter())
	if out.Status != api.JobRolledBack || !strings.Contains(out.Err.Error(), "HTTP 503") {
		t.Fatalf("outcome %+v", out)
	}
}

func TestWithoutWaitSupport(t *testing.T) {
	s := newSetup(t)
	s.fd.help = "Usage:  docker compose up [OPTIONS]\n  -d, --detach   Detached mode\n"
	rep := newReporter()
	if out := s.ex.Execute(context.Background(), job(1, sha1, composeCfg()), rep); out.Status != api.JobSucceeded {
		t.Fatalf("outcome %+v", out)
	}
	if contains(s.fd.upArgs[0], "--wait") {
		t.Fatalf("used --wait: %v", s.fd.upArgs[0])
	}
	if !strings.Contains(rep.log(), "no `up --wait`") {
		t.Fatalf("no warning:\n%s", rep.log())
	}
}

func TestValidateConfig(t *testing.T) {
	bad := []func(*api.HomelabConfig){
		func(c *api.HomelabConfig) { c.Ports = []string{"80:80"} },
		func(c *api.HomelabConfig) { c.Volumes = []string{"d:/d"} },
		func(c *api.HomelabConfig) { c.Deploy = ptr("deploy.sh") },
		func(c *api.HomelabConfig) { c.Rollback = ptr("deploy.sh") },
		func(c *api.HomelabConfig) { c.File = ptr("../compose.yml") },
		func(c *api.HomelabConfig) { c.File = ptr("/etc/compose.yml") },
		func(c *api.HomelabConfig) { c.Project = ptr("My Stack") },
		func(c *api.HomelabConfig) {
			c.EnvFiles = map[string]api.EnvSource{".git/hooks/x": {Provider: api.EnvProviderInfisical, Path: "/x", Environment: "prod"}}
		},
		func(c *api.HomelabConfig) {
			c.EnvFiles = map[string]api.EnvSource{"a/../../b": {Provider: api.EnvProviderInfisical, Path: "/x", Environment: "prod"}}
		},
		func(c *api.HomelabConfig) { c.Template = api.TemplateDocker },
	}
	for i, mut := range bad {
		cfg := composeCfg()
		mut(&cfg)
		if _, err := validateConfig(cfg, "my-stack"); err == nil {
			t.Errorf("case %d: accepted %+v", i, cfg)
		}
	}
	if _, err := validateConfig(composeCfg(), "my-stack"); err != nil {
		t.Fatal(err)
	}
}

func TestPrunesOldCheckouts(t *testing.T) {
	s := newSetup(t)
	s.ex.Keep = 2
	for id := 1; id <= 4; id++ {
		if out := s.ex.Execute(context.Background(), job(id, sha1, composeCfg()), newReporter()); out.Status != api.JobSucceeded {
			t.Fatalf("deploy %d: %+v", id, out)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(s.ex.DataDir, "compose", "acme", "my-stack"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, " ") != "3-111111111111 4-111111111111" {
		t.Fatalf("kept %v", names)
	}
}
