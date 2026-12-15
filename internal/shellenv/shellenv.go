// Package shellenv loads the PATH of the user's login shell.
//
// Apps started from Finder, the Dock or Spotlight inherit the minimal launchd
// PATH (/usr/bin:/bin:/usr/sbin:/sbin), so tools installed via Homebrew, nvm,
// asdf and the like are missing for git hooks, terminals and run configs.
package shellenv

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	beginMarker = "__SCARP_SHELL_PATH_BEGIN__"
	endMarker   = "__SCARP_SHELL_PATH_END__"

	// DisableEnv turns off the login-shell lookup when set to "1".
	DisableEnv = "SCARP_SKIP_SHELL_ENV"
)

// LoginShellPATH runs the user's shell as a login, interactive shell and
// returns the PATH it ends up with. It returns "" on any failure or timeout.
func LoginShellPATH(ctx context.Context, shell string) string {
	if shell == "" {
		return ""
	}
	script := "echo " + beginMarker + "; printenv PATH; echo " + endMarker
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", script)
	cmd.Stdin = nil
	cmd.Stderr = nil
	cmd.Env = append(os.Environ(), DisableEnv+"=1")
	// Interactive rc files may start background jobs that keep the pipe open.
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return ""
	}
	return parseMarkedPATH(out)
}

func parseMarkedPATH(out []byte) string {
	start := bytes.LastIndex(out, []byte(beginMarker))
	if start < 0 {
		return ""
	}
	rest := out[start+len(beginMarker):]
	end := bytes.Index(rest, []byte(endMarker))
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(string(rest[:end]))
}

// MergePATH puts the login-shell entries first and keeps any entries of the
// current PATH that the shell did not list, without duplicates.
func MergePATH(shellPATH, current string) string {
	seen := make(map[string]bool)
	var dirs []string
	for _, list := range []string{shellPATH, current} {
		for _, d := range filepath.SplitList(list) {
			if d == "" || seen[d] {
				continue
			}
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}

// ApplyLoginShellPATH updates the process PATH from the user's login shell so
// every child process (git and its hooks, terminals, run configs) sees the
// same tools as in a terminal. It is a no-op on Windows or when DisableEnv is set.
func ApplyLoginShellPATH(timeout time.Duration) {
	if runtime.GOOS == "windows" || os.Getenv(DisableEnv) == "1" {
		return
	}
	shell := UserShell()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	p := LoginShellPATH(ctx, shell)
	if p == "" {
		return
	}
	_ = os.Setenv("PATH", MergePATH(p, os.Getenv("PATH")))
}

// UserShell returns the user's login shell: $SHELL, then the account's shell
// from Directory Services on macOS (launchd may not set $SHELL), then the
// first of /bin/zsh, /bin/bash and /bin/sh that exists. On Windows it is
// PowerShell 7 when installed, else Windows PowerShell, else cmd.
func UserShell() string {
	if runtime.GOOS == "windows" {
		return windowsShell(exec.LookPath, os.Getenv, fileExists)
	}
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	if runtime.GOOS == "darwin" {
		if u, err := user.Current(); err == nil && u.Username != "" {
			out, err := exec.Command("/usr/bin/dscl", ".", "-read", "/Users/"+u.Username, "UserShell").Output()
			if err == nil {
				if f := strings.Fields(string(out)); len(f) == 2 && strings.HasPrefix(f[1], "/") {
					return f[1]
				}
			}
		}
	}
	for _, cand := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "/bin/sh"
}

// windowsShell picks the default Windows shell. $SHELL is ignored there: Git Bash and MSYS
// set it to a Unix-style path (/usr/bin/bash) that Windows can't start.
func windowsShell(lookPath func(string) (string, error), getenv func(string) string, exists func(string) bool) string {
	if p, err := lookPath("pwsh.exe"); err == nil {
		return p
	}
	root := getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	if ps := root + `\System32\WindowsPowerShell\v1.0\powershell.exe`; exists(ps) {
		return ps
	}
	if c := getenv("ComSpec"); c != "" {
		return c
	}
	return root + `\System32\cmd.exe`
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}
