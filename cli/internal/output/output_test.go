package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
)

func TestResultJSON(t *testing.T) {
	var out bytes.Buffer
	p := &Printer{JSON: true, Out: &out, Err: io.Discard}
	called := false
	if err := p.Result([]map[string]string{{"a": "<b>"}}, func(io.Writer) { called = true }); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("human renderer called in JSON mode")
	}
	var got []map[string]string
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out.String())
	}
	if got[0]["a"] != "<b>" {
		t.Fatalf("got %v", got)
	}
}

func TestInfoGoesToStderrInJSONMode(t *testing.T) {
	var out, errb bytes.Buffer
	p := &Printer{JSON: true, Out: &out, Err: &errb}
	p.Infof("hello %s", "x")
	if out.Len() != 0 || errb.String() != "hello x\n" {
		t.Fatalf("out=%q err=%q", out.String(), errb.String())
	}
}

func TestPrintErrorJSON(t *testing.T) {
	cases := []struct {
		err      error
		code     string
		contains string
	}{
		{Errorf("not_logged_in", "run hl login"), "not_logged_in", "run hl login"},
		{&api.Error{Status: 404, Code: "not_found", Message: "no such deploy"}, "not_found", "no such deploy"},
		{&api.Error{Status: 401, Code: "unauthorized", Message: "Unauthorized"}, "unauthorized", "hl login"},
		{errors.New("boom"), "error", "boom"},
	}
	for _, c := range cases {
		var b bytes.Buffer
		PrintError(&b, true, c.err)
		var got struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if err := json.Unmarshal(b.Bytes(), &got); err != nil {
			t.Fatalf("not JSON: %s", b.String())
		}
		if got.Error.Code != c.code || !strings.Contains(got.Error.Message, c.contains) {
			t.Fatalf("got %+v for %v", got, c.err)
		}
	}
}

func TestTableAligns(t *testing.T) {
	var b bytes.Buffer
	Table(&b, []string{"SERVICE", "STATE"}, [][]string{{"my-bot", "healthy"}, {"x", "failed"}})
	lines := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %q", b.String())
	}
	col := strings.Index(lines[0], "STATE")
	if strings.Index(lines[1], "healthy") != col || strings.Index(lines[2], "failed") != col {
		t.Fatalf("columns not aligned:\n%s", b.String())
	}
}

func TestAgeAndDuration(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]string{
		30 * time.Second: "30s", 2 * time.Minute: "2m", 3 * time.Hour: "3h", 72 * time.Hour: "3d",
	} {
		if got := Age(now, now.Add(-d)); got != want {
			t.Errorf("Age(%v) = %s, want %s", d, got, want)
		}
	}
	if Duration(48*time.Second) != "48s" || Duration(125*time.Second) != "2m05s" {
		t.Fatal("duration format")
	}
	if ShortSha("abcdef0123456") != "abcdef0" {
		t.Fatal("short sha")
	}
}
