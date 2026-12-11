package shellenv

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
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
	got := MergePATH("/opt/homebrew/bin:/usr/bin", "/usr/bin:/bin:/custom")
	want := "/opt/homebrew/bin:/usr/bin:/bin:/custom"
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
