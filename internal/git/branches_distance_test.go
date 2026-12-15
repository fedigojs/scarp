package git

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// distanceRepo builds main with two commits, `merged` (behind main), and n branches that each
// carry i+1 commits main does not have.
func distanceRepo(t *testing.T, n int) string {
	t.Helper()
	repo := initTestRepo(t)
	commit := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := runGitOK(repo, "add", "-A"); err != nil {
			t.Fatal(err)
		}
		if _, err := runGitOK(repo, "commit", "-m", name); err != nil {
			t.Fatal(err)
		}
	}
	commit("base")
	if _, err := runGitOK(repo, "branch", "merged"); err != nil {
		t.Fatal(err)
	}
	commit("main2")
	for i := 0; i < n; i++ {
		b := fmt.Sprintf("feature-%d", i)
		if _, err := runGitOK(repo, "checkout", "-q", "-b", b, "main"); err != nil {
			t.Fatal(err)
		}
		for j := 0; j <= i; j++ {
			commit(fmt.Sprintf("%s-%d", b, j))
		}
	}
	if _, err := runGitOK(repo, "checkout", "-q", "main"); err != nil {
		t.Fatal(err)
	}
	return repo
}

// GetBranches runs on every git refresh. It used to start one `git rev-list` per unmerged
// branch, so a repository with twenty branches forked twenty git processes per refresh and
// kept the UI waiting. The number of processes must not grow with the number of branches.
func TestGetBranchesProcessCountDoesNotGrowWithBranches(t *testing.T) {
	repo := distanceRepo(t, 8)
	before := gitProcesses.Load()
	if _, err := NewService().GetBranches(repo); err != nil {
		t.Fatal(err)
	}
	if got := gitProcesses.Load() - before; got > 3 {
		t.Fatalf("GetBranches started %d git processes for 8 unmerged branches, want at most 3", got)
	}
}

// The one-process path and the per-branch fallback (a git without %(ahead-behind)) must
// report the same distances and merged flags.
func TestGetBranchesDistanceMatchesFallback(t *testing.T) {
	repo := distanceRepo(t, 3)
	svc := NewService()
	fast, err := svc.GetBranches(repo)
	if err != nil {
		t.Fatal(err)
	}

	old := branchDistanceField
	branchDistanceField = "%(no-such-field)"
	t.Cleanup(func() { branchDistanceField = old })
	slow, err := svc.GetBranches(repo)
	if err != nil {
		t.Fatalf("fallback failed: %v", err)
	}

	if len(fast) != len(slow) || len(fast) != 5 {
		t.Fatalf("branch lists differ: fast=%+v slow=%+v", fast, slow)
	}
	byName := map[string]BranchInfo{}
	for _, b := range slow {
		byName[b.Name] = b
	}
	for _, b := range fast {
		s := byName[b.Name]
		if b.AheadOfHead != s.AheadOfHead || b.MergedIntoHead != s.MergedIntoHead || b.IsCurrent != s.IsCurrent {
			t.Errorf("%s: fast {ahead %d merged %v} != fallback {ahead %d merged %v}",
				b.Name, b.AheadOfHead, b.MergedIntoHead, s.AheadOfHead, s.MergedIntoHead)
		}
	}
	want := map[string]struct {
		ahead  int
		merged bool
	}{
		"main":      {0, true},
		"merged":    {0, true},
		"feature-0": {1, false},
		"feature-1": {2, false},
		"feature-2": {3, false},
	}
	for _, b := range fast {
		w := want[b.Name]
		if b.AheadOfHead != w.ahead || b.MergedIntoHead != w.merged {
			t.Errorf("%s: got ahead %d merged %v, want ahead %d merged %v",
				b.Name, b.AheadOfHead, b.MergedIntoHead, w.ahead, w.merged)
		}
	}
}
