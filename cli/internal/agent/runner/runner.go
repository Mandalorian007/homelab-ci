// Package runner runs shell commands for templates. Templates depend on the
// Runner interface so their steps can be tested with a fake.
package runner

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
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
//
// On Unix each command runs in its own process group. When ctx ends, the
// whole group gets SIGTERM, then SIGKILL after KillGrace, so a deploy script's
// children (npm, a build) stop with it. Output pipes are closed WaitDelay
// after the command exits, so a background process that inherited them (a
// daemon started by a script) can't hang the agent.
type Exec struct{}

// KillGrace is how long a cancelled command's process group has between
// SIGTERM and SIGKILL.
const KillGrace = 10 * time.Second

// WaitDelay bounds how long Run waits for output pipes after the command
// exits or is killed.
const WaitDelay = 5 * time.Second

// Run implements Runner.
func (Exec) Run(ctx context.Context, c Cmd) error {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	cmd.Stdout = c.Stdout
	cmd.Stderr = c.Stderr
	cmd.WaitDelay = WaitDelay + KillGrace
	setProcessGroup(cmd)
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		// The command exited 0, but something it started kept its output
		// open. That's a success; the rest of that output is dropped.
		return nil
	}
	return err
}
