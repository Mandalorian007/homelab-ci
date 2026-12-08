package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
)

// fakeServer is a minimal control plane for the agent endpoints.
type fakeServer struct {
	mu          sync.Mutex
	failClaims  int // respond 503 to this many claims first
	claims      int
	jobs        []api.AgentJob
	heartbeats  []api.HeartbeatRequest
	logs        []api.AgentLogLine
	updates     []api.UpdateJobRequest
	auth        []string
	unauthorize bool
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if f.unauthorize {
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"error":{"code":"unauthorized","message":"bad token"}}`)
		return
	}
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/v1/agent/heartbeat":
		var hb api.HeartbeatRequest
		_ = json.NewDecoder(r.Body).Decode(&hb)
		f.heartbeats = append(f.heartbeats, hb)
		_, _ = io.WriteString(w, `{"deviceId":"0b6f4a62-8a4e-4d6c-9a57-3f1e2d9c7b10","name":"mini","labels":["linux"],"rejectedLabels":["pi"]}`)
	case r.Method == "POST" && r.URL.Path == "/api/v1/agent/jobs/claim":
		f.claims++
		if f.failClaims > 0 {
			f.failClaims--
			w.WriteHeader(503)
			return
		}
		if len(f.jobs) == 0 {
			w.WriteHeader(204)
			return
		}
		j := f.jobs[0]
		f.jobs = f.jobs[1:]
		_ = json.NewEncoder(w).Encode(j)
	case r.Method == "POST" && r.URL.Path == "/api/v1/agent/jobs/7/logs":
		var req api.AppendLogsRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.logs = append(f.logs, req.Lines...)
		_, _ = fmt.Fprintf(w, `{"accepted":%d}`, len(req.Lines))
	case r.Method == "PATCH" && r.URL.Path == "/api/v1/agent/jobs/7":
		var req api.UpdateJobRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.updates = append(f.updates, req)
		_, _ = io.WriteString(w, `{"status":"running"}`)
	default:
		http.Error(w, "not found: "+r.Method+" "+r.URL.Path, 404)
	}
}

func (f *fakeServer) finished() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.updates {
		if u.Status != nil && *u.Status != api.JobRunning {
			return true
		}
	}
	return false
}

// fakeExec prints a secret through every reporting path, then fails or succeeds.
type fakeExec struct{ fail bool }

func (fakeExec) Steps(*api.AgentJob) []string { return []string{"one", "two"} }
func (e fakeExec) Execute(_ context.Context, job *api.AgentJob, rep Reporter) Outcome {
	rep.Mask("hunter2-secret")
	_ = rep.Step("one", func() error {
		w := rep.Output(api.StreamStdout)
		fmt.Fprintf(w, "using token %s and secret hunter2-", job.CloneToken)
		fmt.Fprint(w, "secret split across writes\n")
		w.Close()
		return nil
	})
	if e.fail {
		_ = rep.Step("two", func() error { return errors.New("boom with hunter2-secret") })
		return Outcome{Status: api.JobFailed, Err: errors.New("deploy failed: hunter2-secret")}
	}
	_ = rep.Step("two", func() error { rep.Logf("all good"); return nil })
	return Outcome{Status: api.JobSucceeded}
}

func newTestAgent(srvURL string, exec Executor) *Agent {
	return &Agent{
		API:               api.New(srvURL, "hlagent_test", "hl-test"),
		Executors:         map[api.Template]Executor{api.TemplateDocker: exec},
		Name:              "mini",
		Version:           "test",
		Platform:          "linux/amd64",
		Labels:            []string{"linux"},
		HeartbeatInterval: 20 * time.Millisecond,
		ClaimInterval:     10 * time.Millisecond,
		LogFlushInterval:  10 * time.Millisecond,
		MinBackoff:        5 * time.Millisecond,
		MaxBackoff:        20 * time.Millisecond,
	}
}

func runUntil(t *testing.T, ag *Agent, done func() bool) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- ag.Run(ctx, context.Background()) }()
	deadline := time.After(5 * time.Second)
	for !done() {
		select {
		case err := <-errc:
			cancel()
			return err
		case <-deadline:
			cancel()
			t.Fatal("timed out")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-errc:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("agent did not stop")
		return nil
	}
}

func (f *fakeServer) heartbeatCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.heartbeats)
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func testJob() api.AgentJob {
	return api.AgentJob{Id: 7, Repo: "acme/bot", Sha: "abcdef0123456789", Ref: "refs/heads/main",
		Trigger: "push", CloneToken: "ghs_clonetoken", CloneUrl: "https://example.test/acme/bot.git",
		CloneTokenExpiresAt: time.Now().Add(time.Hour),
		Config: api.HomelabConfig{Template: api.TemplateDocker, Target: "mini"}}
}

func TestAgentEndToEnd(t *testing.T) {
	fs := &fakeServer{failClaims: 2, jobs: []api.AgentJob{testJob()}}
	srv := httptest.NewServer(fs)
	defer srv.Close()

	var logBuf syncBuffer
	ag := newTestAgent(srv.URL, fakeExec{})
	ag.Log = slog.New(slog.NewTextHandler(&logBuf, nil))
	if err := runUntil(t, ag, func() bool { return fs.finished() && fs.heartbeatCount() >= 2 }); err != nil {
		t.Fatal(err)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()

	// rejectedLabels is warned about once, not on every heartbeat.
	if n := strings.Count(logBuf.String(), "rejectedLabels=[pi]"); n != 1 {
		t.Fatalf("rejectedLabels warnings = %d, log:\n%s", n, logBuf.String())
	}
	if fs.claims < 3 {
		t.Fatalf("claims = %d, want retries after 503s", fs.claims)
	}
	if len(fs.heartbeats) == 0 || *fs.heartbeats[0].Platform != "linux/amd64" || *fs.heartbeats[0].Version != "test" ||
		len(fs.heartbeats[0].Labels) != 1 {
		t.Fatalf("heartbeats %+v", fs.heartbeats)
	}
	for _, a := range fs.auth {
		if a != "Bearer hlagent_test" {
			t.Fatalf("auth header %q", a)
		}
	}

	// Logs: masked, and the line split across writes arrives whole.
	var all []string
	for _, l := range fs.logs {
		all = append(all, string(l.Stream)+": "+l.Line)
	}
	joined := strings.Join(all, "\n")
	if strings.Contains(joined, "hunter2") || strings.Contains(joined, "ghs_clonetoken") {
		t.Fatalf("secret leaked into logs:\n%s", joined)
	}
	if !strings.Contains(joined, "stdout: using token •••••• and secret •••••• split across writes") {
		t.Fatalf("logs:\n%s", joined)
	}
	if !strings.Contains(joined, "system: deploy #7 succeeded") {
		t.Fatalf("logs:\n%s", joined)
	}

	// PATCHes: first running with both steps pending, last succeeded with steps done.
	first, last := fs.updates[0], fs.updates[len(fs.updates)-1]
	if first.Status == nil || *first.Status != api.JobRunning || len(first.Steps) != 2 || first.Steps[0].Status != api.StepPending {
		t.Fatalf("first update %+v", first)
	}
	if last.Status == nil || *last.Status != api.JobSucceeded || last.Error != nil {
		t.Fatalf("last update %+v", last)
	}
	for _, s := range last.Steps {
		if s.Status != api.StepSucceeded || s.StartedAt == nil || s.FinishedAt == nil {
			t.Fatalf("final step %+v", s)
		}
	}
	// Step transitions were reported as they happened.
	sawOneRunning := false
	for _, u := range fs.updates {
		if len(u.Steps) == 2 && u.Steps[0].Status == api.StepRunning {
			sawOneRunning = true
		}
	}
	if !sawOneRunning {
		t.Fatal("no PATCH with step one running")
	}
}

func TestAgentFailedJobMasksError(t *testing.T) {
	fs := &fakeServer{jobs: []api.AgentJob{testJob()}}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	if err := runUntil(t, newTestAgent(srv.URL, fakeExec{fail: true}), fs.finished); err != nil {
		t.Fatal(err)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	last := fs.updates[len(fs.updates)-1]
	if *last.Status != api.JobFailed || last.Error == nil || *last.Error != "deploy failed: ••••••" {
		t.Fatalf("last update %+v err=%v", last, last.Error)
	}
	if last.Steps[1].Status != api.StepFailed {
		t.Fatalf("steps %+v", last.Steps)
	}
}

func TestAgentUnknownTemplateFails(t *testing.T) {
	j := testJob()
	j.Config.Template = "static"
	fs := &fakeServer{jobs: []api.AgentJob{j}}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	if err := runUntil(t, newTestAgent(srv.URL, fakeExec{}), fs.finished); err != nil {
		t.Fatal(err)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	last := fs.updates[len(fs.updates)-1]
	if *last.Status != api.JobFailed || !strings.Contains(*last.Error, `unknown template "static"`) {
		t.Fatalf("last update %+v", last)
	}
}

func TestAgentStopsOnUnauthorized(t *testing.T) {
	fs := &fakeServer{unauthorize: true}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	err := runUntil(t, newTestAgent(srv.URL, fakeExec{}), func() bool { return false })
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v", err)
	}
}

func TestNextBackoff(t *testing.T) {
	var got []time.Duration
	b := time.Duration(0)
	for i := 0; i < 8; i++ {
		b = nextBackoff(b, time.Second, 60*time.Second)
		got = append(got, b)
	}
	want := []time.Duration{1, 2, 4, 8, 16, 32, 60, 60}
	for i := range want {
		if got[i] != want[i]*time.Second {
			t.Fatalf("backoff %v", got)
		}
	}
}
