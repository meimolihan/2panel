package scheduler

import (
	"os/exec"
	"strconv"
)

// SetupProcessGroup is a no-op on Windows: job objects are not used here, and
// taskkill /T below already walks the child process tree.
func SetupProcessGroup(_ *exec.Cmd) {}

// KillProcessGroup terminates the child and its descendants with taskkill.
func KillProcessGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}
