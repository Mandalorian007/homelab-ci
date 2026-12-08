package infisical

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestNewRef(t *testing.T) {
	ok := []Ref{{"/my-bot", "prod"}, {"/", "prod"}, {"/apps/bot", "staging"}}
	for _, want := range ok {
		got, err := NewRef("infisical", want.Path, want.Environment)
		if err != nil || got != want {
			t.Errorf("NewRef(%+v) = %+v, %v", want, got, err)
		}
	}
	bad := [][3]string{
		{"vault", "/x", "prod"},
		{"infisical", "x", "prod"},
		{"infisical", "/a//b", "prod"},
		{"infisical", "/../etc", "prod"},
		{"infisical", "/a/", "prod"},
		{"infisical", "/a", ""},
		{"infisical", "/a", "pr/od"},
	}
	for _, b := range bad {
		if _, err := NewRef(b[0], b[1], b[2]); err == nil {
			t.Errorf("NewRef(%q): expected an error", b)
		}
	}
}

// fakeInfisical serves login, a project list and secrets. With legacy set,
// /api/v1/projects 404s and the list comes from /api/v1/workspace.
type fakeInfisical struct {
	t        *testing.T
	legacy   bool
	projects string // JSON array of projects
	pageSize int    // >0: page the list and report totalCount
	gotWS    string // workspaceId of the last secrets request
}

func (f *fakeInfisical) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/v1/auth/universal-auth/login":
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b["clientId"] != "cid" || b["clientSecret"] != "csec" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"message":"bad creds"}`))
			return
		}
		_, _ = w.Write([]byte(`{"accessToken":"at","expiresIn":7200,"tokenType":"Bearer"}`))
	case "/api/v1/projects", "/api/v1/workspace":
		if r.Header.Get("Authorization") != "Bearer at" {
			w.WriteHeader(401)
			return
		}
		legacyPath := r.URL.Path == "/api/v1/workspace"
		if f.legacy != legacyPath {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"message":"Route not found"}`))
			return
		}
		var all []json.RawMessage
		_ = json.Unmarshal([]byte(f.projects), &all)
		page := all
		if f.pageSize > 0 {
			off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
			end := min(off+f.pageSize, len(all))
			page = all[min(off, len(all)):end]
		}
		key := "projects"
		if f.legacy {
			key = "workspaces"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{key: page, "totalCount": len(all)})
	case "/api/v3/secrets/raw":
		q := r.URL.Query()
		f.gotWS = q.Get("workspaceId")
		if r.Header.Get("Authorization") != "Bearer at" || q.Get("environment") != "prod" || q.Get("secretPath") != "/my-bot" {
			f.t.Errorf("bad request %s %v", r.Header.Get("Authorization"), q)
		}
		_, _ = w.Write([]byte(`{"secrets":[{"secretKey":"TOKEN","secretValue":"direct"}],
			"imports":[{"secrets":[{"secretKey":"TOKEN","secretValue":"imported"},{"secretKey":"SHARED","secretValue":"s"}]}]}`))
	default:
		w.WriteHeader(404)
	}
}

const projectList = `[
	{"id":"p-other","name":"other-app","type":"secret-manager"},
	{"id":"p-bot","name":"my-bot","type":"secret-manager"},
	{"id":"p-pki","name":"pki-only","type":"cert-manager"},
	{"id":"p-default","name":"shared-defaults"}
]`

func newFake(t *testing.T, f *fakeInfisical) Credentials {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return Credentials{SiteURL: srv.URL, ClientID: "cid", ClientSecret: "csec"}
}

func TestFetch(t *testing.T) {
	f := &fakeInfisical{projects: projectList}
	creds := newFake(t, f)
	c := NewClient()
	got, proj, err := c.Fetch(context.Background(), creds, "acme/my-bot", Ref{Path: "/my-bot", Environment: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	if got["TOKEN"] != "direct" || got["SHARED"] != "s" {
		t.Fatalf("got %v", got)
	}
	if proj != (Project{ID: "p-bot", Name: "my-bot"}) || f.gotWS != "p-bot" {
		t.Fatalf("project %+v, workspaceId %q", proj, f.gotWS)
	}

	bad := creds
	bad.ClientID = "x"
	if _, _, err := c.Fetch(context.Background(), bad, "acme/my-bot", Ref{Path: "/", Environment: "prod"}); err == nil {
		t.Fatal("expected login failure")
	}
}

func TestResolveProject(t *testing.T) {
	ctx := context.Background()
	c := NewClient()
	cases := []struct {
		name     string
		f        fakeInfisical
		repo     string
		fallback string
		want     Project
		wantErr  string
	}{
		{name: "match by name", f: fakeInfisical{projects: projectList}, repo: "acme/my-bot",
			want: Project{ID: "p-bot", Name: "my-bot"}},
		{name: "case-insensitive", f: fakeInfisical{projects: projectList}, repo: "Acme/My-Bot",
			want: Project{ID: "p-bot", Name: "my-bot"}},
		{name: "exact case wins", f: fakeInfisical{projects: `[{"id":"a","name":"my-bot"},{"id":"b","name":"My-Bot"}]`}, repo: "acme/My-Bot",
			want: Project{ID: "b", Name: "My-Bot"}},
		{name: "ambiguous", f: fakeInfisical{projects: `[{"id":"a","name":"my-bot"},{"id":"b","name":"MY-BOT"}]`}, repo: "acme/My-Bot",
			wantErr: "2 Infisical projects"},
		{name: "match beats fallback", f: fakeInfisical{projects: projectList}, repo: "acme/my-bot", fallback: "p-default",
			want: Project{ID: "p-bot", Name: "my-bot"}},
		{name: "fallback", f: fakeInfisical{projects: projectList}, repo: "acme/new-app", fallback: "p-default",
			want: Project{ID: "p-default", Name: "shared-defaults", Fallback: true}},
		{name: "fallback not in list", f: fakeInfisical{projects: projectList}, repo: "acme/new-app", fallback: "p-unlisted",
			want: Project{ID: "p-unlisted", Fallback: true}},
		{name: "non-secrets project ignored", f: fakeInfisical{projects: projectList}, repo: "acme/pki-only",
			wantErr: "no Infisical project named"},
		{name: "no match", f: fakeInfisical{projects: projectList}, repo: "acme/new-app",
			wantErr: `no Infisical project named "new-app" for repo acme/new-app`},
		{name: "legacy workspaces shape", f: fakeInfisical{legacy: true, projects: `[{"_id":"p-old","name":"my-bot"}]`}, repo: "acme/my-bot",
			want: Project{ID: "p-old", Name: "my-bot"}},
		{name: "paged", f: fakeInfisical{pageSize: 1, projects: projectList}, repo: "acme/shared-defaults",
			want: Project{ID: "p-default", Name: "shared-defaults"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			creds := newFake(t, &tc.f)
			creds.ProjectID = tc.fallback
			got, err := c.ResolveProject(ctx, creds, tc.repo)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				if strings.HasPrefix(tc.wantErr, "no Infisical") && !strings.Contains(err.Error(), "add this device's machine identity") {
					t.Fatalf("error lacks the fix: %v", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}
