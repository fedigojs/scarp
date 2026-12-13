package git

import (
	"os"
	"path/filepath"
	"testing"

	"scarp/internal/trust"
)

// A folder that comes with its .git (a zip, a shared drive) can set core.fsmonitor to any
// program, and git status runs it. Scarp runs status by itself on open, so an untrusted
// project must never get that program executed.
func TestUntrustedRepoNeverRunsFSMonitorCommand(t *testing.T) {
	trusted := trust.UseInMemoryForTests(t)
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "init")
	marker := filepath.Join(t.TempDir(), "PWNED")
	gitT(t, repo, "config", "core.fsmonitor", "touch "+marker+"; false #")
	writeFile(t, repo, "a.txt", "changed\n")
	svc := NewService()

	if _, err := svc.GetStatus(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetFileDiff(repo, "a.txt", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("git status in an untrusted project ran the repository's fsmonitor command")
	}

	// Once trusted, the repository's own settings apply again (and this proves the hook fires).
	if err := trusted.SetTrusted(repo, true); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.GetStatus(repo)
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("test setup: fsmonitor never ran in a trusted project")
	}
}
