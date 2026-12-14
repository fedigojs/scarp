package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sideBranchRepo: main has base -> main work; branch "side" has base -> side work.
func sideBranchRepo(t *testing.T) (repo, side string) {
	t.Helper()
	repo = initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "side")
	side = commitFile(t, repo, "side.txt", "s\n", "side work")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "b.txt", "b\n", "main work")
	return repo, side
}

// Regression: Drop Commit on another branch's commit (Git Log in "All" mode) replayed the
// branch unchanged and reported success, so the commit seemed to survive the drop.
func TestDropCommitRefusesCommitFromAnotherBranch(t *testing.T) {
	repo, side := sideBranchRepo(t)
	head := gitT(t, repo, "rev-parse", "HEAD")

	_, err := NewService().DropCommit(repo, side)
	if err == nil || !strings.Contains(err.Error(), "not on main") {
		t.Fatalf("want a 'not on main' error, got %v", err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("refused drop rewrote main")
	}
}

func TestRewordCommitRefusesCommitFromAnotherBranch(t *testing.T) {
	repo, side := sideBranchRepo(t)
	commitFile(t, repo, "c.txt", "c\n", "more main work") // so side is not HEAD

	if _, err := NewService().RewordCommit(repo, side, "renamed"); err == nil {
		t.Fatal("rewording another branch's commit must fail")
	}
	if got := gitT(t, repo, "log", "-1", "--format=%s", "side"); got != "side work" {
		t.Fatalf("side branch changed: %q", got)
	}
}

// Regression: with one commit from the branch and one from elsewhere selected, only part of
// the selection was dropped and the result still said "ok".
func TestDropCommitsRefusesMixedSelection(t *testing.T) {
	repo, side := sideBranchRepo(t)
	own := commitFile(t, repo, "c.txt", "c\n", "own")
	head := gitT(t, repo, "rev-parse", "HEAD")

	if _, err := NewService().DropCommits(repo, []string{own, side}); err == nil {
		t.Fatal("selection with another branch's commit must fail")
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("refused drop rewrote main")
	}
}

// Regression: a commit that came in through a merge put the merge commit itself into the
// rebase todo; git stopped on it and Scarp reported "conflicts" with the repo left mid-rebase.
func TestDropCommitRefusesHistoryWithMerges(t *testing.T) {
	repo, side := sideBranchRepo(t)
	gitT(t, repo, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	commitFile(t, repo, "c.txt", "c\n", "after merge")
	head := gitT(t, repo, "rev-parse", "HEAD")

	_, err := NewService().DropCommit(repo, side)
	if err == nil || !strings.Contains(err.Error(), "merge commits") {
		t.Fatalf("want a merge-commits error, got %v", err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("refused drop rewrote main")
	}
	if state := detectRepoState(repo); state != "normal" {
		t.Fatalf("repo left in state %q", state)
	}
}

// The log file must show what Scarp asked git to do and how it ended, including failures:
// that is what it is for.
func TestCommandLogRecordsRebaseTodoAndFailures(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "logs", "git.log")
	SetCommandLogFile(logPath)
	t.Cleanup(func() { SetCommandLogFile("") })

	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "a\n", "one")
	drop := commitFile(t, repo, "b.txt", "b\n", "two")
	commitFile(t, repo, "c.txt", "c\n", "three")
	if _, err := svc.DropCommit(repo, drop); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckoutBranch(repo, "no-such-branch"); err == nil {
		t.Fatal("checkout of a missing branch should fail")
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	log := string(data)
	for _, want := range []string{
		"git rebase -i --autostash",
		"drop " + drop,
		"== Drop Commit: ok, HEAD",
		"git checkout no-such-branch  -> exit 1",
		"stderr:",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	// The rebase must reach the Git Console as well, not only the file.
	found := false
	for _, e := range svc.GetConsoleLog() {
		if strings.HasPrefix(e.Command, "git rebase -i") && e.Repo == repo {
			found = true
		}
	}
	if !found {
		t.Error("interactive rebase is missing from the Git Console")
	}
}

func TestCommandLogWarnsWhenSuccessChangedNothing(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "git.log")
	SetCommandLogFile(logPath)
	t.Cleanup(func() { SetCommandLogFile("") })

	logOperation("/repo", "Drop Commit", "abc1234567", "abc1234567", "ok", nil)
	data, _ := os.ReadFile(logPath)
	if !strings.Contains(string(data), "WARNING: reported success but HEAD did not move") {
		t.Fatalf("no warning in log:\n%s", data)
	}
}
