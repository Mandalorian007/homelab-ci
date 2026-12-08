package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPathHonoursXDG(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	p, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "homelab-ci", "config.json"); p != want {
		t.Fatalf("got %s, want %s", p, want)
	}
}

func TestPathDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)
	p, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".config", "homelab-ci", "config.json"); p != want {
		t.Fatalf("got %s, want %s", p, want)
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, &Config{}) {
		t.Fatalf("got %+v", c)
	}
}

func TestSaveLoadRoundTripAndMode(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	in := &Config{
		Server: "https://hl.example.com",
		Token:  "session-token",
		Agent: &AgentConfig{
			DeviceID: "dev-1", Name: "mini", Labels: []string{"macos", "arm64"},
			InstallationID: 42, AgentToken: "hlagent_x",
			Infisical: &InfisicalConfig{ClientID: "cid", ClientSecret: "csecret", ProjectID: "proj"},
		},
	}
	if err := in.Save(); err != nil {
		t.Fatal(err)
	}
	p, _ := Path()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", st.Mode().Perm())
	}
	out, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip mismatch:\n in %+v\nout %+v", in, out)
	}
}

func TestSaveTightensExistingMode(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p, _ := Path()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (&Config{Token: "t"}).Save(); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p, _ := Path()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	_ = os.WriteFile(p, []byte("{nope"), 0o600)
	if _, err := Load(); err == nil {
		t.Fatal("expected an error")
	}
}

// A config written before the compose template keeps the allowlist under
// agent.native.allow. It must keep working, and the next save moves it to
// agent.allow.
func TestLoadMigratesNativeAllowlist(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p, _ := Path()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	old := `{"agent": {"name": "mini", "native": {"allow": ["acme/host-tool", "acme-tools/*", "ACME/other"]}}}`
	if err := os.WriteFile(p, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"acme/host-tool", "acme-tools/*", "ACME/other"}
	if !reflect.DeepEqual(c.Agent.Allow, want) || c.Agent.Native != nil {
		t.Fatalf("allow %v native %+v", c.Agent.Allow, c.Agent.Native)
	}
	for _, repo := range []string{"acme/host-tool", "acme-tools/x", "acme/other"} {
		if !RepoAllowed(c.Agent.HostSettings().Allow, repo) {
			t.Fatalf("%s should be allowed", repo)
		}
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.Contains(string(b), `"allow": [`) || strings.Contains(string(b), `"native"`) {
		t.Fatalf("saved:\n%s", b)
	}
	again, err := Load()
	if err != nil || !reflect.DeepEqual(again.Agent.Allow, want) {
		t.Fatalf("reload: %v %v", again.Agent.Allow, err)
	}
}

// Both keys present: merged without duplicates; native.path survives.
func TestMigrateMergesAndKeepsPath(t *testing.T) {
	c := &Config{Agent: &AgentConfig{
		Allow:  []string{"acme/a", "acme/b"},
		Native: &NativeConfig{Allow: []string{"ACME/A", "acme/c", " "}, Path: "/usr/bin:/bin"},
	}}
	if !c.migrate() {
		t.Fatal("expected a migration")
	}
	if want := []string{"acme/a", "acme/b", "acme/c"}; !reflect.DeepEqual(c.Agent.Allow, want) {
		t.Fatalf("allow %v", c.Agent.Allow)
	}
	if c.Agent.Native == nil || c.Agent.Native.Path != "/usr/bin:/bin" || c.Agent.Native.Allow != nil {
		t.Fatalf("native %+v", c.Agent.Native)
	}
	if s := c.Agent.HostSettings(); s.NativePath != "/usr/bin:/bin" || len(s.Allow) != 3 {
		t.Fatalf("settings %+v", s)
	}
	if c.migrate() {
		t.Fatal("second migration should be a no-op")
	}
	var nilAgent *AgentConfig
	if s := nilAgent.HostSettings(); len(s.Allow) != 0 {
		t.Fatalf("nil agent allows %v", s.Allow)
	}
}

func TestNormalizeServer(t *testing.T) {
	if got := NormalizeServer(" https://x.example.com// "); got != "https://x.example.com" {
		t.Fatalf("got %q", got)
	}
}
