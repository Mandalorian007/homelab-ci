package mask

import (
	"strings"
	"testing"
)

func collect(m *Masker) (*LineWriter, *[]string) {
	var lines []string
	return NewLineWriter(m, func(s string) { lines = append(lines, s) }), &lines
}

func TestMaskReplacesAllOccurrences(t *testing.T) {
	m := New()
	m.Add("hunter22", "tok_abcdef")
	got := m.Mask("pw=hunter22 token=tok_abcdef again hunter22")
	want := "pw=" + Replacement + " token=" + Replacement + " again " + Replacement
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMaskLongestFirst(t *testing.T) {
	m := New()
	m.Add("abc", "abcdef")
	if got := m.Mask("xabcdefx"); got != "x"+Replacement+"x" {
		t.Fatalf("got %q", got)
	}
}

func TestShortValuesAreNotMasked(t *testing.T) {
	m := New()
	m.Add("", "1", "on", "abc")
	if got := m.Mask("1 on abc"); got != "1 on "+Replacement {
		t.Fatalf("got %q", got)
	}
}

func TestMultiLineSecretMaskedPerLine(t *testing.T) {
	m := New()
	m.Add("-----BEGIN KEY-----\nAAAASECRETBODY\n-----END KEY-----")
	if got := m.Mask("body: AAAASECRETBODY"); strings.Contains(got, "AAAASECRETBODY") {
		t.Fatalf("secret line leaked: %q", got)
	}
}

func TestLineWriterSecretSplitAcrossChunks(t *testing.T) {
	m := New()
	m.Add("supersecretvalue")
	w, lines := collect(m)
	for _, chunk := range []string{"token=super", "secr", "etvalue done\nnext ", "line\n"} {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	_ = w.Close()
	want := []string{"token=" + Replacement + " done", "next line"}
	if strings.Join(*lines, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q, want %q", *lines, want)
	}
}

func TestLineWriterByteAtATime(t *testing.T) {
	m := New()
	m.Add("s3cr3t-value")
	w, lines := collect(m)
	for _, b := range []byte("a s3cr3t-value b\r\nlast s3cr3t-value") {
		_, _ = w.Write([]byte{b})
	}
	_ = w.Close()
	if len(*lines) != 2 || strings.Contains(strings.Join(*lines, ""), "s3cr3t") {
		t.Fatalf("got %q", *lines)
	}
}

func TestLineWriterLongLineKeepsSecretWhole(t *testing.T) {
	m := New()
	secret := "SECRET-0123456789"
	m.Add(secret)
	w, lines := collect(m)
	// Place the secret so it straddles the 64 KiB flush boundary.
	prefix := strings.Repeat("x", maxLine-5)
	_, _ = w.Write([]byte(prefix + secret[:8]))
	_, _ = w.Write([]byte(secret[8:] + strings.Repeat("y", 10)))
	_ = w.Close()
	all := strings.Join(*lines, "")
	if strings.Contains(all, "SECRET") || strings.Contains(all, "0123456789") {
		t.Fatal("secret leaked across a long-line flush")
	}
	if !strings.Contains(all, Replacement) {
		t.Fatal("secret was not replaced")
	}
}

func TestAddAfterWriterCreated(t *testing.T) {
	m := New()
	w, lines := collect(m)
	m.Add("late-secret")
	_, _ = w.Write([]byte("value late-secret\n"))
	if (*lines)[0] != "value "+Replacement {
		t.Fatalf("got %q", *lines)
	}
}
