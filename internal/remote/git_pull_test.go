package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"scarp/internal/git"
)

func gitR(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// "Update (merge)" on a server repository must merge even when the server's git config says
// pull.rebase=true. Before the fix a bare `git pull` was sent, which rebased instead.
func TestRemoteGitPullMergeIgnoresServerPullRebase(t *testing.T) {
	s := withFakeSSH(t)
	empty := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	newRepo := func() string {
		d := t.TempDir()
		gitR(t, d, "init", "-q", "-b", "main")
		gitR(t, d, "config", "user.name", "T")
		gitR(t, d, "config", "user.email", "t@example.com")
		gitR(t, d, "config", "commit.gpgsign", "false")
		return d
	}
	commit := func(dir, name, msg string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(msg+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitR(t, dir, "add", name)
		gitR(t, dir, "commit", "-q", "-m", msg)
	}

	bare := t.TempDir()
	gitR(t, bare, "init", "-q", "--bare", "-b", "main")
	server := newRepo()
	gitR(t, server, "remote", "add", "origin", bare)
	commit(server, "base.txt", "base")
	gitR(t, server, "push", "-q", "-u", "origin", "main")
	other := newRepo()
	gitR(t, other, "remote", "add", "origin", bare)
	gitR(t, other, "pull", "-q", "origin", "main")
	commit(other, "remote.txt", "remote work")
	gitR(t, other, "push", "-q", "origin", "main")
	commit(server, "local.txt", "server work")
	gitR(t, server, "config", "pull.rebase", "true")

	if _, err := s.RemoteGitPull("srv", server, "merge"); err != nil {
		t.Fatal(err)
	}
	if parents := strings.Fields(gitR(t, server, "log", "-1", "--format=%P")); len(parents) != 2 {
		t.Fatalf("want a merge commit, got parents %v", parents)
	}
}

// "Update (Fast-forward Only)" on a server whose branch diverged must refuse, report
// git.ResultDiverged and leave the server checkout as it was.
func TestRemoteGitPullFastForwardOnlyRefusesOnDiverged(t *testing.T) {
	s := withFakeSSH(t)
	empty := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	newRepo := func() string {
		d := t.TempDir()
		gitR(t, d, "init", "-q", "-b", "main")
		gitR(t, d, "config", "user.name", "T")
		gitR(t, d, "config", "user.email", "t@example.com")
		gitR(t, d, "config", "commit.gpgsign", "false")
		return d
	}
	commit := func(dir, name, msg string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(msg+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitR(t, dir, "add", name)
		gitR(t, dir, "commit", "-q", "-m", msg)
	}

	bare := t.TempDir()
	gitR(t, bare, "init", "-q", "--bare", "-b", "main")
	server := newRepo()
	gitR(t, server, "remote", "add", "origin", bare)
	commit(server, "base.txt", "base")
	gitR(t, server, "push", "-q", "-u", "origin", "main")
	other := newRepo()
	gitR(t, other, "remote", "add", "origin", bare)
	gitR(t, other, "pull", "-q", "origin", "main")
	commit(other, "remote.txt", "remote work")
	gitR(t, other, "push", "-q", "origin", "main")
	commit(server, "local.txt", "server work")
	head := gitR(t, server, "rev-parse", "HEAD")

	res, err := s.RemoteGitPull("srv", server, git.StrategyFFOnly)
	if err != nil {
		t.Fatal(err)
	}
	if res != git.ResultDiverged {
		t.Fatalf("want %q, got %q", git.ResultDiverged, res)
	}
	if got := gitR(t, server, "rev-parse", "HEAD"); got != head {
		t.Fatalf("HEAD moved %s -> %s", head, got)
	}
	if _, err := os.Stat(filepath.Join(server, "remote.txt")); !os.IsNotExist(err) {
		t.Fatal("remote.txt must not appear")
	}
}
