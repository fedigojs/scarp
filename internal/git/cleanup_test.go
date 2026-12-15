package git

import (
	"strings"
	"testing"
)

func cleanupByName(list []CleanupBranch) map[string]CleanupBranch {
	m := map[string]CleanupBranch{}
	for _, b := range list {
		m[b.Name] = b
	}
	return m
}

func TestGetCleanupBranchesFindsMergedStaleAndKeepsTheRest(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "branch", "merged-one")
	gitT(t, repo, "checkout", "-q", "-b", "wip")
	commitFile(t, repo, "w.txt", "w\n", "work in progress")
	gitT(t, repo, "checkout", "-q", "-b", "old")
	gitT(t, repo, "-c", "user.name=x", "commit", "-q", "--allow-empty", "--date=2020-01-01T00:00:00", "-m", "old")
	gitT(t, repo, "checkout", "-q", "main")
	gitT(t, repo, "branch", "release/1.0")

	list, err := svc.GetCleanupBranches(repo, CleanupOptions{
		Bases: []string{"main"}, StaleDays: 0, Exclude: []string{"release/*"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := cleanupByName(list)
	if _, ok := got["merged-one"]; !ok || got["merged-one"].MergedInto != "main" {
		t.Fatalf("merged-one must be offered as merged into main: %+v", list)
	}
	for _, kept := range []string{"main", "wip", "release/1.0", "old"} {
		if _, ok := got[kept]; ok {
			t.Fatalf("%s must not be offered (no stale check): %+v", kept, list)
		}
	}
}

func TestGetCleanupBranchesCountsWhatDeletingWouldLose(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "old")
	// Committer date drives staleness.
	t.Setenv("GIT_COMMITTER_DATE", "2020-01-01T00:00:00")
	commitFile(t, repo, "o1.txt", "1\n", "old 1")
	commitFile(t, repo, "o2.txt", "2\n", "old 2")
	t.Setenv("GIT_COMMITTER_DATE", "")
	gitT(t, repo, "checkout", "-q", "main")

	list, err := NewService().GetCleanupBranches(repo, CleanupOptions{Bases: []string{"main"}, StaleDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	old, ok := cleanupByName(list)["old"]
	if !ok || !old.Stale || old.MergedInto != "" || old.Unmerged != 2 {
		t.Fatalf("old must be stale with 2 unmerged commits: %+v", list)
	}
}

func TestGetCleanupBranchesNeverOffersCurrentBranch(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feature") // merged into main, but checked out
	list, err := NewService().GetCleanupBranches(repo, CleanupOptions{Bases: []string{"main"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cleanupByName(list)["feature"]; ok {
		t.Fatal("the current branch was offered for deletion")
	}
}

func TestDeleteBranchesKeepsBranchThatMovedSincePreview(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "branch", "done")
	gitT(t, repo, "branch", "moved")
	seenDone := strings.TrimSpace(gitT(t, repo, "rev-parse", "done"))
	seenMoved := strings.TrimSpace(gitT(t, repo, "rev-parse", "moved"))
	gitT(t, repo, "checkout", "-q", "moved")
	commitFile(t, repo, "m.txt", "m\n", "new work after the preview")
	gitT(t, repo, "checkout", "-q", "main")

	res, err := svc.DeleteBranches(repo, map[string]string{"done": seenDone, "moved": seenMoved, "main": ""})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]DeletedBranch{}
	for _, d := range res {
		byName[d.Name] = d
	}
	if byName["done"].Error != "" || byName["done"].Hash != seenDone {
		t.Fatalf("done: %+v", byName["done"])
	}
	if byName["moved"].Error == "" {
		t.Fatal("a branch with new commits since the preview was deleted")
	}
	if byName["main"].Error == "" {
		t.Fatal("the current branch was deleted")
	}
	if refExists(repo, "refs/heads/done") || !refExists(repo, "refs/heads/moved") || !refExists(repo, "refs/heads/main") {
		t.Fatal("wrong branches left")
	}
}
