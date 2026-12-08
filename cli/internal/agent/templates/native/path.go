package native

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/config"
)

// commonDirs are added to PATH when the login shell can't be asked. They
// cover Homebrew on Apple silicon and Intel, the system dirs, and
// ~/.local/bin.
func commonDirs() []string {
	dirs := []string{"/opt/homebrew/bin", "/opt/homebrew/sbin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	return dirs
}

// resolvePath picks the PATH for deploy scripts: the agent config's
// native.path, else the login shell's PATH, else the agent's own PATH plus
// the common tool directories. It returns the PATH and where it came from.
func (e *Executor) resolvePath(ctx context.Context, s config.NativeConfig) (string, string) {
	if p := strings.TrimSpace(s.Path); p != "" {
		return p, "from agent.native.path"
	}
	if p, err := e.LoginPath(ctx); err == nil && strings.TrimSpace(p) != "" {
		return strings.TrimSpace(p), "from your login shell"
	}
	return joinPath(append(filepath.SplitList(os.Getenv("PATH")), commonDirs()...)), "agent PATH plus common tool directories"
}

func joinPath(dirs []string) string {
	seen := map[string]bool{}
	var out []string
	for _, d := range dirs {
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

const pathMarker = "__HOMELAB_PATH__"

// LoginShellPath asks the user's login shell for its PATH, so scripts see
// Homebrew and other tools even when the agent runs under launchd or
// systemd with a minimal PATH.
func LoginShellPath(ctx context.Context) (string, error) {
	shell := os.Getenv("SHELL")
	if shell == "" || !filepath.IsAbs(shell) {
		shell = "/bin/sh"
		if runtime.GOOS == "darwin" {
			shell = "/bin/zsh"
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, "-l", "-c", `printf '%s%s%s' "`+pathMarker+`" "$PATH" "`+pathMarker+`"`)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	parts := bytes.Split(out, []byte(pathMarker))
	if len(parts) < 3 {
		return "", errors.New("login shell printed no PATH")
	}
	return string(parts[len(parts)-2]), nil
}
