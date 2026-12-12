package git

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseStashSubject(t *testing.T) {
	cases := []struct {
		in, branch, title, base string
	}{
		{"On main: my message", "main", "my message", ""},
		{"On feature/x: a: b", "feature/x", "a: b", ""},
		{"WIP on main: 1a2b3c4 fix login", "main", "", "fix login"},
		{"WIP on (no branch): 1a2b3c4 detached work", "", "", "detached work"},
		{"something odd", "", "something odd", ""},
	}
	for _, c := range cases {
		b, ti, ba := parseStashSubject(c.in)
		if b != c.branch || ti != c.title || ba != c.base {
			t.Errorf("parseStashSubject(%q) = (%q, %q, %q), want (%q, %q, %q)",
				c.in, b, ti, ba, c.branch, c.title, c.base)
		}
	}
}

func TestStashListAndBranch(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	a := filepath.Join(repo, "a.txt")
	_ = os.WriteFile(a, []byte("base\n"), 0o644)
	_ = svc.StageAll(repo)
	if _, err := svc.Commit(repo, "base commit", false); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Unnamed stash, then a named one with a new (untracked) file.
	_ = os.WriteFile(a, []byte("first\n"), 0o644)
	if err := svc.StashSaveOptions(repo, "", false, false, nil); err != nil {
		t.Fatalf("stash 1: %v", err)
	}
	_ = os.WriteFile(filepath.Join(repo, "new.txt"), []byte("new\n"), 0o644)
	if err := svc.StashSaveOptions(repo, "try idea", true, false, nil); err != nil {
		t.Fatalf("stash 2: %v", err)
	}

	list, err := svc.GetStashList(repo)
	if err != nil || len(list) != 2 {
		t.Fatalf("GetStashList = %+v, %v", list, err)
	}
	if list[0].Title != "try idea" || list[0].Branch != "main" || list[0].Hash == "" || list[0].DateISO == "" {
		t.Fatalf("unexpected newest stash: %+v", list[0])
	}
	if list[1].Title != "" || list[1].Base != "base commit" || list[1].Branch != "main" {
		t.Fatalf("unexpected unnamed stash: %+v", list[1])
	}

	files, _ := svc.GetStashFiles(repo, list[0].Ref)
	if len(files) != 1 || files[0].Path != "new.txt" {
		t.Fatalf("untracked file should be listed in the stash: %+v", files)
	}

	if err := svc.StashBranch(repo, list[0].Ref, "-bad"); err == nil {
		t.Fatal("expected an error for an invalid branch name")
	}
	if err := svc.StashBranch(repo, list[0].Ref, "idea"); err != nil {
		t.Fatalf("StashBranch: %v", err)
	}
	if cur, _ := runGitOK(repo, "branch", "--show-current"); cur != "idea\n" {
		t.Fatalf("expected to be on branch idea, got %q", cur)
	}
	if _, err := os.Stat(filepath.Join(repo, "new.txt")); err != nil {
		t.Fatalf("stash was not applied on the new branch: %v", err)
	}
	left, _ := svc.GetStashList(repo)
	if len(left) != 1 || left[0].Base != "base commit" {
		t.Fatalf("stash should be dropped after StashBranch: %+v", left)
	}
}

func TestSaveChangesPatchIncludesStagedAndUnstaged(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "b.txt"), []byte("b\n"), 0o644)
	_ = svc.StageAll(repo)
	if _, err := svc.Commit(repo, "base", false); err != nil {
		t.Fatalf("commit: %v", err)
	}
	_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("a2\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "b.txt"), []byte("b2\n"), 0o644)
	_ = svc.StageFiles(repo, []string{"b.txt"})

	dest := filepath.Join(t.TempDir(), "changes.patch")
	if _, err := svc.SaveChangesPatch(repo, "rel.patch"); err == nil {
		t.Fatal("relative destination must be refused")
	}
	n, err := svc.SaveChangesPatch(repo, dest)
	if err != nil || n != 2 {
		t.Fatalf("SaveChangesPatch = %d, %v; want 2 files", n, err)
	}
	if out, _ := svc.ApplyPatchContent(repo, mustRead(t, dest), true); out != "" {
		t.Fatalf("patch of current changes must not apply on top of themselves, got %q", out)
	}
}

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
