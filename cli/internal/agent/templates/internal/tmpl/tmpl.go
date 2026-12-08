// Package tmpl holds what the docker and native templates share: running a
// logged command with masked output, and fetching one commit with the job's
// clone token without the token ever reaching argv, a URL or a log.
package tmpl

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/runner"
	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
)

var (
	ghNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	shaRe    = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
)

// SplitRepo validates "owner/name" and returns its parts.
func SplitRepo(fullName string) (owner, repo string, err error) {
	owner, repo, ok := strings.Cut(fullName, "/")
	if !ok || !ghNameRe.MatchString(owner) || !ghNameRe.MatchString(repo) ||
		owner == "." || owner == ".." || repo == "." || repo == ".." {
		return "", "", fmt.Errorf("invalid repo name %q", fullName)
	}
	return owner, repo, nil
}

// ValidSha reports whether s looks like a commit sha.
func ValidSha(s string) bool { return shaRe.MatchString(s) }

// ShortSha returns the first 7 characters of a sha.
func ShortSha(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// Remote checks the job's cloneUrl: https, no credentials, and a path that
// is exactly the job's repo, so a bad URL can't send the clone (and the
// token) somewhere else.
func Remote(cloneURL, owner, repo string) (*url.URL, error) {
	u, err := url.Parse(cloneURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("invalid clone URL %q", cloneURL)
	}
	if want := "/" + owner + "/" + repo + ".git"; !strings.EqualFold(u.Path, want) {
		return nil, fmt.Errorf("clone URL %q does not match repo %s/%s", cloneURL, owner, repo)
	}
	return u, nil
}

// Run logs and runs one command with masked output. On failure the error
// carries the command's last stderr line (e.g. git's "fatal: ..."), so the
// deploy error says why, not just "exit status 128". The agent masks the
// final error before reporting it.
func Run(ctx context.Context, r runner.Runner, rep agent.Reporter, c runner.Cmd) error {
	rep.Logf("$ %s", c.String())
	stdout, stderr := rep.Output(api.StreamStdout), rep.Output(api.StreamStderr)
	var tail LastLine
	if c.Stdout == nil {
		c.Stdout = stdout
	}
	if c.Stderr == nil {
		c.Stderr = io.MultiWriter(stderr, &tail)
	}
	err := r.Run(ctx, c)
	stdout.Close()
	stderr.Close()
	if err != nil {
		sub := c.Name
		if len(c.Args) > 0 {
			sub += " " + c.Args[0]
		}
		if line := tail.String(); line != "" {
			return fmt.Errorf("%s: %w: %s", sub, err, line)
		}
		return fmt.Errorf("%s: %w", sub, err)
	}
	return nil
}

// LastLine keeps the last non-empty line written to it, capped in length.
type LastLine struct {
	buf  []byte
	last string
}

// MaxTailLine caps LastLine's result.
const MaxTailLine = 300

func (l *LastLine) Write(p []byte) (int, error) {
	l.buf = append(l.buf, p...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			break
		}
		if s := strings.TrimSpace(string(l.buf[:i])); s != "" {
			l.last = s
		}
		l.buf = l.buf[i+1:]
	}
	if len(l.buf) > 4*MaxTailLine {
		l.buf = l.buf[len(l.buf)-4*MaxTailLine:]
	}
	return len(p), nil
}

func (l *LastLine) String() string {
	s := strings.TrimSpace(string(l.buf))
	if s == "" {
		s = l.last
	}
	if len(s) > MaxTailLine {
		s = s[:MaxTailLine] + "..."
	}
	return s
}

// Fetch makes dir a git checkout of exactly sha (shallow, detached HEAD,
// with a real .git, so `git rev-parse` and `git ls-files` work in it). The
// token is passed to git through GIT_CONFIG_* environment variables as an
// HTTP header, so it never appears in argv, the remote URL, .git/config or
// logs. dir must not exist yet, or is emptied first.
func Fetch(ctx context.Context, r runner.Runner, rep agent.Reporter, remoteURL *url.URL, sha, token, dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	remote := remoteURL.String()
	base := remoteURL.Scheme + "://" + remoteURL.Host
	env := []string{"GIT_TERMINAL_PROMPT=0"}
	if token != "" {
		basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		rep.Mask(token, basic)
		env = append(env,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=http."+base+"/.extraheader",
			"GIT_CONFIG_VALUE_0=AUTHORIZATION: basic "+basic,
		)
	}
	steps := []runner.Cmd{
		{Name: "git", Args: []string{"init", "-q"}},
		{Name: "git", Args: []string{"fetch", "--depth", "1", "--no-tags", remote, sha}, Env: env},
		{Name: "git", Args: []string{"checkout", "-q", "--detach", "FETCH_HEAD"}},
	}
	for _, c := range steps {
		c.Dir = dir
		if err := Run(ctx, r, rep, c); err != nil {
			return err
		}
	}
	return nil
}

// WriteFile0600 writes content to path with mode 0600.
func WriteFile0600(path, content string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
