package git

import (
	"strings"
	"testing"
)

// cloneWithRemoteBranch makes a clone whose origin has branch "feat" one commit ahead of main.
func cloneWithRemoteBranch(t *testing.T) string {
	t.Helper()
	origin := initTestRepo(t)
	commitFile(t, origin, "a.txt", "a\n", "base")
	gitT(t, origin, "checkout", "-q", "-b", "feat")
	commitFile(t, origin, "f.txt", "f\n", "feat work")
	gitT(t, origin, "checkout", "-q", "main")

	clone := t.TempDir()
	gitT(t, clone, "clone", "-q", origin, ".")
	gitT(t, clone, "config", "user.name", "Scarp Tester")
	gitT(t, clone, "config", "user.email", "tester@scarp.dev")
	return clone
}

func currentBranch(t *testing.T, repo string) string {
	t.Helper()
	return strings.TrimSpace(gitT(t, repo, "rev-parse", "--abbrev-ref", "HEAD"))
}

func TestCheckoutRemoteBranchCreatesTrackingLocalBranch(t *testing.T) {
	repo := cloneWithRemoteBranch(t)
	if err := NewService().CheckoutBranch(repo, "origin/feat"); err != nil {
		t.Fatal(err)
	}
	if got := currentBranch(t, repo); got != "feat" {
		t.Fatalf("HEAD is %q, want the local branch feat (not a detached HEAD)", got)
	}
	if up := strings.TrimSpace(gitT(t, repo, "rev-parse", "--abbrev-ref", "feat@{upstream}")); up != "origin/feat" {
		t.Fatalf("feat tracks %q, want origin/feat", up)
	}
}

func TestCheckoutRemoteBranchReusesTrackingLocalBranch(t *testing.T) {
	repo := cloneWithRemoteBranch(t)
	gitT(t, repo, "checkout", "-q", "--track", "origin/feat")
	commitFile(t, repo, "local.txt", "l\n", "local work")
	localTip := strings.TrimSpace(gitT(t, repo, "rev-parse", "feat"))
	gitT(t, repo, "checkout", "-q", "main")

	if err := NewService().CheckoutBranch(repo, "origin/feat"); err != nil {
		t.Fatal(err)
	}
	if got := currentBranch(t, repo); got != "feat" {
		t.Fatalf("HEAD is %q, want feat", got)
	}
	if tip := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD")); tip != localTip {
		t.Fatal("checking out the remote branch moved the local branch and lost its commit")
	}
}

func TestCheckoutRemoteBranchRefusesUnrelatedLocalBranchOfSameName(t *testing.T) {
	repo := cloneWithRemoteBranch(t)
	gitT(t, repo, "branch", "feat", "main") // a local feat with no upstream
	before := strings.TrimSpace(gitT(t, repo, "rev-parse", "feat"))

	err := NewService().CheckoutBranch(repo, "origin/feat")
	if err == nil || !strings.Contains(err.Error(), "does not track") {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if got := currentBranch(t, repo); got != "main" {
		t.Fatalf("HEAD moved to %q", got)
	}
	if after := strings.TrimSpace(gitT(t, repo, "rev-parse", "feat")); after != before {
		t.Fatal("the unrelated local branch was changed")
	}
}

func TestCheckoutLocalBranchStillWorks(t *testing.T) {
	repo := cloneWithRemoteBranch(t)
	gitT(t, repo, "branch", "other")
	if err := NewService().CheckoutBranch(repo, "other"); err != nil {
		t.Fatal(err)
	}
	if got := currentBranch(t, repo); got != "other" {
		t.Fatalf("HEAD is %q", got)
	}
}
