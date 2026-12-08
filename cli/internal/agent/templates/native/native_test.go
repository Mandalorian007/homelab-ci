package native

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
	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
	"github.com/Mandalorian007/homelab-ci/cli/internal/infisical"
	"github.com/Mandalorian007/homelab-ci/cli/internal/mask"
)

// repoRunner fakes git: `git checkout` writes files into the checkout
// instead of fetching. Every other command (the deploy, rollback and
// health scripts) really runs.
type repoRunner struct {
	mu    sync.Mutex
	files map[string]string // path → content; *.sh files are made executable
	cmds  []string
}

func (f *repoRunner) Run(ctx context.Context, c runner.Cmd) error {
	f.mu.Lock()
	f.cmds = append(f.cmds, c.String())
	f.mu.Unlock()
	if c.Name == "git" {
		if len(c.Args) > 0 && c.Args[0] == "checkout" {
			for p, content := range f.files {
				full := filepath.Join(c.Dir, p)
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					return err
				}
				mode := os.FileMode(0o644)
				if strings.HasSuffix(p, ".sh") {
					mode = 0o755
				}
				if err := os.WriteFile(full, []byte(content), mode); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return runner.Exec{}.Run(ctx, c)
}

func (f *repoRunner) ran(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.cmds {
		if strings.Contains(c, prefix) {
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

type fakeSecrets struct {
	vals  map[string]string
	calls int
}

func (f *fakeSecrets) Fetch(_ context.Context, _ infisical.Credentials, repo string, _ infisical.Ref) (map[string]string, infisical.Project, error) {
	f.calls++
	if repo != "acme/host-tool" {
		return nil, infisical.Project{}, fmt.Errorf("unexpected repo %q", repo)
	}
	return f.vals, infisical.Project{ID: "proj-id", Name: "host-tool"}, nil
}

const (
	sha1 = "1111111111111111111111111111111111111111"
	sha2 = "2222222222222222222222222222222222222222"
)

func ptr[T any](v T) *T { return &v }

type setup struct {
	ex      *Executor
	rr      *repoRunner
	secrets *fakeSecrets
	allow   []string
	marker  string // a file scripts may touch, outside the checkout
}

func newSetup(t *testing.T, files map[string]string) *setup {
	t.Helper()
	s := &setup{
		rr:      &repoRunner{files: files},
		secrets: &fakeSecrets{vals: map[string]string{"API_TOKEN": "super-secret-value", "PATH": "/evil", "HOMELAB_SHA": "nope"}},
		allow:   []string{"acme/host-tool"},
		marker:  filepath.Join(t.TempDir(), "marker"),
	}
	s.ex = &Executor{
		Runner:         s.rr,
		Secrets:        s.secrets,
		Infisical:      &infisical.Credentials{SiteURL: "https://infisical.example.com", ClientID: "c", ClientSecret: "s", ProjectID: "p"},
		DataDir:        t.TempDir(),
		Settings:       func() (*config.NativeConfig, error) { return &config.NativeConfig{Allow: s.allow}, nil },
		LoginPath:      func(context.Context) (string, error) { return os.Getenv("PATH"), nil },
		HealthWindow:   300 * time.Millisecond,
		HealthInterval: 50 * time.Millisecond,
		HealthAttempt:  time.Second,
	}
	return s
}

func job(id int, sha string, cfg api.HomelabConfig) *api.AgentJob {
	return &api.AgentJob{
		Id: id, Repo: "acme/host-tool", Sha: sha, Ref: "refs/heads/main", Trigger: "push",
		CloneToken: "ghs_jobtoken123", CloneUrl: "https://github.com/acme/host-tool.git",
		CloneTokenExpiresAt: time.Now().Add(time.Hour),
		Config:              cfg,
	}
}

func nativeCfg() api.HomelabConfig {
	return api.HomelabConfig{
		Template: api.TemplateNative, Target: "mini",
		Env: &api.EnvSource{Provider: api.EnvProviderInfisical, Path: "/host-tool", Environment: "prod"},
	}
}

func TestRefusesRepoNotOnAllowlist(t *testing.T) {
	s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\necho ran > \"$MARKER\"\n"})
	s.allow = []string{"acme/other", "someone/*", "not-valid"}
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, nativeCfg()), rep)
	if out.Status != api.JobFailed || !errors.Is(out.Err, ErrNotAllowed) {
		t.Fatalf("outcome %+v", out)
	}
	if len(s.rr.cmds) != 0 || s.secrets.calls != 0 || rep.evs() != "" {
		t.Fatalf("something ran: cmds=%v secrets=%d events=%q", s.rr.cmds, s.secrets.calls, rep.evs())
	}
	if !strings.Contains(out.Err.Error(), "hl agent native allow acme/host-tool") {
		t.Fatalf("no hint: %v", out.Err)
	}
}

func TestAllowlistMatching(t *testing.T) {
	cases := []struct {
		allow []string
		repo  string
		want  bool
	}{
		{[]string{"acme/host-tool"}, "acme/host-tool", true},
		{[]string{"ACME/Host-Tool"}, "acme/host-tool", true},
		{[]string{"acme/*"}, "acme/anything", true},
		{[]string{"*/*"}, "acme/host-tool", false},
		{[]string{"*"}, "acme/host-tool", false},
		{[]string{"acme/host"}, "acme/host-tool", false},
		{nil, "acme/host-tool", false},
	}
	for _, c := range cases {
		if got := config.NativeAllowed(c.allow, c.repo); got != c.want {
			t.Errorf("NativeAllowed(%v, %q) = %v", c.allow, c.repo, got)
		}
	}
}

const deployOK = `#!/bin/sh
set -e
echo "deploying $HOMELAB_REPO@$HOMELAB_SHA prev=$HOMELAB_PREVIOUS_SHA id=$HOMELAB_DEPLOY_ID arg=$1"
echo "token is $API_TOKEN"
[ "$(pwd -P)" = "$(cd "$HOMELAB_DEPLOY_DIR" && pwd -P)" ] || { echo "wrong cwd" >&2; exit 3; }
[ "$PATH" != "/evil" ] || exit 4
echo "v-$(echo $HOMELAB_SHA | cut -c1-7)"
`

func TestSuccessRunsScriptWithEnvAndMasks(t *testing.T) {
	s := newSetup(t, map[string]string{"scripts/release.sh": deployOK})
	cfg := nativeCfg()
	cfg.Deploy = ptr("scripts/release.sh deploy")
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, cfg), rep)
	if out.Status != api.JobSucceeded {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
	log := rep.log()
	if strings.Contains(log, "super-secret-value") || !strings.Contains(log, "token is ••••••") {
		t.Fatalf("secret not masked:\n%s", log)
	}
	if !strings.Contains(log, "deploying acme/host-tool@"+sha1+" prev= id=1 arg=deploy") {
		t.Fatalf("env not passed:\n%s", log)
	}
	if !strings.Contains(log, "deployed version: v-1111111") {
		t.Fatalf("version not recorded:\n%s", log)
	}
	if !strings.Contains(log, `skipped secret "PATH"`) || !strings.Contains(log, `skipped secret "HOMELAB_SHA"`) {
		t.Fatalf("reserved secrets not skipped:\n%s", log)
	}
	if got, want := rep.evs(), "clone:running clone:succeeded env:running env:succeeded deploy:running deploy:succeeded"; got != want {
		t.Fatalf("events %q, want %q", got, want)
	}

	// The second deploy sees the first as previous.
	rep = newReporter()
	out = s.ex.Execute(context.Background(), job(2, sha2, cfg), rep)
	if out.Status != api.JobSucceeded || !strings.Contains(rep.log(), "prev="+sha1+" id=2") {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
	st, err := loadState(filepath.Join(s.ex.DataDir, "state", "native-acme-host-tool.json"))
	if err != nil || st.Current.Sha != sha2 || st.Previous.Sha != sha1 || st.Current.Version != "v-2222222" {
		t.Fatalf("state %+v %v", st, err)
	}
}

func TestNoEnvSkipsInfisical(t *testing.T) {
	s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\necho ok\n"})
	s.ex.Infisical = nil
	cfg := nativeCfg()
	cfg.Env = nil
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, cfg), rep)
	if out.Status != api.JobSucceeded || s.secrets.calls != 0 || !strings.Contains(rep.evs(), "env:skipped") {
		t.Fatalf("outcome %+v calls=%d events=%q\n%s", out, s.secrets.calls, rep.evs(), rep.log())
	}
}

