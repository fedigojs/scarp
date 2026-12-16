//go:build windows

package procgroup

import "os/exec"

// Own is a no-op on Windows: there are no process groups to kill.
func Own(cmd *exec.Cmd) {}

// Kill kills cmd's own process.
func Kill(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
