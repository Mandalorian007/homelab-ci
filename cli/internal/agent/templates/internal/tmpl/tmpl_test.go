package tmpl

import (
	"strings"
	"testing"
)

func TestLastLine(t *testing.T) {
	var l LastLine
	if l.String() != "" {
		t.Fatalf("empty: got %q", l.String())
	}
	_, _ = l.Write([]byte("warning: one\nfatal: could not"))
	_, _ = l.Write([]byte(" read Username\n\n  \n"))
	if got := l.String(); got != "fatal: could not read Username" {
		t.Fatalf("got %q", got)
	}
	_, _ = l.Write([]byte("partial without newline"))
	if got := l.String(); got != "partial without newline" {
		t.Fatalf("got %q", got)
	}
	l = LastLine{}
	_, _ = l.Write([]byte(strings.Repeat("x", 2000)))
	if got := l.String(); len(got) != MaxTailLine+3 {
		t.Fatalf("not capped: len %d", len(got))
	}
}
