package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The Conflicts dialog resolves files on its own only when TextMerge says the file is plain
// text kept by both sides. A deletion or a binary file merged as text would be written wrong.
func TestConflictFileTextMerge(t *testing.T) {
	t.Run("text edited on both sides", func(t *testing.T) {
		repo, svc, _ := conflictingMerge(t)
		cf, err := svc.GetConflictFile(repo, "a.txt")
		if err != nil {
			t.Fatal(err)
		}
		if !cf.TextMerge {
			t.Fatal("a text conflict should be mergeable as text")
		}
	})
	t.Run("one side deleted the file", func(t *testing.T) {
		repo, svc := modifyDeleteConflict(t)
		cf, err := svc.GetConflictFile(repo, "run.sh")
		if err != nil {
			t.Fatal(err)
		}
		if cf.TextMerge {
			t.Fatal("a modify/delete conflict must not be merged as text")
		}
	})
	t.Run("binary file", func(t *testing.T) {
		repo := initTestRepo(t)
		svc := NewService()
		commitFile(t, repo, "img.bin", "a\x00base\n", "base")
		gitT(t, repo, "checkout", "-q", "-b", "feat")
		commitFile(t, repo, "img.bin", "a\x00theirs\n", "feat")
		gitT(t, repo, "checkout", "-q", "main")
		commitFile(t, repo, "img.bin", "a\x00ours\n", "main")
		if res, err := svc.MergeBranch(repo, "feat"); err != nil || res != "conflicts" {
			t.Fatalf("setup: want conflicts, got %q %v", res, err)
		}
		cf, err := svc.GetConflictFile(repo, "img.bin")
		if err != nil {
			t.Fatal(err)
		}
		if cf.TextMerge {
			t.Fatal("a binary conflict must not be merged as text")
		}
	})
}

// Revert resolution brings back the conflict a resolution (or the auto-resolve) removed, so
// a wrong automatic merge can be redone by hand.
func TestRevertConflictResolution(t *testing.T) {
	repo, svc, _ := conflictingMerge(t)
	if err := svc.ResolveConflict(repo, "a.txt", "merged\n", true); err != nil {
		t.Fatal(err)
	}
	if hasUnmergedFiles(repo) {
		t.Fatal("setup: a.txt should be resolved")
	}
	resolved, err := svc.ListResolvedConflicts(repo)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(resolved, []string{"a.txt"}) {
		t.Fatalf("resolved files = %v, want [a.txt]", resolved)
	}

	if err := svc.RevertConflictResolution(repo, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if !hasUnmergedFiles(repo) {
		t.Fatal("a.txt should be in conflict again")
	}
	data, err := os.ReadFile(filepath.Join(repo, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<<<<<<<") || !strings.Contains(string(data), "theirs") {
		t.Fatalf("conflict markers not restored:\n%s", data)
	}
}

// A file that was never in conflict has nothing to revert: `git checkout -m` would replace
// the user's edits with the index version.
func TestRevertConflictResolutionRefusesFileNotInConflict(t *testing.T) {
	repo, svc, _ := conflictingMerge(t)
	writeFile(t, repo, "keep.txt", "my unsaved work\n")
	if err := svc.RevertConflictResolution(repo, "keep.txt"); err == nil {
		t.Fatal("want an error for a file that was never in conflict")
	}
	assertFile(t, repo, "keep.txt", "my unsaved work\n")
}

// git keeps resolve-undo data after the merge commit. Once the merge is done the old
// resolution must not be offered or reverted: that would rewrite a committed file.
func TestRevertConflictResolutionRefusedAfterMerge(t *testing.T) {
	repo, svc, _ := conflictingMerge(t)
	if err := svc.ResolveConflict(repo, "a.txt", "merged\n", true); err != nil {
		t.Fatal(err)
	}
	if err := svc.CompleteMerge(repo); err != nil {
		t.Fatal(err)
	}
	if resolved, _ := svc.ListResolvedConflicts(repo); len(resolved) != 0 {
		t.Fatalf("no resolutions should be listed after the merge, got %v", resolved)
	}
	if err := svc.RevertConflictResolution(repo, "a.txt"); err == nil {
		t.Fatal("want an error after the merge is committed")
	}
	assertFile(t, repo, "a.txt", "merged\n")
}

// A file someone has started resolving by hand must not be overwritten by the automatic
// resolution. git writes MERGE_MSG right after the conflicted files, so a newer file was
// edited after the stop.
func TestConflictFileEditedSinceStop(t *testing.T) {
	repo, svc, _ := conflictingMerge(t)
	cf, err := svc.GetConflictFile(repo, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if cf.EditedSinceStop {
		t.Fatal("a file git just wrote is not edited")
	}

	writeFile(t, repo, "a.txt", "half resolved by hand\n<<<<<<< HEAD\n")
	later := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(filepath.Join(repo, "a.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	cf, err = svc.GetConflictFile(repo, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !cf.EditedSinceStop {
		t.Fatal("a file written after the stop should count as edited")
	}
}
