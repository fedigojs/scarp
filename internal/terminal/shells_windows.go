//go:build windows

package terminal

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// shellCandidates returns the shells to look for on Windows: PowerShell 7, Windows
// PowerShell, cmd, Git Bash and WSL.
func shellCandidates() ([]byte, []string) {
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	sys32 := filepath.Join(sysRoot, "System32")
	var out []string
	if p, err := exec.LookPath("pwsh.exe"); err == nil {
		out = append(out, p)
	}
	for _, env := range []string{"ProgramFiles", "ProgramW6432"} {
		if dir := os.Getenv(env); dir != "" {
			out = append(out, filepath.Join(dir, "PowerShell", "7", "pwsh.exe"))
		}
	}
	out = append(out, filepath.Join(sys32, "WindowsPowerShell", "v1.0", "powershell.exe"))
	if c := os.Getenv("ComSpec"); c != "" {
		out = append(out, c)
	}
	out = append(out, filepath.Join(sys32, "cmd.exe"))
	// Git Bash: next to git.exe (<Git>\cmd\git.exe -> <Git>\bin\bash.exe) or in the default folder.
	if g, err := exec.LookPath("git.exe"); err == nil {
		out = append(out, filepath.Join(filepath.Dir(filepath.Dir(g)), "bin", "bash.exe"))
	}
	if dir := os.Getenv("ProgramFiles"); dir != "" {
		out = append(out, filepath.Join(dir, "Git", "bin", "bash.exe"))
	}
	out = append(out, filepath.Join(sys32, "wsl.exe"))
	return nil, out
}

func isExecutableFile(path string, _ fs.FileInfo) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".com", ".bat", ".cmd":
		return true
	}
	return false
}

// setRawCommandLine passes a Run Configuration to cmd.exe as written: cmd doesn't follow the
// escaping rules Go uses to join arguments, so `echo "a b"` would reach it mangled. With /S,
// cmd strips only the outer quotes and runs the rest unchanged.
func setRawCommandLine(cmd *exec.Cmd, shell, command string) {
	if command == "" || shellKind(shell) != "cmd" {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CmdLine = rawCmdLine(shell, command)
}
