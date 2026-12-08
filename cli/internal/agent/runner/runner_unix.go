//go:build unix

package runner

import (
	"os/exec"
	"syscall"
	"time"
)

// setProcessGroup starts cmd in its own process group and makes
// cancellation signal the whole group: SIGTERM, then SIGKILL after KillGrace.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		pid := cmd.Process.Pid
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		go func() {
			time.Sleep(KillGrace)
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}()
		return nil
	}
}
