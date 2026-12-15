package git

import (
	"os"
	"path/filepath"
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
