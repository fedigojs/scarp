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

func enabled() bool {
	return runtime.GOOS != "windows" && os.Getenv(DisableEnv) != "1"
}

func loginPATH(timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return LoginShellPATH(ctx, UserShell())
}

// Start loads the login shell's PATH in the background and returns a channel closed once it
// is in the process environment. When cacheFile holds the PATH saved by the previous run,
// that PATH is applied at once and cached is true: the caller need not wait for the shell,
// which takes most of a second with a typical zsh setup. The fresh PATH then replaces it
// and is saved for the next start. Both are merged with the PATH the process started with,
// so a directory taken out of the shell's setup does not linger.
func Start(cacheFile string, timeout time.Duration) (ready <-chan struct{}, cached bool) {
	return start(cacheFile, func() string { return loginPATH(timeout) })
}

func start(cacheFile string, lookup func() string) (<-chan struct{}, bool) {
	done := make(chan struct{})
	if !enabled() {
		close(done)
		return done, false
	}
	base := os.Getenv("PATH")
	cached := false
	if p := readCachedPATH(cacheFile); p != "" {
		_ = os.Setenv("PATH", MergePATH(p, base))
		cached = true
	}
	go func() {
		defer close(done)
		p := lookup()
		if p == "" {
			return
		}
		_ = os.Setenv("PATH", MergePATH(p, base))
		writeCachedPATH(cacheFile, p)
	}()
	return done, cached
}

// CacheFile is where Start keeps the login shell's PATH between runs ("" when the OS has
// no cache folder).
func CacheFile() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "scarp", "login-shell-path")
}

func readCachedPATH(file string) string {
	if file == "" {
		return ""
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func writeCachedPATH(file, p string) {
	if file == "" || readCachedPATH(file) == p {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, []byte(p+"\n"), 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
	}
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
