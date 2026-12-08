package tmpl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/agent"
	"github.com/Mandalorian007/homelab-ci/cli/internal/agent/runner"
)

// Health is the `health` check of the host-level templates (native and
// compose): an http(s) URL that must return 2xx, or a shell command that
// must exit 0, retried until Window runs out.
type Health struct {
	URL     string
	Command string
	Dir     string   // the command's working directory
	Env     []string // added to the command's environment

	Window   time.Duration // total time allowed
	Interval time.Duration // between attempts
	Attempt  time.Duration // per command attempt

	// Get returns the status of a GET; nil uses a real HTTP client.
	Get func(ctx context.Context, url string) (int, error)
}

// IsHTTPURL reports whether a `health` value is a URL rather than a command.
func IsHTTPURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// ParseHealth splits a `health` value into a URL or a command.
func ParseHealth(h string) (healthURL, command string, err error) {
	h = strings.TrimSpace(h)
	if h == "" {
		return "", "", nil
	}
	if !IsHTTPURL(h) {
		return "", h, nil
	}
	u, err := url.Parse(h)
	if err != nil || u.Host == "" {
		return "", "", fmt.Errorf("health %q must be a valid http(s) URL", h)
	}
	return h, "", nil
}

// Wait polls until the check passes or Window runs out.
func (h Health) Wait(ctx context.Context, r runner.Runner, rep agent.Reporter) error {
	get := h.Get
	if get == nil {
		get = HTTPGet
	}
	deadline := time.Now().Add(h.Window)
	if h.URL != "" {
		rep.Logf("waiting up to %s for %s to return 2xx", h.Window, h.URL)
	} else {
		rep.Logf("waiting up to %s for the health command to exit 0: %s", h.Window, h.Command)
	}
	last := "no response"
	for attempt := 1; ; attempt++ {
		if h.URL != "" {
			code, err := get(ctx, h.URL)
			switch {
			case err == nil && code >= 200 && code <= 299:
				rep.Logf("health ok: HTTP %d", code)
				return nil
			case err != nil:
				last = err.Error()
			default:
				last = fmt.Sprintf("HTTP %d", code)
			}
		} else {
			actx, cancel := context.WithTimeout(ctx, h.Attempt)
			err := Run(actx, r, rep, runner.Cmd{Dir: h.Dir, Name: "/bin/sh", Args: []string{"-c", h.Command}, Env: h.Env})
			cancel()
			if err == nil {
				rep.Logf("health ok: the command exited 0 (attempt %d)", attempt)
				return nil
			}
			last = err.Error()
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !time.Now().Add(h.Interval).Before(deadline) {
			what := h.URL + " did not return 2xx"
			if h.URL == "" {
				what = "the health command did not exit 0"
			}
			return fmt.Errorf("health check failed: %s within %s (last: %s)", what, h.Window, last)
		}
		if err := SleepCtx(ctx, h.Interval); err != nil {
			return err
		}
	}
}

var healthClient = &http.Client{Timeout: 5 * time.Second}

// HTTPGet returns the status of a GET to url.
func HTTPGet(ctx context.Context, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := healthClient.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

// SleepCtx sleeps for d, or until ctx ends.
func SleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
