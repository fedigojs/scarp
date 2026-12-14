//go:build !windows

package terminal

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeExec(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckShell(t *testing.T) {
	dir := t.TempDir()
	good := writeExec(t, dir, "good", 0o755)
	plain := writeExec(t, dir, "plain", 0o644)
	cases := map[string]bool{
		good:                          true,
		plain:                         false,
		dir:                           false,
		filepath.Join(dir, "missing"): false,
		"fish":                        false,
		"":                            false,
	}
	for path, ok := range cases {
		if err := checkShell(path); (err == nil) != ok {
			t.Errorf("checkShell(%q) = %v, want ok=%v", path, err, ok)
		}
	}
}

func TestAvailableShells(t *testing.T) {
	dir := t.TempDir()
	a := writeExec(t, dir, "a", 0o755)
	b := writeExec(t, dir, "b", 0o755)
	extra := writeExec(t, dir, "extra", 0o755)
	etc := "# comment\n" + a + "\n\n  " + b + "  # trailing\n" + filepath.Join(dir, "gone") + "\n" + a + "\n"
	got := availableShells([]byte(etc), []string{b, extra, filepath.Join(dir, "nope")})
	want := []string{a, b, extra}
	if !slices.Equal(got, want) {
		t.Fatalf("availableShells = %v, want %v", got, want)
	}
}

func TestResolveShell(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	custom := writeExec(t, dir, "myshell", 0o755)
	s := NewService()

	if sh, warn := s.resolveShell(); sh != "/bin/sh" || warn != "" {
		t.Fatalf("no preference: got %q %q", sh, warn)
	}
	pref := ""
	SetShellPreference(s, func() string { return pref })
	if sh, warn := s.resolveShell(); sh != "/bin/sh" || warn != "" {
		t.Fatalf("system default: got %q %q", sh, warn)
	}
	pref = custom
	if sh, warn := s.resolveShell(); sh != custom || warn != "" {
		t.Fatalf("custom shell: got %q %q", sh, warn)
	}
	pref = filepath.Join(dir, "missing")
	sh, warn := s.resolveShell()
	if sh != "/bin/sh" || !strings.Contains(warn, "missing") || !strings.Contains(warn, "/bin/sh") {
		t.Fatalf("missing shell must fall back with a warning: got %q %q", sh, warn)
	}
}

func TestCreateSessionFallsBackWithWarning(t *testing.T) {
	isolateShell(t)
	s := NewService()
	defer s.CloseAll()
	s.setEmitters(func(DataEvent) {}, func(ExitEvent) {})
	SetShellPreference(s, func() string { return "/nonexistent/shell" })
	info, err := s.CreateSession(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if info.Shell != "/bin/sh" || info.Warning == "" {
		t.Fatalf("expected fallback to /bin/sh with a warning, got %+v", info)
	}
}
