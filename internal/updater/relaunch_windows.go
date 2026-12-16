//go:build windows

package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

// relaunchCommand starts the updated Scarp once the process oldPID has exited, from a hidden
// PowerShell. It gives up after a minute (a shutdown that hangs): a second Scarp next to the old
// one would share its state files. The values go through the environment, not the script text, so
// no quoting can break it.
func relaunchCommand(installTarget string, oldPID int) *exec.Cmd {
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	//nolint:gosec // G702: fixed script; the values are passed via the environment
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command",
		"$old = Get-Process -Id $env:SCARP_OLD_PID -ErrorAction SilentlyContinue; "+
			"if ($old -and -not $old.WaitForExit(60000)) { exit 1 }; "+
			"Start-Process -FilePath $env:SCARP_RELAUNCH")
	cmd.Env = append(os.Environ(), "SCARP_RELAUNCH="+installTarget, "SCARP_OLD_PID="+strconv.Itoa(oldPID))
	cmd.Dir = filepath.Dir(installTarget)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
	}
	return cmd
}
