package config

import (
	"os"
	"path/filepath"
	"reflect"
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

func TestNormalizeServer(t *testing.T) {
	if got := NormalizeServer(" https://x.example.com// "); got != "https://x.example.com" {
		t.Fatalf("got %q", got)
	}
}
