package git

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Operations that did nothing used to report success ("Merge Successful", "Changes Stashed",
// "Cherry-Pick Successful"), or left the repository half-way through an operation.

func TestMergeAlreadyUpToDateIsNotReportedAsMerged(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "1\n", "base")
	gitT(t, repo, "branch", "feat")
	commitFile(t, repo, "b.txt", "2\n", "main only")

	res, err := svc.MergeBranch(repo, "feat")
	if err != nil || res != ResultUpToDate {
		t.Fatalf("merge of a branch already in main: %q %v", res, err)
	}
	gitT(t, repo, "checkout", "-q", "feat")
	commitFile(t, repo, "c.txt", "3\n", "feat change")
	gitT(t, repo, "checkout", "-q", "main")
	if res, err := svc.MergeBranch(repo, "feat"); err != nil || res != "merged" {
		t.Fatalf("real merge: %q %v", res, err)
	}
}

func TestCherryPickOfCommitsAlreadyOnBranch(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "1\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	dup := commitFile(t, repo, "b.txt", "b\n", "add b")
	fresh := commitFile(t, repo, "c.txt", "c\n", "add c")
	gitT(t, repo, "checkout", "-q", "main")
	gitT(t, repo, "cherry-pick", dup) // "add b" is already on main

	head := gitT(t, repo, "rev-parse", "HEAD")
	res, err := svc.CherryPick(repo, dup)
	if err != nil || res != ResultAlreadyApplied {
		t.Fatalf("single: %q %v", res, err)
	}
	if detectRepoState(repo) != "normal" || gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatalf("repo changed or left in %s", detectRepoState(repo))
	}

	res, err = svc.CherryPickCommits(repo, []string{dup, fresh})
	if err != nil || !strings.Contains(res, "1 already on this branch") {
		t.Fatalf("multi: %q %v", res, err)
	}
	if detectRepoState(repo) != "normal" {
		t.Fatalf("repo left in %s", detectRepoState(repo))
	}
	assertFile(t, repo, "c.txt", "c\n")

	if res, err := svc.CherryPickCommits(repo, []string{dup}); err != nil || res != ResultAlreadyApplied {
		t.Fatalf("multi, all applied: %q %v", res, err)
	}
}

func TestStashWithNothingToSaveFails(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "1\n", "base")
	writeFile(t, repo, "new.txt", "untracked\n")

	err := svc.StashSaveOptions(repo, "wip", false, false, nil)
	if err == nil || !strings.Contains(err.Error(), "untracked") {
		t.Fatalf("only untracked files, untracked off: %v", err)
	}
	if err := svc.StashSave(repo, "wip", false); err == nil {
		t.Fatal("StashSave reported success with nothing stashed")
	}
	if err := svc.StashSaveOptions(repo, "wip", true, false, nil); err != nil {
		t.Fatalf("with untracked: %v", err)
	}
	assertNoFile(t, repo, "new.txt")
}

// Switching branches with only a dirty submodule: git stash saves nothing, and when the
// checkout then failed, the "put the changes back" pop applied an older, unrelated stash.
func TestStashAndCheckoutNeverPopsAnUnrelatedStash(t *testing.T) {
	sub := initTestRepo(t)
	commitFile(t, sub, "s.txt", "s\n", "sub")
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "1\n", "base")
	c := exec.Command("git", "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	c.Dir = repo
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("submodule add: %s", out)
	}
	gitT(t, repo, "commit", "-qm", "add submodule")
	// An older stash entry the user keeps.
	writeFile(t, repo, "a.txt", "old work\n")
	gitT(t, repo, "stash", "push", "-m", "older work")
	writeFile(t, repo, filepath.Join("sub", "s.txt"), "dirty\n")

	if _, err := svc.StashAndCheckout(repo, "no-such-branch"); err == nil {
		t.Fatal("checkout of a missing branch succeeded")
	}
	if got := gitT(t, repo, "stash", "list"); !strings.Contains(got, "older work") {
		t.Fatalf("older stash was popped: %q", got)
	}
	assertFile(t, repo, "a.txt", "1\n")
}
