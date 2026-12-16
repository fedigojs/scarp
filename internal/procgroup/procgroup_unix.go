//go:build !windows

// Package procgroup runs a command as the leader of its own process group so that the
// command and everything it started can be stopped together: test runners and debuggees
// start workers and child processes that would outlive a killed parent.
package procgroup

import (
	"os/exec"
	"syscall"
)

// Own makes cmd (not yet started) the leader of a new process group. For an
// exec.CommandContext, set cmd.Cancel to call Kill so that cancellation stops the group.
func Own(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// Kill sends SIGKILL to cmd's process group (cmd must have been started after Own).
func Kill(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
