//go:build !unix

package runner

import "os/exec"

// setProcessGroup is a no-op off Unix: cancellation kills only the command.
func setProcessGroup(*exec.Cmd) {}
