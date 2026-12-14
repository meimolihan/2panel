//go:build !windows

package scheduler

import (
	"os/exec"
	"syscall"
)

// SetupProcessGroup puts the child into its own process group so a timeout can
// kill the whole tree instead of only the direct child.
func SetupProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// KillProcessGroup terminates the child and all descendants.
func KillProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
