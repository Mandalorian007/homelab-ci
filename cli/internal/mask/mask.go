// Package mask removes secret values from log output.
//
// Every log line the agent uploads passes through a Masker. Command output
// arrives in arbitrary chunks, so LineWriter buffers until a newline before
// masking: a secret split across two writes is still caught.
package mask

import (
	"bytes"
	"io"
	"sort"
	"strings"
	"sync"
)

// Replacement is what a masked value is replaced with.
const Replacement = "••••••"

// MinLength is the shortest value that is masked. Shorter values ("1", "on")
// would mangle every log line and protect nothing.
const MinLength = 3

// Masker holds the set of secret values to hide. It is safe for concurrent use.
type Masker struct {
	mu      sync.RWMutex
	secrets []string // sorted longest first
	seen    map[string]bool
}

// New returns an empty Masker.
func New() *Masker { return &Masker{seen: map[string]bool{}} }

// Add registers secret values. Multi-line values are also registered line by
// line, so a value printed across several log lines is still hidden.
func (m *Masker) Add(values ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range values {
		m.addLocked(v)
		if strings.ContainsAny(v, "\r\n") {
			for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == '\n' || r == '\r' }) {
				m.addLocked(strings.TrimSpace(part))
			}
		}
	}
	sort.Slice(m.secrets, func(i, j int) bool { return len(m.secrets[i]) > len(m.secrets[j]) })
}

func (m *Masker) addLocked(v string) {
	if len(v) < MinLength || m.seen[v] {
		return
	}
	m.seen[v] = true
	m.secrets = append(m.secrets, v)
}

// maxLen returns the length of the longest secret.
func (m *Masker) maxLen() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.secrets) == 0 {
		return 0
	}
	return len(m.secrets[0])
}

// Mask returns s with every secret replaced.
func (m *Masker) Mask(s string) string {
	out, _ := m.maskPrefix([]byte(s), len(s))
	return string(out)
}

// maskPrefix masks buf and returns the masked text for buf[:end], where end is
// at least cut and moved forward past any secret that starts before cut.
// The caller keeps buf[end:] for later.
func (m *Masker) maskPrefix(buf []byte, cut int) ([]byte, int) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.secrets) == 0 {
		return append([]byte(nil), buf[:cut]...), cut
	}
	var out []byte
	i := 0
	for i < cut {
		matched := 0
		for _, s := range m.secrets {
			if bytes.HasPrefix(buf[i:], []byte(s)) {
				matched = len(s)
				break
			}
		}
		if matched > 0 {
			out = append(out, Replacement...)
			i += matched
			continue
		}
		out = append(out, buf[i])
		i++
	}
	return out, i
}

// maxLine is the longest partial line LineWriter holds before emitting part of it.
const maxLine = 64 * 1024

// LineWriter is an io.WriteCloser that splits a byte stream into lines,
// masks each one, and passes it to Emit (without the trailing newline).
// Close emits any final partial line.
type LineWriter struct {
	Masker *Masker
	Emit   func(line string)

	mu  sync.Mutex
	buf []byte
}

var _ io.WriteCloser = (*LineWriter)(nil)

// NewLineWriter returns a LineWriter that masks with m and emits to emit.
func NewLineWriter(m *Masker, emit func(string)) *LineWriter {
	return &LineWriter{Masker: m, Emit: emit}
}

func (w *LineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		idx := bytes.IndexByte(w.buf, '\n')
		if idx < 0 {
			break
		}
		line := bytes.TrimSuffix(w.buf[:idx], []byte("\r"))
		w.Emit(w.Masker.Mask(string(line)))
		w.buf = w.buf[idx+1:]
	}
	// A very long line without a newline: emit most of it, but hold back
	// enough bytes that a secret straddling the boundary is never split.
	if len(w.buf) > maxLine {
		cut := len(w.buf) - w.Masker.maxLen() + 1
		if cut > 0 {
			out, end := w.Masker.maskPrefix(w.buf, cut)
			w.Emit(string(out))
			w.buf = append([]byte(nil), w.buf[end:]...)
		}
	}
	return len(p), nil
}

// Close emits the remaining partial line, if any.
func (w *LineWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 {
		w.Emit(w.Masker.Mask(string(bytes.TrimSuffix(w.buf, []byte("\r")))))
		w.buf = nil
	}
	return nil
}
