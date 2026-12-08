package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
)

// setup isolates config and points hl at srv.
func setup(t *testing.T, srv *httptest.Server, token string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	t.Setenv("HL_SERVER", "")
	if srv != nil {
		t.Setenv("HL_SERVER", srv.URL)
	}
	if token != "" {
		if err := (&config.Config{Token: token}).Save(); err != nil {
			t.Fatal(err)
		}
	}
}

func run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Main(args, &out, &errb)
	return code, out.String(), errb.String()
}

func servicesServer(t *testing.T) *httptest.Server {
	finished := time.Now().Add(-2 * time.Hour)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sess_ok" {
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"error":{"code":"unauthorized","message":"session expired"}}`)
			return
		}
		if r.URL.Path != "/api/v1/services" {
			http.NotFound(w, r)
			return
		}
		at := finished.Format(time.RFC3339)
		deploy := func(id int, sha, status, extra string) string {
			return fmt.Sprintf(`{"id":%d,"repo":"acme/x","sha":%q,"shortSha":%q,"ref":"refs/heads/main",
			  "commitMessage":"fix\nbody","commitAuthor":null,"trigger":"push","triggeredBy":null,"template":"docker",
			  "target":"mini","device":{"id":"0b6f4a62-8a4e-4d6c-9a57-3f1e2d9c7b10","name":"mini"},"status":%q,"steps":[],
			  "previousSha":null,"error":null,"createdAt":%q,"startedAt":null,"finishedAt":null,"durationMs":null%s}`,
				id, sha, sha[:7], status, at, extra)
		}
		svc := func(name, state, latest, current string) string {
			return fmt.Sprintf(`{"id":1,"fullName":%q,"owner":"acme","name":"x","installationId":99,"private":false,
			  "defaultBranch":"main","template":"docker","target":"mini","config":{"template":"docker","target":"mini"},
			  "state":%q,"latestDeploy":%s,"currentDeploy":%s,"canDeploy":true}`, name, state, latest, current)
		}
		ok := deploy(42, "a1b2c3d4e5f6", "succeeded", "")
		_, _ = io.WriteString(w, "["+strings.Join([]string{
			svc("acme/my-bot", "healthy", ok, ok),
			svc("acme/api-service", "rolled_back",
				deploy(43, "ffffffffffff", "rolled_back", `,"error":"health check failed"`),
				deploy(41, "eeeeeeeeeeee", "succeeded", "")),
			svc("acme/new-thing", "never_deployed", "null", "null"),
		}, ",")+"]")
	}))
}

func TestStatusJSON(t *testing.T) {
	srv := servicesServer(t)
	defer srv.Close()
	setup(t, srv, "sess_ok")

	code, out, errOut := run("status", "--json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, errOut)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if len(rows) != 3 {
		t.Fatalf("rows %v", rows)
	}
	if rows[0]["service"] != "acme/my-bot" || rows[0]["state"] != "healthy" || rows[0]["version"] != "a1b2c3d4e5f6" {
		t.Fatalf("row 0 %v", rows[0])
	}
	if rows[1]["state"] != "rolled_back" || rows[1]["version"] != "eeeeeeeeeeee" || rows[1]["sha"] != "ffffffffffff" {
		t.Fatalf("row 1 %v", rows[1])
	}
	if rows[2]["state"] != "never_deployed" || rows[2]["template"] != "docker" {
		t.Fatalf("row 2 %v", rows[2])
	}
}

func TestStatusHumanTable(t *testing.T) {
	srv := servicesServer(t)
	defer srv.Close()
	setup(t, srv, "sess_ok")
	code, out, _ := run("status")
	if code != 0 {
		t.Fatal(code)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "SERVICE") {
		t.Fatalf("table:\n%s", out)
	}
	// Columns are aligned: "STATE" starts at the same offset on every line.
	col := strings.Index(lines[0], "STATE")
	if col < 0 || strings.Index(lines[1], "healthy") != col || strings.Index(lines[2], "rolled back") != col ||
		strings.Index(lines[3], "never deployed") != col {
		t.Fatalf("misaligned:\n%s", out)
	}
}

func TestUnauthorizedErrorIsJSONOnStderr(t *testing.T) {
	srv := servicesServer(t)
	defer srv.Close()
	setup(t, srv, "sess_expired")
	code, out, errOut := run("status", "--json")
	if code == 0 || out != "" {
		t.Fatalf("exit %d stdout %q", code, out)
	}
	var e struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal([]byte(errOut), &e); err != nil {
		t.Fatalf("stderr is not JSON: %s", errOut)
	}
	if e.Error.Code != "unauthorized" || !strings.Contains(e.Error.Message, "session expired") {
		t.Fatalf("error %+v", e)
	}
}

func TestNotLoggedIn(t *testing.T) {
	srv := servicesServer(t)
	defer srv.Close()
	setup(t, srv, "")
	code, _, errOut := run("status", "--json")
	if code != 1 || !strings.Contains(errOut, `"code": "not_logged_in"`) {
		t.Fatalf("exit %d stderr %s", code, errOut)
	}
}

func TestNoServer(t *testing.T) {
	setup(t, nil, "")
	code, _, errOut := run("devices", "--json")
	if code != 1 || !strings.Contains(errOut, `"code": "no_server"`) {
		t.Fatalf("exit %d stderr %s", code, errOut)
	}
}

func TestUsageErrorIsJSON(t *testing.T) {
	setup(t, nil, "")
	code, _, errOut := run("logs", "--json")
	if code != 1 || !strings.Contains(errOut, `"code": "usage"`) {
		t.Fatalf("exit %d stderr %s", code, errOut)
	}
	code, _, errOut = run("status", "--bogus", "--json")
	if code != 1 || !strings.Contains(errOut, `"code": "usage"`) {
		t.Fatalf("exit %d stderr %s", code, errOut)
	}
}

func TestAgentRunNotEnrolled(t *testing.T) {
	setup(t, nil, "")
	code, _, errOut := run("agent", "run", "--json")
	if code != 1 || !strings.Contains(errOut, `"code": "not_enrolled"`) {
		t.Fatalf("exit %d stderr %s", code, errOut)
	}
}

func TestAgentEnrollStoresTokenButNeverPrintsIt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/me":
			_, _ = io.WriteString(w, `{"user":{"id":"u1","name":"Octo","email":"octo@example.com","image":null,"githubLogin":"octo"},
			  "installations":[{"id":99,"accountLogin":"acme","accountType":"Organization"}],"installUrl":null}`)
		case "/api/v1/devices":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["installationId"] != float64(99) || req["name"] != "mini" {
				t.Errorf("create device body %v", req)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"device":{"id":"0b6f4a62-8a4e-4d6c-9a57-3f1e2d9c7b10","installationId":99,"installationLogin":"acme",
			  "name":"mini","labels":["macos","arm64"],"platform":null,"agentVersion":null,"lastSeenAt":null,
			  "online":false,"createdAt":"2026-01-02T03:04:05.000Z"},"agentToken":"hlagent_SECRET"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	setup(t, srv, "sess_ok")

	code, out, errOut := run("agent", "enroll", "--name", "mini", "--labels", "macos, arm64", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if strings.Contains(out+errOut, "hlagent_SECRET") {
		t.Fatal("agent token printed")
	}
	cfg, err := config.Load()
	if err != nil || cfg.Agent == nil || cfg.Agent.AgentToken != "hlagent_SECRET" || cfg.Agent.InstallationID != 99 ||
		cfg.Agent.DeviceID != "0b6f4a62-8a4e-4d6c-9a57-3f1e2d9c7b10" {
		t.Fatalf("config %+v %v", cfg.Agent, err)
	}
	p, _ := config.Path()
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("config mode %v", st.Mode())
	}
	// A second enroll without --force is refused.
	code, _, errOut = run("agent", "enroll", "--name", "mini", "--json")
	if code != 1 || !strings.Contains(errOut, "already_enrolled") {
		t.Fatalf("exit %d stderr %s", code, errOut)
	}
}

func TestDeviceManagementForbiddenIsExplained(t *testing.T) {
	forbidden := `{"error":{"code":"forbidden","message":"Only the installation owner can manage devices"}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/me":
			_, _ = io.WriteString(w, `{"user":{"id":"u1","name":"Octo","email":"octo@example.com","image":null,"githubLogin":"octo"},
			  "installations":[{"id":99,"accountLogin":"acme","accountType":"Organization"}],"installUrl":null}`)
		case r.Method == "GET" && r.URL.Path == "/api/v1/devices":
			_, _ = io.WriteString(w, `[{"id":"0b6f4a62-8a4e-4d6c-9a57-3f1e2d9c7b10","installationId":99,"installationLogin":"acme",
			  "name":"mini","labels":[],"platform":null,"agentVersion":null,"lastSeenAt":null,
			  "online":false,"createdAt":"2026-01-02T03:04:05.000Z"}]`)
		default: // POST /devices, DELETE /devices/{id}
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, forbidden)
		}
	}))
	defer srv.Close()
	setup(t, srv, "sess_ok")

	for _, args := range [][]string{
		{"agent", "enroll", "--name", "mini", "--json"},
		{"devices", "rm", "mini", "--json"},
	} {
		code, _, errOut := run(args...)
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if code != 1 || json.Unmarshal([]byte(errOut), &e) != nil || e.Error.Code != "forbidden" ||
			!strings.Contains(e.Error.Message, "only the owner of the acme installation") ||
			!strings.Contains(e.Error.Message, "Only the installation owner can manage devices") {
			t.Errorf("%v: exit %d stderr %s", args, code, errOut)
		}
	}
}

