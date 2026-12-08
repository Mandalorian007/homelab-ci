// Package output renders command results as aligned tables for people or
// JSON for scripts, and errors as text or {"error":{"code","message"}}.
package output

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Mandalorian007/homelab-ci/cli/internal/api"
)

// Printer writes results to Out and errors to Err.
type Printer struct {
	JSON bool
	Out  io.Writer
	Err  io.Writer
}

// Result prints v as JSON in JSON mode, otherwise calls human.
func (p *Printer) Result(v any, human func(w io.Writer)) error {
	if p.JSON {
		return WriteJSON(p.Out, v)
	}
	human(p.Out)
	return nil
}

// Infof prints a progress or hint line for people. In JSON mode it goes to
// stderr so stdout stays machine-readable.
func (p *Printer) Infof(format string, args ...any) {
	w := p.Out
	if p.JSON {
		w = p.Err
	}
	fmt.Fprintf(w, format+"\n", args...)
}

// WriteJSON writes v as indented JSON followed by a newline.
func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// Table writes rows under headers as space-aligned columns.
func Table(w io.Writer, headers []string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(headers, "\t"))
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}

// CodedError is an error with a machine-readable code.
type CodedError struct {
	Code    string
	Message string
}

func (e *CodedError) Error() string { return e.Message }

// Errorf returns a CodedError.
func Errorf(code, format string, args ...any) error {
	return &CodedError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrorCode returns the code and message for err.
func ErrorCode(err error) (string, string) {
	var ce *CodedError
	if errors.As(err, &ce) {
		return ce.Code, ce.Message
	}
	var ae *api.Error
	if errors.As(err, &ae) {
		msg := ae.Message
		if ae.Status == 401 {
			msg += " (run hl login)"
		}
		return ae.Code, msg
	}
	return "error", err.Error()
}

// PrintError writes err to w as JSON or as "error: message".
func PrintError(w io.Writer, jsonMode bool, err error) {
	code, msg := ErrorCode(err)
	if jsonMode {
		_ = WriteJSON(w, map[string]any{"error": map[string]string{"code": code, "message": msg}})
		return
	}
	fmt.Fprintf(w, "error: %s\n", msg)
}

// Age formats the time since t compactly: 45s, 2m, 3h, 4d.
func Age(now time.Time, t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	switch {
	case d < 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// Duration formats d as 48s or 2m05s.
func Duration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
	}
	d = d.Round(time.Second)
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// ShortSha returns the first 7 characters of a commit sha.
func ShortSha(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	if s == "" {
		return "-"
	}
	return s
}

// Dash returns s, or "-" when s is empty.
func Dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Truncate shortens s to n runes with an ellipsis.
func Truncate(s string, n int) string {
	s = strings.SplitN(s, "\n", 2)[0]
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
