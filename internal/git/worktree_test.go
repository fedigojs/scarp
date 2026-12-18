package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseWorktreePorcelain(t *testing.T) {
	out := strings.Join([]string{
		"worktree /Users/me/dev/app",
		"HEAD 8d8a37c0000000000000000000000000000000000",
		"branch refs/heads/main",
		"",
		"worktree /Users/me/dev/app review",
		"HEAD 094e1180000000000000000000000000000000000",
		"branch refs/heads/feat/pr-review",
		"locked",
		"",
		"worktree /tmp/gone",
		"HEAD 1111111000000000000000000000000000000000",
		"detached",
		`locked "moved to\nexternal disk"`,
		"prunable gitdir file points to non-existent location",
		"",
	}, "\n")
	got := parseWorktreePorcelain(out)
	if len(got) != 3 {
		t.Fatalf("want 3 worktrees, got %d: %+v", len(got), got)
	}
	if !got[0].IsMain || got[0].Branch != "main" || got[0].Detached {
		t.Fatalf("main worktree parsed wrong: %+v", got[0])
	}
	if got[1].IsMain || got[1].Path != "/Users/me/dev/app review" || got[1].Branch != "feat/pr-review" ||
		!got[1].Locked || got[1].LockReason != "" {
		t.Fatalf("second worktree (path with space, locked without reason) parsed wrong: %+v", got[1])
	}
	w := got[2]
	if !w.Detached || w.Branch != "" || !w.Prunable || w.PrunableReason != "gitdir file points to non-existent location" ||
		w.LockReason != "moved to\nexternal disk" {
		t.Fatalf("detached/prunable worktree parsed wrong: %+v", w)
	}
}

func TestParseWorktreePorcelainBare(t *testing.T) {
	got := parseWorktreePorcelain("worktree /srv/app.git\nbare\n\nworktree /srv/app-main\nHEAD abc\nbranch refs/heads/main\n")
	if len(got) != 2 || !got[0].Bare || !got[0].IsMain || got[1].Branch != "main" || got[1].IsMain {
		t.Fatalf("bare repository parsed wrong: %+v", got)
	}
}

// addWorktree creates a linked worktree for a new branch next to repo.
func addWorktree(t *testing.T, repo, name, branch string) string {
	t.Helper()
	path := filepath.Join(filepath.Dir(repo), name)
	gitT(t, repo, "worktree", "add", "-q", "-b", branch, path)
	if r, err := filepath.EvalSymlinks(path); err == nil {
		path = r
	}
	return path
}

func TestGetWorktreesFromEitherSide(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	other := addWorktree(t, repo, filepath.Base(repo)+"-review", "review")
	writeFile(t, other, "a.txt", "edited\n")
	writeFile(t, other, "new.txt", "new\n")

	list, err := svc.GetWorktrees(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("want 2 worktrees, got %+v", list)
	}
	if !list[0].IsMain || !list[0].IsCurrent || list[0].Changes != 0 {
		t.Fatalf("main worktree: %+v", list[0])
	}
	if list[1].Branch != "review" || list[1].IsCurrent || list[1].Changes != 2 {
		t.Fatalf("linked worktree should show its branch and 2 changes: %+v", list[1])
	}

	// Opened from the linked worktree, that one is current and main is still marked main.
	list, err = svc.GetWorktrees(other)
	if err != nil {
		t.Fatal(err)
	}
	if !list[0].IsMain || list[0].IsCurrent || !list[1].IsCurrent {
		t.Fatalf("from the linked side: %+v", list)
	}
}

// The project tab bar only needs which tree a project is: ListWorktrees answers that with
// one git process and leaves the per-tree counts at zero.
func TestListWorktreesMarksCurrentWithoutCounting(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	other := addWorktree(t, repo, filepath.Base(repo)+"-list", "listed")
	writeFile(t, other, "new.txt", "new\n")

	list, err := svc.ListWorktrees(other)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || !list[0].IsMain || list[0].IsCurrent || !list[1].IsCurrent ||
		list[1].Branch != "listed" || list[1].Changes != 0 {
		t.Fatalf("from the linked side: %+v", list)
	}
	if _, err := svc.ListWorktrees(t.TempDir()); err == nil {
		t.Fatal("a folder outside git gave no error")
	}
}

func TestRemoveWorktreeKeepsChangesUnlessForced(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	other := addWorktree(t, repo, filepath.Base(repo)+"-wip", "wip")
	writeFile(t, other, "work.txt", "unsaved work\n")

	if err := svc.RemoveWorktree(repo, other, false, false); err == nil {
		t.Fatal("removing a worktree with new files must fail without force")
	}
	assertFile(t, other, "work.txt", "unsaved work\n")

	if err := svc.RemoveWorktree(repo, other, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Fatalf("worktree folder should be gone, err=%v", err)
	}
	// The branch itself stays.
	gitT(t, repo, "rev-parse", "--verify", "refs/heads/wip")
}

