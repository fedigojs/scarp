//go:build !windows

package testrunner

import (
	"os/exec"
	"syscall"
)

// ownProcessGroup makes cmd the leader of a new process group and lets cancellation kill the
// whole group: test runners start workers (vitest pools, cargo test binaries, pytest-xdist) that
// would outlive a killed parent.
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