func TestDeployFailureRunsRollback(t *testing.T) {
	s := newSetup(t, map[string]string{
		"scripts/release.sh": "#!/bin/sh\nif [ \"$1\" = rollback ]; then echo \"rolled back to $HOMELAB_PREVIOUS_SHA\" > \"" + "$MARKER_FILE" + "\"; exit 0; fi\necho boom >&2\nexit 7\n",
	})
	s.secrets.vals = map[string]string{"MARKER_FILE": s.marker}
	cfg := nativeCfg()
	cfg.Deploy = ptr("scripts/release.sh")
	cfg.Rollback = ptr("scripts/release.sh rollback")
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, cfg), rep)
	if out.Status != api.JobRolledBack {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
	if !strings.Contains(out.Err.Error(), "boom") {
		t.Fatalf("error lacks stderr tail: %v", out.Err)
	}
	if _, err := os.Stat(s.marker); err != nil {
		t.Fatalf("rollback did not run: %v\n%s", err, rep.log())
	}
	if !strings.Contains(rep.evs(), "deploy:failed rollback:added rollback:running rollback:succeeded") {
		t.Fatalf("events %q", rep.evs())
	}
	if st, _ := loadState(filepath.Join(s.ex.DataDir, "state", "native-acme-host-tool.json")); st.Current != nil {
		t.Fatalf("failed deploy was recorded: %+v", st.Current)
	}
}

