package terminal

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"scarp/internal/shellenv"
)

// etcShells lists the login shells installed on the system.
const etcShells = "/etc/shells"

// Package-manager shells that are often missing from /etc/shells.
var extraShellCandidates = []string{
	"/opt/homebrew/bin/bash", "/opt/homebrew/bin/zsh", "/opt/homebrew/bin/fish", "/opt/homebrew/bin/nu",
	"/usr/local/bin/bash", "/usr/local/bin/zsh", "/usr/local/bin/fish", "/usr/local/bin/nu",
}

// ShellOptions is what Settings → Terminal offers in its shell picker.
type ShellOptions struct {
	SystemDefault string   `json:"systemDefault"` // shell used when no shell is chosen
	Available     []string `json:"available"`     // shells found on this machine
}

// SetShellPreference sets where s reads the shell chosen in Settings. pref is called for
// every new session, so a change applies to the next tab. It is a plain function, not a
// method, so Wails doesn't expose it to the frontend.
func SetShellPreference(s *Service, pref func() string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shellPref = pref
}

// GetShellOptions returns the system default shell and the shells installed on this machine.
func (s *Service) GetShellOptions() ShellOptions {
	data, _ := os.ReadFile(etcShells)
	return ShellOptions{
		SystemDefault: shellenv.UserShell(),
		Available:     availableShells(data, extraShellCandidates),
	}
}

// CheckShell returns why path can't be used as the terminal shell, or "" when it can.
func (s *Service) CheckShell(path string) string {
	if err := checkShell(path); err != nil {
		return err.Error()
	}
	return ""
}

// resolveShell returns the shell for a new session: the one chosen in Settings when it is
// usable, else the system default together with a warning for the user.
func (s *Service) resolveShell() (shell, warning string) {
	s.mu.Lock()
	pref := s.shellPref
	s.mu.Unlock()
	system := shellenv.UserShell()
	if pref == nil {
		return system, ""
	}
	chosen := strings.TrimSpace(pref())
	if chosen == "" {
		return system, ""
	}
	if err := checkShell(chosen); err != nil {
		return system, fmt.Sprintf("Shell %s can't be used: %v. Using the system default %s.", chosen, err, system)
	}
	return chosen, ""
}

// checkShell reports whether path is an absolute path to an executable file.
func checkShell(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("no path given")
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("path must be absolute")
	}
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("file not found")
		}
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("path is a folder")
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("file is not executable")
	}
	return nil
}

// availableShells returns the usable shells from an /etc/shells file followed by the usable
// extra candidates, without repeats.
func availableShells(etc []byte, extra []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		if seen[p] || checkShell(p) != nil {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	sc := bufio.NewScanner(bytes.NewReader(etc))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		if line = strings.TrimSpace(line); line != "" {
			add(line)
		}
	}
	for _, p := range extra {
		add(p)
	}
	return out
}