func TestRemoveWorktreeRefusesWhatIsNotALinkedWorktree(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	other := addWorktree(t, repo, filepath.Base(repo)+"-x", "x")
	stranger := t.TempDir()
	writeFile(t, stranger, "keep.txt", "mine\n")

	if err := svc.RemoveWorktree(repo, stranger, true, false); err == nil {
		t.Fatal("a folder that is not a worktree must be refused")
	}
	assertFile(t, stranger, "keep.txt", "mine\n")
	if err := svc.RemoveWorktree(other, repo, true, false); err == nil {
		t.Fatal("the main working tree must be refused")
	}
	if err := svc.RemoveWorktree(other, other, true, false); err == nil {
		t.Fatal("the worktree the project is opened in must be refused")
	}
	gitT(t, repo, "worktree", "lock", "--reason", "agent busy", other)
	if err := svc.RemoveWorktree(repo, other, true, false); err == nil || !strings.Contains(err.Error(), "agent busy") {
		t.Fatalf("a locked worktree must be refused with its reason, got %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("locked worktree folder must stay: %v", err)
	}
}

func TestPruneWorktreesOnlyDropsMissingFolders(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	gone := addWorktree(t, repo, filepath.Base(repo)+"-gone", "gone")
	alive := addWorktree(t, repo, filepath.Base(repo)+"-alive", "alive")
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	pruned, err := svc.PruneWorktrees(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(pruned) != 1 || !samePath(pruned[0], gone) && pruned[0] != gone {
		t.Fatalf("want only %s pruned, got %v", gone, pruned)
	}
	list, _ := svc.GetWorktrees(repo)
	if len(list) != 2 || list[1].Branch != "alive" {
		t.Fatalf("alive worktree must stay listed: %+v", list)
	}
	if _, err := os.Stat(alive); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveWorktreeWithBranch(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	keep := addWorktree(t, repo, filepath.Base(repo)+"-keep", "keep")
	drop := addWorktree(t, repo, filepath.Base(repo)+"-drop", "drop")
	commitFile(t, drop, "d.txt", "work\n", "unmerged work")

	if err := svc.RemoveWorktree(repo, keep, false, false); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "rev-parse", "--verify", "refs/heads/keep")

	if err := svc.RemoveWorktree(repo, drop, false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(drop); !os.IsNotExist(err) {
		t.Fatalf("folder should be gone: %v", err)
	}
	if _, err := runGitOK(repo, "rev-parse", "--verify", "refs/heads/drop"); err == nil {
		t.Fatal("branch 'drop' should be deleted when asked")
	}
}

// The work tree top is cached per folder. The cache must never send a git operation to the
// wrong repository: not after the repository is deleted, nor after a folder inside it
// becomes a repository of its own.
func TestResolveGitRootCacheFollowsTheDisk(t *testing.T) {
	outer := initTestRepo(t)
	commitFile(t, outer, "a.txt", "a\n", "base")
	inner := filepath.Join(outer, "pkg", "inner")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}

	resolve := func(dir string) string {
		t.Helper()
		top, ok := resolveGitRoot(dir)
		if !ok {
			return ""
		}
		return filepath.Clean(filepath.FromSlash(top))
	}
	want := filepath.Clean(outer)
	if got := resolve(inner); !samePath(got, want) {
		t.Fatalf("inner resolves to %q, want %q", got, want)
	}
	if got := resolve(inner); !samePath(got, want) { // from the cache
		t.Fatalf("cached: %q", got)
	}

	// A folder between inner and the outer top becomes its own repository.
	mid := filepath.Join(outer, "pkg")
	gitT(t, mid, "init", "-q")
	if got := resolve(inner); !samePath(got, mid) {
		t.Fatalf("after git init in %s, inner resolves to %q", mid, got)
	}

	// The repository goes away: no stale answer.
	if err := os.RemoveAll(filepath.Join(mid, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := resolve(inner); !samePath(got, want) {
		t.Fatalf("after removing %s/.git, inner resolves to %q", mid, got)
	}
	if err := os.RemoveAll(filepath.Join(outer, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := resolve(inner); got != "" && samePath(got, want) {
		t.Fatalf("deleted repository still resolves: %q", got)
	}
}

func TestResolveGitDirCacheFollowsTheDisk(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "base")
	if detectRepoState(repo) != "normal" {
		t.Fatal("fresh repo not normal")
	}
	gd, ok := resolveGitDir(repo)
	if !ok || !samePath(gd, filepath.Join(repo, ".git")) {
		t.Fatalf("git dir %q", gd)
	}
	// A merge in progress is seen through the cached git dir.
	if err := os.WriteFile(filepath.Join(gd, "MERGE_HEAD"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := detectRepoState(repo); got != "merging" {
		t.Fatalf("state %q, want merging", got)
	}
	if err := os.RemoveAll(gd); err != nil {
		t.Fatal(err)
	}
	if _, ok := resolveGitDir(repo); ok {
		if v, _ := gitDirCache.Load(repo); v != nil && !dirExistsAt(v.(string)) {
			t.Fatal("cache kept a git dir that is gone")
		}
	}
}