func TestDeployFailureWithoutRollbackFails(t *testing.T) {
	s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\nexit 1\n"})
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, nativeCfg()), rep)
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "no rollback command configured") {
		t.Fatalf("outcome %+v", out)
	}
	if strings.Contains(rep.evs(), "rollback") {
		t.Fatalf("events %q", rep.evs())
	}
}

func TestRollbackFailureFails(t *testing.T) {
	s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\nexit 1\n", "undo.sh": "#!/bin/sh\nexit 2\n"})
	cfg := nativeCfg()
	cfg.Rollback = ptr("undo.sh")
	out := s.ex.Execute(context.Background(), job(1, sha1, cfg), newReporter())
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "rollback also failed") {
		t.Fatalf("outcome %+v", out)
	}
}

func TestHealthCommandFailureRollsBack(t *testing.T) {
	s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\necho ok\n", "undo.sh": "#!/bin/sh\necho undone\n"})
	cfg := nativeCfg()
	cfg.Health = ptr("test -f does-not-exist")
	cfg.Rollback = ptr("undo.sh")
	rep := newReporter()
	out := s.ex.Execute(context.Background(), job(1, sha1, cfg), rep)
	if out.Status != api.JobRolledBack || !strings.Contains(out.Err.Error(), "health check failed") {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
	if !strings.Contains(rep.evs(), "health:failed rollback:added") {
		t.Fatalf("events %q", rep.evs())
	}
}

func TestHealthCommandSuccess(t *testing.T) {
	s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\ntouch ready\n"})
	cfg := nativeCfg()
	cfg.Health = ptr("test -f ready && test -n \"$HOMELAB_SHA\"")
	rep := newReporter()
	if out := s.ex.Execute(context.Background(), job(1, sha1, cfg), rep); out.Status != api.JobSucceeded {
		t.Fatalf("outcome %+v\n%s", out, rep.log())
	}
}

func TestHealthURL(t *testing.T) {
	for _, code := range []int{200, 503} {
		s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\necho ok\n"})
		var got string
		s.ex.HTTPGet = func(_ context.Context, u string) (int, error) { got = u; return code, nil }
		cfg := nativeCfg()
		cfg.Health = ptr("http://localhost:8080/health")
		out := s.ex.Execute(context.Background(), job(1, sha1, cfg), newReporter())
		want := api.JobSucceeded
		if code != 200 {
			want = api.JobFailed
		}
		if out.Status != want || got != "http://localhost:8080/health" {
			t.Fatalf("code %d: outcome %+v url %q", code, out, got)
		}
	}
}

func TestDeployTimeout(t *testing.T) {
	s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\nsleep 30\n"})
	s.ex.DeployTimeout = 200 * time.Millisecond
	start := time.Now()
	out := s.ex.Execute(context.Background(), job(1, sha1, nativeCfg()), newReporter())
	if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), "timed out") {
		t.Fatalf("outcome %+v", out)
	}
	if time.Since(start) > 15*time.Second {
		t.Fatalf("timeout took %s", time.Since(start))
	}
}

