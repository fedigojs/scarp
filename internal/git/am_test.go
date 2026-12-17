package git

import (
	"strings"
	"testing"
)

// Igor's log (1.11.2): with `git am` stopped on a conflicting patch, Scarp showed the rebase
// banner and its Abort ran `git rebase --abort`, which git refuses ("It looks like 'git am' is
// in progress. Cannot rebase."), so the repository could not be brought back from the UI.

// amStopped returns a repository where `git am` stopped on a patch that conflicts with HEAD.
func amStopped(t *testing.T) (repo, before string) {
	t.Helper()
	isolateGitConfig(t)
	repo = initTestRepo(t)
	commitFile(t, repo, "a.txt", "base\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "other")
	commitFile(t, repo, "a.txt", "theirs\n", "theirs")
	patch := gitT(t, repo, "format-patch", "-1", "--stdout")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "a.txt", "ours\n", "ours")
	before = gitT(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "p.patch", patch+"\n")
	if _, _, err := runGit(repo, "", "am", "-3", "p.patch"); err == nil {
		t.Fatal("the patch should conflict")
	}
	if !amInProgress(repo) {
		t.Fatal("git am should be in progress")
	}
	return repo, before
}

func TestAbortWhileGitAmIsInProgress(t *testing.T) {
	repo, before := amStopped(t)
	if _, err := NewService().AbortOperation(repo); err != nil {
		t.Fatalf("abort failed: %v", err)
	}
	if st := detectRepoState(repo); st != "normal" {
		t.Fatalf("still %s after abort", st)
	}
	if got := gitT(t, repo, "rev-parse", "HEAD"); got != before {
		t.Fatal("abort did not restore HEAD")
	}
	assertFile(t, repo, "a.txt", "ours\n")
}

func TestAbortRebaseActionWhileGitAmIsInProgress(t *testing.T) {
	repo, _ := amStopped(t)
	if err := NewService().AbortRebase(repo); err != nil {
		t.Fatalf("abort failed: %v", err)
	}
	if st := detectRepoState(repo); st != "normal" {
		t.Fatalf("still %s after abort", st)
	}
}

func TestContinueAndSkipWhileGitAmIsInProgress(t *testing.T) {
	t.Run("continue", func(t *testing.T) {
		repo, _ := amStopped(t)
		writeFile(t, repo, "a.txt", "resolved\n")
		gitT(t, repo, "add", "a.txt")
		res, err := NewService().ContinueOperation(repo)
		if err != nil || res != "ok" {
			t.Fatalf("continue: %q, %v", res, err)
		}
		if got := gitT(t, repo, "log", "-1", "--format=%s"); !strings.Contains(got, "theirs") {
			t.Fatalf("the patch's commit should be on top, got %q", got)
		}
	})
	t.Run("skip", func(t *testing.T) {
		repo, before := amStopped(t)
		res, err := NewService().SkipOperation(repo)
		if err != nil || res != "ok" {
			t.Fatalf("skip: %q, %v", res, err)
		}
		if got := gitT(t, repo, "rev-parse", "HEAD"); got != before {
			t.Fatal("skip should leave HEAD where it was")
		}
	})
}
