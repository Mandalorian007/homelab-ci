package infisical

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		case "/api/v3/secrets/raw":
			q := r.URL.Query()
			if r.Header.Get("Authorization") != "Bearer at" || q.Get("workspaceId") != "proj" ||
				q.Get("environment") != "prod" || q.Get("secretPath") != "/my-bot" {
				t.Errorf("bad request %s %v", r.Header.Get("Authorization"), q)
			}
			_, _ = w.Write([]byte(`{"secrets":[{"secretKey":"TOKEN","secretValue":"direct"}],
				"imports":[{"secrets":[{"secretKey":"TOKEN","secretValue":"imported"},{"secretKey":"SHARED","secretValue":"s"}]}]}`))
		}
	}))
	defer srv.Close()

	c := NewClient()
	got, err := c.Fetch(context.Background(), Credentials{SiteURL: srv.URL, ClientID: "cid", ClientSecret: "csec", ProjectID: "proj"},
		Ref{Path: "/my-bot", Environment: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	if got["TOKEN"] != "direct" || got["SHARED"] != "s" {
		t.Fatalf("got %v", got)
	}

	_, err = c.Fetch(context.Background(), Credentials{SiteURL: srv.URL, ClientID: "x", ClientSecret: "y"}, Ref{Path: "/", Environment: "prod"})
	if err == nil {
		t.Fatal("expected login failure")
	}
}