func TestScriptChecks(t *testing.T) {
	cases := map[string]map[string]string{
		"not executable":        {"deploy.txt": "echo hi"},
		"is not in the repo":    {},
		"points outside":        {},
		"is not a regular file": {"dir.sh/x": "x"},
	}
	deploys := map[string]string{
		"not executable": "deploy.txt", "is not in the repo": "missing.sh",
		"points outside": "link.sh", "is not a regular file": "dir.sh",
	}
	for want, files := range cases {
		s := newSetup(t, files)
		cfg := nativeCfg()
		cfg.Env = nil
		cfg.Deploy = ptr(deploys[want])
		if want == "points outside" {
			outside := filepath.Join(t.TempDir(), "evil.sh")
			_ = os.WriteFile(outside, []byte("#!/bin/sh\n"), 0o755)
			// The fake git writes regular files only, so make the link after checkout.
			s.rr.files = map[string]string{}
			orig := s.ex.Runner
			s.ex.Runner = runnerFunc(func(ctx context.Context, c runner.Cmd) error {
				err := orig.Run(ctx, c)
				if c.Name == "git" && c.Args[0] == "checkout" {
					_ = os.Symlink(outside, filepath.Join(c.Dir, "link.sh"))
				}
				return err
			})
		}
		out := s.ex.Execute(context.Background(), job(1, sha1, cfg), newReporter())
		if out.Status != api.JobFailed || !strings.Contains(out.Err.Error(), want) {
			t.Errorf("%s: outcome %+v", want, out)
		}
	}
}

type runnerFunc func(context.Context, runner.Cmd) error

func (f runnerFunc) Run(ctx context.Context, c runner.Cmd) error { return f(ctx, c) }

func TestPruneKeepsRecentAndCurrent(t *testing.T) {
	s := newSetup(t, map[string]string{"deploy.sh": "#!/bin/sh\necho ok\n"})
	s.ex.Keep = 2
	cfg := nativeCfg()
	cfg.Env = nil
	for id := 1; id <= 4; id++ {
		if out := s.ex.Execute(context.Background(), job(id, fmt.Sprintf("%040d", id), cfg), newReporter()); out.Status != api.JobSucceeded {
			t.Fatalf("deploy %d: %+v", id, out)
		}
	}
	svc := filepath.Join(s.ex.DataDir, "native", "acme", "host-tool")
	other := filepath.Join(svc, "not-a-checkout")
	_ = os.MkdirAll(other, 0o700)
	if out := s.ex.Execute(context.Background(), job(5, fmt.Sprintf("%040d", 5), cfg), newReporter()); out.Status != api.JobSucceeded {
		t.Fatal(out)
	}
	entries, _ := os.ReadDir(svc)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	got := strings.Join(names, ",")
	// Newest 2 (5, 4) are kept; 4 is also previous. Older ones are gone;
	// the unrelated directory is left alone.
	want := "4-000000000000,5-000000000000,not-a-checkout"
	if got != want {
		t.Fatalf("dirs %q, want %q", got, want)
	}
}

func TestRejectsBadConfig(t *testing.T) {
	for _, d := range []string{"../evil.sh", "/bin/sh", "-x", "deploy.sh $(id)", "a/../b.sh"} {
		s := newSetup(t, nil)
		cfg := nativeCfg()
		cfg.Deploy = ptr(d)
		out := s.ex.Execute(context.Background(), job(1, sha1, cfg), newReporter())
		if out.Status != api.JobFailed || len(s.rr.cmds) != 0 {
			t.Errorf("deploy %q: outcome %+v cmds %v", d, out, s.rr.cmds)
		}
	}
}
