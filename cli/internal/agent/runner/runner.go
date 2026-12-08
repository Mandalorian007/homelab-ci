// Package runner runs shell commands for templates. Templates depend on the
// Runner interface so their steps can be tested with a fake.
package runner

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Cmd is one command to run. It is never run through a shell.
type Cmd struct {
	Dir    string
	Name   string
	Args   []string
	Env    []string // added to the agent's environment
	Stdout io.Writer
	Stderr io.Writer
}

// String renders the command for logs. Values passed through Env are never
// included.
func (c Cmd) String() string {
	return strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " "))
}

// Runner runs a command and returns a non-nil error if it fails.
type Runner interface {
	Run(ctx context.Context, c Cmd) error
}

// Exec runs commands with os/exec.
type Exec struct{}

// Run implements Runner.
func (Exec) Run(ctx context.Context, c Cmd) error {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	cmd.Stdout = c.Stdout
	cmd.Stderr = c.Stderr
	return cmd.Run()
}
