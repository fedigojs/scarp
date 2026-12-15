//go:build !windows

package updater

import (
	"fmt"
	"os/exec"
	"runtime"
)

// relaunchCommand starts the updated Scarp shortly after this one quits.
func relaunchCommand(installTarget string) *exec.Cmd {
	if runtime.GOOS == "darwin" {
		return exec.Command("sh", "-c", fmt.Sprintf("sleep 0.7 && open -n %q", installTarget))
	}
	return exec.Command("sh", "-c", fmt.Sprintf("sleep 0.7 && nohup %q >/dev/null 2>&1 &", installTarget))
}
