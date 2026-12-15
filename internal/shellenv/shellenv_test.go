package shellenv

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestParseMarkedPATH(t *testing.T) {
	out := []byte("motd from .zshrc\n" + beginMarker + "\n/opt/homebrew/bin:/usr/bin\n" + endMarker + "\n")
	if got := parseMarkedPATH(out); got != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("got %q", got)
	}
	if got := parseMarkedPATH([]byte("no markers")); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestMergePATH(t *testing.T) {
	list := func(dirs ...string) string { return strings.Join(dirs, string(os.PathListSeparator)) }
	got := MergePATH(list("/opt/homebrew/bin", "/usr/bin"), list("/usr/bin", "/bin", "/custom"))
	want := list("/opt/homebrew/bin", "/usr/bin", "/bin", "/custom")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLoginShellPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	rc := "export PATH=/scarp/test/bin:$PATH\necho noise from rc\n"
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got := LoginShellPATH(ctx, "/bin/sh")
	if len(got) < len("/scarp/test/bin") || got[:len("/scarp/test/bin")] != "/scarp/test/bin" {
		t.Fatalf("got %q, want prefix /scarp/test/bin", got)
	}
}

func TestWindowsShellPrefersPowerShell(t *testing.T) {
	env := map[string]string{"SystemRoot": `C:\Windows`, "ComSpec": `C:\Windows\system32\cmd.exe`, "SHELL": "/usr/bin/bash"}
	getenv := func(k string) string { return env[k] }
	noPwsh := func(string) (string, error) { return "", errors.New("not found") }
	ps := `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`

	if got := windowsShell(func(string) (string, error) { return `C:\Program Files\PowerShell\7\pwsh.exe`, nil }, getenv, func(string) bool { return true }); got != `C:\Program Files\PowerShell\7\pwsh.exe` {
		t.Errorf("with pwsh installed got %q", got)
	}
	if got := windowsShell(noPwsh, getenv, func(p string) bool { return p == ps }); got != ps {
		t.Errorf("without pwsh got %q, want Windows PowerShell", got)
	}
	if got := windowsShell(noPwsh, getenv, func(string) bool { return false }); got != env["ComSpec"] {
		t.Errorf("without PowerShell got %q, want cmd", got)
	}
}
