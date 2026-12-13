package remote

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Saving a file on a server goes through `ssh host <command>` with the content on stdin. These
// tests put a fake ssh on PATH that runs the command locally, so the real remote script is
// exercised: a dropped connection must leave the old file intact, and hostile file names must
// never run as commands.

const fakeSSH = `#!/bin/sh
for a; do case "$a" in -O|-M) exit 0 ;; esac; done
for a; do last=$a; done
cd "${FAKE_SSH_HOME:-/}" || exit 1
if [ -n "$FAKE_SSH_DROP_AFTER" ]; then
  head -c "$FAKE_SSH_DROP_AFTER" | sh -c "$last"
  exit 255
fi
exec sh -c "$last"
`

func withFakeSSH(t *testing.T) *Service {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(fakeSSH), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := NewService()
	s.ctlDir = t.TempDir()
	return s
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWriteRemoteFileReplacesContentAndKeepsMode(t *testing.T) {
	s := withFakeSSH(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "deploy.sh")
	if err := os.WriteFile(p, []byte("old\n"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteRemoteFile("prod", p, "new content\n"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, p); got != "new content\n" {
		t.Fatalf("content = %q", got)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o750 {
		t.Fatalf("mode = %v, want 0750", st.Mode().Perm())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}

	// Empty content is a valid save, not a failed one.
	if _, err := s.WriteRemoteFile("prod", p, ""); err != nil || readFile(t, p) != "" {
		t.Fatalf("empty save: %v %q", err, readFile(t, p))
	}
}

func TestWriteRemoteFileDroppedConnectionKeepsOldFile(t *testing.T) {
	s := withFakeSSH(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "nginx.conf")
	old := strings.Repeat("server { listen 80; }\n", 100)
	if err := os.WriteFile(p, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_SSH_DROP_AFTER", "10")
	if _, err := s.WriteRemoteFile("prod", p, strings.Repeat("server { listen 443; }\n", 100)); err == nil {
		t.Fatal("a dropped connection must be reported")
	}
	if got := readFile(t, p); got != old {
		t.Fatalf("file damaged by an interrupted save: %d bytes left of %d", len(got), len(old))
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestWriteRemoteFileFollowsSymlink(t *testing.T) {
	s := withFakeSSH(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "real.env")
	link := filepath.Join(dir, "current.env")
	if err := os.WriteFile(target, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteRemoteFile("prod", link, "A=2\n"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("saving through a symlink replaced the link with a file")
	}
	if got := readFile(t, target); got != "A=2\n" {
		t.Fatalf("target = %q", got)
	}
}

func TestRemoteFileOpsNeverRunFileNamesAsCommands(t *testing.T) {
	s := withFakeSSH(t)
	dir := t.TempDir()
	t.Setenv("FAKE_SSH_HOME", dir) // where an injected relative command would land
	marker := filepath.Join(dir, "PWNED")
	for _, name := range []string{
		"a'; touch PWNED; '",
		"$(touch PWNED)",
		"`touch PWNED`",
		"x\ntouch PWNED",
		"-rf",
	} {
		p := filepath.Join(dir, name)
		if _, err := s.WriteRemoteFile("prod", p, "data"); err != nil {
			t.Fatalf("write %q: %v", name, err)
		}
		if got := readFile(t, p); got != "data" {
			t.Fatalf("%q: content %q", name, got)
		}
		if _, err := s.ReadRemoteFile("prod", p); err != nil {
			t.Fatalf("read %q: %v", name, err)
		}
		if err := s.RenameRemoteEntry("prod", p, p+".bak"); err != nil {
			t.Fatalf("rename %q: %v", name, err)
		}
		if err := s.DeleteRemoteEntry("prod", p+".bak"); err != nil {
			t.Fatalf("delete %q: %v", name, err)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("file name %q ran a command", name)
		}
	}
	if err := s.DeleteRemoteEntry("prod", "/"); err == nil {
		t.Fatal("deleting / must be refused")
	}
}

func TestWriteRemoteFileRefusesDirectory(t *testing.T) {
	s := withFakeSSH(t)
	dir := t.TempDir()
	if _, err := s.WriteRemoteFile("prod", dir, "x"); err == nil {
		t.Fatal("writing over a directory must fail")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("something was written into the directory: %v", entries)
	}
}
