//go:build windows

package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

// relaunchCommand starts the updated Scarp shortly after this one quits, from a hidden
// PowerShell so the new instance doesn't overlap with this one saving its state. The path goes
// through the environment, not the script text, so no quoting can break it.
func relaunchCommand(installTarget string) *exec.Cmd {
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(ps, "-NoProfile", //nolint:gosec // G702: fixed script; the path is passed via the environment "-NonInteractive", "-WindowStyle", "Hidden", "-Command",
		"Start-Sleep -Milliseconds 700; Start-Process -FilePath $env:SCARP_RELAUNCH")
	cmd.Env = append(os.Environ(), "SCARP_RELAUNCH="+installTarget)
	cmd.Dir = filepath.Dir(installTarget)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
	}
	return cmd
}
