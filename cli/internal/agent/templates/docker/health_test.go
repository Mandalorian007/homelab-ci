package docker

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeClock advances only when Sleep is called.
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) sleep(_ context.Context, d time.Duration) error {
	c.t = c.t.Add(d)
	return nil
}

func newChecker(clk *fakeClock) *Checker {
	return &Checker{Now: clk.now, Sleep: clk.sleep}
}

func TestHTTPHealthyAfterRetries(t *testing.T) {
	clk := &fakeClock{t: time.Unix(0, 0)}
	c := newChecker(clk)
	calls := 0
	c.Get = func(context.Context, string) (int, error) {
		calls++
		if calls < 4 {
			return 0, errors.New("connection refused")
		}
		return 204, nil
	}
	if err := c.Check(context.Background(), "http://localhost:3000/health"); err != nil {
		t.Fatal(err)
	}
	if calls != 4 || clk.t.Sub(time.Unix(0, 0)) != 6*time.Second {
		t.Fatalf("calls=%d elapsed=%v", calls, clk.t.Sub(time.Unix(0, 0)))
	}
}

func TestHTTPUnhealthyAfter60s(t *testing.T) {
	clk := &fakeClock{t: time.Unix(0, 0)}
	c := newChecker(clk)
	c.Get = func(context.Context, string) (int, error) { return 500, nil }
	err := c.Check(context.Background(), "http://localhost:3000/health")
	if err == nil || !strings.Contains(err.Error(), "within 1m0s") || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("err = %v", err)
	}
	if elapsed := clk.t.Sub(time.Unix(0, 0)); elapsed != 60*time.Second {
		t.Fatalf("gave up after %v, want 60s", elapsed)
	}
}

func TestHTTPFailsFastWhenContainerExited(t *testing.T) {
	clk := &fakeClock{t: time.Unix(0, 0)}
	c := newChecker(clk)
	c.Get = func(context.Context, string) (int, error) { return 0, errors.New("refused") }
	c.Inspect = func(context.Context) (string, int, error) { return "exited", 0, nil }
	err := c.Check(context.Background(), "http://localhost:3000/health")
	if err == nil || !strings.Contains(err.Error(), "container exited") {
		t.Fatalf("err = %v", err)
	}
	if clk.t != time.Unix(0, 0) {
		t.Fatal("should not have waited")
	}
}

func TestRunningCheck(t *testing.T) {
	cases := []struct {
		state    string
		restarts int
		err      error
		ok       bool
	}{
		{"running", 0, nil, true},
		{"running", 2, nil, false},
		{"exited", 0, nil, false},
		{"restarting", 1, nil, false},
		{"", 0, errors.New("no such container"), false},
	}
	for _, tc := range cases {
		clk := &fakeClock{t: time.Unix(0, 0)}
		c := newChecker(clk)
		c.Inspect = func(context.Context) (string, int, error) { return tc.state, tc.restarts, tc.err }
		err := c.Check(context.Background(), "")
		if (err == nil) != tc.ok {
			t.Errorf("%+v: err = %v", tc, err)
		}
		if clk.t.Sub(time.Unix(0, 0)) != 20*time.Second {
			t.Errorf("waited %v, want 20s", clk.t.Sub(time.Unix(0, 0)))
		}
	}
}

func TestParseInspect(t *testing.T) {
	if s, n, err := parseInspect("running 0\n"); err != nil || s != "running" || n != 0 {
		t.Fatal(s, n, err)
	}
	if _, _, err := parseInspect("garbage"); err == nil {
		t.Fatal("expected error")
	}
}
