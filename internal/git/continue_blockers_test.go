package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"scarp/internal/trust"
)

// stoppedRebase returns a repository whose rebase of "feature" onto main stopped on a conflict
// in c.txt that is already resolved and staged. extra adds more changes to either commit.
func stoppedRebase(t *testing.T, extra func(repo, branch string)) string {
	t.Helper()
	isolateGitConfig(t)
	repo := initTestRepo(t)
	commitFile(t, repo, "keep.txt", "keep\n", "keep")
	commitFile(t, repo, "c.txt", "base\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feature")
	for _, b := range []string{"feature", "main"} {
		gitT(t, repo, "checkout", "-q", b)
		writeFile(t, repo, "c.txt", b+"\n")
		if extra != nil {
			extra(repo, b)
		}
		gitT(t, repo, "add", "-A")
		gitT(t, repo, "commit", "-q", "-m", b+" work")
	}
	gitT(t, repo, "checkout", "-q", "feature")
	if _, _, err := runGit(repo, "", "rebase", "main"); err == nil {
		t.Fatal("the rebase must stop on a conflict")
	}
	writeFile(t, repo, "c.txt", "resolved\n")
	gitT(t, repo, "add", "c.txt")
	return repo
}

// Git refuses with "You must edit all merge conflicts" although none is left; the user must
// learn which file it is, and nothing may be staged or lost by asking.
func TestContinueNamesUnstagedFiles(t *testing.T) {
	repo := stoppedRebase(t, nil)
	writeFile(t, repo, "keep.txt", "edited\n")
	svc := NewService()

	res, err := svc.ContinueOperation(repo)
	if err != nil || res != ResultUnstaged {
		t.Fatalf("res=%q err=%v, want %q", res, err, ResultUnstaged)
	}
	b, err := svc.GetContinueBlockers(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b.Unstaged, []string{"keep.txt"}) || len(b.NameClashes) != 0 {
		t.Fatalf("blockers = %+v", b)
	}
	assertFile(t, repo, "keep.txt", "edited\n")

	if err := svc.StageFiles(repo, b.Unstaged); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.ContinueOperation(repo); err != nil || res != "ok" {
		t.Fatalf("after staging: res=%q err=%v", res, err)
	}
}

// A failing commit hook (rebase runs prepare-commit-msg, not pre-commit) that also leaves changed files must not be reported as "unstaged
// files": its own message is what the user has to fix.
func TestContinueShowsHookErrorNotUnstagedFiles(t *testing.T) {
	repo := stoppedRebase(t, nil)
	if err := trust.UseInMemoryForTests(t).SetTrusted(repo, true); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(repo, ".git", "hooks", "prepare-commit-msg")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho formatted > keep.txt\necho hook refused >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := NewService().ContinueOperation(repo)
	if err == nil || !strings.Contains(err.Error(), "hook refused") {
		t.Fatalf("res=%q err=%v, want the hook's message", res, err)
	}
}

// clashingRebase is a stopped rebase where main adds t/note.md and feature adds t/NOTE.md.
// On a case-sensitive disk (Linux) a hard link stands in for the one file both names share.
func clashingRebase(t *testing.T) string {
	t.Helper()
	repo := stoppedRebase(t, func(repo, branch string) {
		name := map[string]string{"main": "t/note.md", "feature": "t/NOTE.md"}[branch]
		if err := os.MkdirAll(filepath.Join(repo, "t"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, repo, name, "from "+branch+"\n")
	})
	lower, upper := filepath.Join(repo, "t/note.md"), filepath.Join(repo, "t/NOTE.md")
	a, errA := os.Stat(lower)
	b, errB := os.Stat(upper)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	if !os.SameFile(a, b) {
		if err := os.Remove(lower); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(upper, lower); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func trackedNotes(t *testing.T, repo, rev string) string {
	t.Helper()
	return gitT(t, repo, "ls-tree", "-r", "--name-only", rev, "t")
}

// Two names for one file: whichever name the user keeps, the rebase must finish with only that
// name and its own content. Before the fix Continue could never succeed.
func TestNameClashKeepsOnlyTheChosenName(t *testing.T) {
	for keep, content := range map[string]string{"t/note.md": "from main\n", "t/NOTE.md": "from feature\n"} {
		t.Run(content, func(t *testing.T) {
			repo := clashingRebase(t)
			svc := NewService()
			if res, err := svc.ContinueOperation(repo); err != nil || res != ResultUnstaged {
				t.Fatalf("res=%q err=%v, want %q", res, err, ResultUnstaged)
			}
			b, err := svc.GetContinueBlockers(repo)
			if err != nil {
				t.Fatal(err)
			}
			want := []ClashingName{{Path: "t/NOTE.md"}, {Path: "t/note.md", InHead: true}}
			if len(b.Unstaged) != 0 || len(b.NameClashes) != 1 || !slices.Equal(b.NameClashes[0].Names, want) {
				t.Fatalf("blockers = %+v", b)
			}

			if err := svc.KeepClashingName(repo, keep); err != nil {
				t.Fatal(err)
			}
			assertFile(t, repo, keep, content)
			if res, err := svc.ContinueOperation(repo); err != nil || res != "ok" {
				t.Fatalf("continue: res=%q err=%v", res, err)
			}
			if got := trackedNotes(t, repo, "HEAD"); got != keep {
				t.Fatalf("committed names: %q, want only %q", got, keep)
			}
			if got := gitT(t, repo, "show", "HEAD:"+keep); got+"\n" != content {
				t.Fatalf("committed content %q, want %q", got, content)
			}
		})
	}
}

// Text merged by hand from both versions must survive the choice of a name.
func TestNameClashKeepsHandEditedContent(t *testing.T) {
	repo := clashingRebase(t)
	writeFile(t, repo, "t/NOTE.md", "both, merged by hand\n")
	svc := NewService()
	if err := svc.KeepClashingName(repo, "t/note.md"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "t/note.md", "both, merged by hand\n")
	if res, err := svc.ContinueOperation(repo); err != nil || res != "ok" {
		t.Fatalf("res=%q err=%v", res, err)
	}
	if got := gitT(t, repo, "show", "HEAD:t/note.md"); got != "both, merged by hand" {
		t.Fatalf("committed %q", got)
	}
}

// On a case-sensitive disk note.md and NOTE.md are two real files: neither may be dropped.
func TestDifferentFilesAreNotANameClash(t *testing.T) {
	isolateGitConfig(t)
	repo := initTestRepo(t)
	writeFile(t, repo, "note.md", "a\n")
	if _, err := os.Stat(filepath.Join(repo, "NOTE.md")); err == nil {
		t.Skip("this disk ignores letter case")
	}
	writeFile(t, repo, "NOTE.md", "b\n")
	gitT(t, repo, "add", "-A")
	gitT(t, repo, "commit", "-q", "-m", "two files")
	writeFile(t, repo, "note.md", "changed\n")

	svc := NewService()
	b, err := svc.GetContinueBlockers(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.NameClashes) != 0 || !slices.Equal(b.Unstaged, []string{"note.md"}) {
		t.Fatalf("blockers = %+v", b)
	}
	if err := svc.KeepClashingName(repo, "note.md"); err == nil {
		t.Fatal("a real second file must not be dropped")
	}
	if got := gitT(t, repo, "ls-files"); got != "NOTE.md\nnote.md" {
		t.Fatalf("tracked: %q", got)
	}
}
