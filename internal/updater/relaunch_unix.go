//go:build !windows

package updater

import (
	"os/exec"
	"runtime"
	"strconv"
)

// relaunchCommand starts the updated Scarp once the process oldPID has exited.
func relaunchCommand(installTarget string, oldPID int) *exec.Cmd {
	if runtime.GOOS == "darwin" {
		return runAfterExit(oldPID, "open", "-n", installTarget)
	}
	return runAfterExit(oldPID, "nohup", installTarget)
}

// runAfterExit runs a program after the process pid is gone. When that takes over a minute (a
// shutdown that hangs) it gives up: a second Scarp next to the old one would share its state
// files. The program and its arguments are passed as arguments, so no quoting can break them.
func runAfterExit(pid int, program ...string) *exec.Cmd {
	const script = `pid=$1; shift; n=0
while kill -0 "$pid" 2>/dev/null; do
	n=$((n+1)); [ "$n" -gt 600 ] && exit 1
	sleep 0.1
done
exec "$@" >/dev/null 2>&1`
	args := append([]string{"-c", script, "sh", strconv.Itoa(pid)}, program...)
	return exec.Command("sh", args...) //nolint:gosec // G204: fixed script; values are passed as arguments
}
