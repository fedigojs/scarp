package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCountBehindCountsCommitsHeadDoesNotHave(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "a\n", "base")
	if _, err := runGitOK(repo, "branch", "dev"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGitOK(repo, "checkout", "-q", "-b", "feature"); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "f.txt", "f\n", "feature work")
	if _, err := runGitOK(repo, "checkout", "-q", "dev"); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "d1.txt", "1\n", "dev 1")
	commitFile(t, repo, "d2.txt", "2\n", "dev 2")
	if _, err := runGitOK(repo, "checkout", "-q", "feature"); err != nil {
		t.Fatal(err)
	}

	got, err := svc.CountBehind(repo, []string{"dev", "main", "no-such-branch", "--output=x", "main..dev", "dev"})
	if err != nil {
		t.Fatal(err)
	}
	want := []BehindCount{{Ref: "dev", Behind: 2}, {Ref: "main", Behind: 0}}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "x")); err == nil {
		t.Fatal("an option-like ref reached git")
	}
}

func TestCountBehindOutsideARepositoryIsEmpty(t *testing.T) {
	got, err := NewService().CountBehind(t.TempDir(), []string{"main"})
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestFastForwardLocalBranchMovesOnlyBehindBranches(t *testing.T) {
	repo := cloneWithRemoteBranch(t) // origin has main and feat
	gitT(t, repo, "checkout", "-q", "-b", "work")
	// origin/main gets a new commit that local main does not have.
	gitT(t, repo, "checkout", "-q", "--detach", "origin/main")
	commitFile(t, repo, "n.txt", "n\n", "new on main")
	newMain := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD"))
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", newMain)
	gitT(t, repo, "checkout", "-q", "work")
	svc := NewService()

	moved, err := svc.FastForwardLocalBranch(repo, "origin/main")
	if err != nil || !moved {
		t.Fatalf("moved=%v err=%v", moved, err)
	}
	if got := strings.TrimSpace(gitT(t, repo, "rev-parse", "main")); got != newMain {
		t.Fatalf("main is %s, want %s", got, newMain)
	}
	if cur := strings.TrimSpace(gitT(t, repo, "rev-parse", "--abbrev-ref", "HEAD")); cur != "work" {
		t.Fatalf("HEAD changed to %s", cur)
	}

	// A local branch with its own commits is never moved.
	gitT(t, repo, "branch", "feat", "origin/feat")
	gitT(t, repo, "checkout", "-q", "feat")
	commitFile(t, repo, "mine.txt", "m\n", "local only")
	mine := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD"))
	gitT(t, repo, "checkout", "-q", "work")
	if moved, err := svc.FastForwardLocalBranch(repo, "origin/feat"); err != nil || moved {
		t.Fatalf("diverged branch: moved=%v err=%v", moved, err)
	}
	if got := strings.TrimSpace(gitT(t, repo, "rev-parse", "feat")); got != mine {
		t.Fatal("a branch with local commits was moved")
	}

	// The current branch is left to Update.
	gitT(t, repo, "checkout", "-q", "main")
	gitT(t, repo, "reset", "-q", "--hard", "HEAD~1")
	if moved, _ := svc.FastForwardLocalBranch(repo, "origin/main"); moved {
		t.Fatal("the checked-out branch was moved behind git's back")
	}
}
