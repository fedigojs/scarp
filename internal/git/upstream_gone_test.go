package git

import (
	"strings"
	"testing"
)

// Igor's log (1.12.2): updating a branch whose remote branch had been deleted (its pull request
// was merged) failed with git's bare "couldn't find remote ref refs/heads/cencus/estimate".
// The update must say what happened, and unsetting the upstream must leave the commits alone.
func TestUpdateBranchWhoseRemoteBranchWasDeleted(t *testing.T) {
	setup := func(t *testing.T) (repo string) {
		repo, teammate, _ := pushedPair(t)
		gitT(t, repo, "checkout", "-q", "-b", "cencus/estimate")
		commitFile(t, repo, "est.txt", "e\n", "estimate")
		gitT(t, repo, "push", "-q", "-u", "origin", "cencus/estimate")
		gitT(t, teammate, "push", "-q", "origin", "--delete", "cencus/estimate")
		return repo
	}
	svc := NewService()

	for _, strategy := range []string{StrategyFFOnly, "merge", "rebase"} {
		t.Run("checked out, "+strategy, func(t *testing.T) {
			repo := setup(t)
			_, err := svc.UpdateBranch(repo, "", strategy, true)
			if err == nil || !strings.Contains(err.Error(), UpstreamGoneMarker) ||
				!strings.Contains(err.Error(), "origin/cencus/estimate") {
				t.Fatalf("want a deleted-remote-branch explanation, got %v", err)
			}
		})
	}

	t.Run("not checked out", func(t *testing.T) {
		repo := setup(t)
		gitT(t, repo, "checkout", "-q", "main")
		_, err := svc.UpdateBranch(repo, "cencus/estimate", StrategyFFOnly, true)
		if err == nil || !strings.Contains(err.Error(), UpstreamGoneMarker) {
			t.Fatalf("want a deleted-remote-branch explanation, got %v", err)
		}

		tip := gitT(t, repo, "rev-parse", "cencus/estimate")
		if err := svc.UnsetUpstream(repo, "cencus/estimate"); err != nil {
			t.Fatal(err)
		}
		if out, _, err := runGit(repo, "", "config", "branch.cencus/estimate.merge"); err == nil {
			t.Fatalf("upstream still set: %q", out)
		}
		if got := gitT(t, repo, "rev-parse", "cencus/estimate"); got != tip {
			t.Fatal("unsetting the upstream moved the branch")
		}
	})
}
