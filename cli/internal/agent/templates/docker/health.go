package docker

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Checker decides whether a freshly started container is healthy:
//   - with a health URL: it must return HTTP 2xx within HTTPWindow (60 s);
//   - without one: the container must still be running, with no restarts,
//     after RunningWait (20 s).
type Checker struct {
	// Get returns the HTTP status of a GET to url.
	Get func(ctx context.Context, url string) (int, error)
	// Inspect returns the container's state ("running", "exited", …) and
	// its restart count.
	Inspect func(ctx context.Context) (state string, restarts int, err error)
	Sleep   func(ctx context.Context, d time.Duration) error
	Now     func() time.Time
	Logf    func(format string, args ...any)

	HTTPWindow  time.Duration
	RunningWait time.Duration
	Interval    time.Duration
}

func (c *Checker) defaults() {
	if c.HTTPWindow == 0 {
		c.HTTPWindow = 60 * time.Second
	}
	if c.RunningWait == 0 {
		c.RunningWait = 20 * time.Second
	}
	if c.Interval == 0 {
		c.Interval = 2 * time.Second
	}
	if c.Sleep == nil {
		c.Sleep = sleepCtx
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Get == nil {
		c.Get = httpGet
	}
	if c.Logf == nil {
		c.Logf = func(string, ...any) {}
	}
}

// Check runs the health check.
func (c *Checker) Check(ctx context.Context, url string) error {
	c.defaults()
	if url == "" {
		c.Logf("no health URL: checking the container is still running after %s", c.RunningWait)
		if err := c.Sleep(ctx, c.RunningWait); err != nil {
			return err
		}
		return c.running(ctx)
	}

	c.Logf("waiting up to %s for %s to return 2xx", c.HTTPWindow, url)
	deadline := c.Now().Add(c.HTTPWindow)
	last := "no response"
	for {
		code, err := c.Get(ctx, url)
		switch {
		case err == nil && code >= 200 && code <= 299:
			c.Logf("health ok: HTTP %d", code)
			return nil
		case err != nil:
			last = err.Error()
		default:
			last = fmt.Sprintf("HTTP %d", code)
		}
		// A container that has already exited will never become healthy.
		if c.Inspect != nil {
			if state, _, ierr := c.Inspect(ctx); ierr == nil && (state == "exited" || state == "dead") {
				return fmt.Errorf("health check failed: container %s (last: %s)", state, last)
			}
		}
		if !c.Now().Before(deadline) {
			return fmt.Errorf("health check failed: %s did not return 2xx within %s (last: %s)", url, c.HTTPWindow, last)
		}
		if err := c.Sleep(ctx, c.Interval); err != nil {
			return err
		}
	}
}

func (c *Checker) running(ctx context.Context) error {
	if c.Inspect == nil {
		return fmt.Errorf("health check: no way to inspect the container")
	}
	state, restarts, err := c.Inspect(ctx)
	if err != nil {
		return fmt.Errorf("health check: inspect container: %w", err)
	}
	if state != "running" {
		return fmt.Errorf("health check failed: container is %q after %s", state, c.RunningWait)
	}
	if restarts > 0 {
		return fmt.Errorf("health check failed: container restarted %d time(s) in %s", restarts, c.RunningWait)
	}
	c.Logf("health ok: container running after %s", c.RunningWait)
	return nil
}

var healthClient = &http.Client{Timeout: 5 * time.Second}

func httpGet(ctx context.Context, url string) (int, error) {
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

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
