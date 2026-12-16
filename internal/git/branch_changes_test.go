package git

import (
	"path/filepath"
	"slices"
	"testing"
)

// The branch's own commits, its uncommitted and untracked files count; what main got after the
// branch left it does not (comparing with main's tip would list those as changes too).
func TestBranchChangedFilesSinceMergeBase(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "base.txt", "1\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "feat.txt", "1\n", "feat")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "main_only.txt", "1\n", "main moves on")
	gitT(t, repo, "checkout", "-q", "feat")
	writeFile(t, repo, "base.txt", "2\n")
	writeFile(t, repo, "new.txt", "1\n")

	svc := NewService()
	got, err := svc.BranchChangedFiles(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Base != "main" {
		t.Fatalf("base = %q, want main", got.Base)
	}
	var rel []string
	for _, f := range got.Files {
		r, _ := filepath.Rel(repo, f)
		rel = append(rel, r)
	}
	slices.Sort(rel)
	if want := []string{"base.txt", "feat.txt", "new.txt"}; !slices.Equal(rel, want) {
		t.Fatalf("files = %v, want %v", rel, want)
	}

	// The remote's default branch wins over a local main when there is one.
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	gitT(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	if got, err = svc.BranchChangedFiles(repo, ""); err != nil || got.Base != "origin/main" {
		t.Fatalf("origin/HEAD: %+v, %v", got, err)
	}

	// A ref that looks like an option is refused, not passed to git.
	if _, err := svc.BranchChangedFiles(repo, "--output=/tmp/x"); err == nil {
		t.Fatal("an option-like base must be refused")
	}
	if _, err := svc.BranchChangedFiles(repo, "nope"); err == nil {
		t.Fatal("an unknown base must fail")
	}
}