func TestAgentAllowlistCommands(t *testing.T) {
	setup(t, nil, "")
	// A config written by an older agent keeps its native allowlist.
	p, _ := config.Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"agent":{"native":{"allow":["acme/host-tool"],"path":"/usr/bin:/bin"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run("agent", "allow", "acme/my-stack", "ACME/host-tool", "--json")
	if code != 0 || !strings.Contains(out, `"acme/host-tool",`) || !strings.Contains(out, `"acme/my-stack"`) || !strings.Contains(out, `"path": "/usr/bin:/bin"`) {
		t.Fatalf("exit %d out %s err %s", code, out, errOut)
	}
	// The old spelling still works and manages the same list.
	code, out, _ = run("agent", "native", "remove", "acme/host-tool", "--json")
	if code != 0 || strings.Contains(out, "host-tool") || !strings.Contains(out, "acme/my-stack") {
		t.Fatalf("exit %d out %s", code, out)
	}
	code, out, _ = run("agent", "list")
	if code != 0 || !strings.Contains(out, "acme/my-stack") {
		t.Fatalf("exit %d out %s", code, out)
	}
	cfg, err := config.Load()
	if err != nil || strings.Join(cfg.Agent.Allow, ",") != "acme/my-stack" || cfg.Agent.Native == nil || len(cfg.Agent.Native.Allow) != 0 {
		t.Fatalf("config %+v %v", cfg.Agent, err)
	}
	if code, _, errOut := run("agent", "allow", "not-valid", "--json"); code == 0 || !strings.Contains(errOut, "usage") {
		t.Fatalf("exit %d err %s", code, errOut)
	}
}

func TestSplitLabels(t *testing.T) {
	if got := splitLabels(" macos, ,arm64 "); strings.Join(got, "|") != "macos|arm64" {
		t.Fatal(got)
	}
}
