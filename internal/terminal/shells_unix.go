//go:build !windows

package terminal

import (
	"io/fs"
	"os"
	"os/exec"
)

// Package-manager shells that are often missing from /etc/shells.
var extraShellCandidates = []string{
	"/opt/homebrew/bin/bash", "/opt/homebrew/bin/zsh", "/opt/homebrew/bin/fish", "/opt/homebrew/bin/nu",
	"/usr/local/bin/bash", "/usr/local/bin/zsh", "/usr/local/bin/fish", "/usr/local/bin/nu",
}

// shellCandidates returns the contents of /etc/shells and the extra shells to look for.
func shellCandidates() ([]byte, []string) {
	data, _ := os.ReadFile("/etc/shells")
	return data, extraShellCandidates
}

func isExecutableFile(_ string, fi fs.FileInfo) bool { return fi.Mode().Perm()&0o111 != 0 }

func setRawCommandLine(*exec.Cmd, string, string) {}
