package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Tests for the operations that rewrite history or throw work away. Each one
// runs against a real repository and checks the resulting state (HEAD, index,
// working tree, stash), because a regression here costs the user their work.

func gitT(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := runGitOK(repo, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(out)
}

func writeFile(t *testing.T, repo, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// commitFile writes name, commits it and returns the new commit hash.
func commitFile(t *testing.T, repo, name, content, msg string) string {
	t.Helper()
	writeFile(t, repo, name, content)
	gitT(t, repo, "add", "--", name)
	gitT(t, repo, "commit", "-q", "-m", msg)
	return gitT(t, repo, "rev-parse", "HEAD")
}

// subjects returns the commit subjects of HEAD, newest first.
func subjects(t *testing.T, repo string) []string {
	t.Helper()
	return strings.Split(gitT(t, repo, "log", "--format=%s"), "\n")
}

func assertFile(t *testing.T, repo, name, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(repo, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if string(got) != want {
		t.Fatalf("%s: want %q, got %q", name, want, string(got))
	}
}

func assertNoFile(t *testing.T, repo, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(repo, name)); !os.IsNotExist(err) {
		t.Fatalf("%s should not exist (err=%v)", name, err)
	}
}

func TestResetBranchModes(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	base := commitFile(t, repo, "a.txt", "v1\n", "one")
	commitFile(t, repo, "a.txt", "v2\n", "two")

	// soft: HEAD moves, the change stays staged.
	if err := svc.ResetBranch(repo, base, "soft"); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, repo, "rev-parse", "HEAD"); got != base {
		t.Fatalf("soft: HEAD %s, want %s", got, base)
	}
	if staged := gitT(t, repo, "diff", "--cached", "--name-only"); staged != "a.txt" {
		t.Fatalf("soft: staged %q, want a.txt", staged)
	}
	assertFile(t, repo, "a.txt", "v2\n")

	// mixed: the change leaves the index but stays in the working tree.
	gitT(t, repo, "commit", "-q", "-m", "two again")
	if err := svc.ResetBranch(repo, base, "mixed"); err != nil {
		t.Fatal(err)
	}
	if staged := gitT(t, repo, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("mixed: index should be clean, staged %q", staged)
	}
	assertFile(t, repo, "a.txt", "v2\n")

	// An unknown mode must not touch anything (never fall back to hard).
	before := gitT(t, repo, "rev-parse", "HEAD")
	if err := svc.ResetBranch(repo, base, "--hard"); err == nil {
		t.Fatal("unknown mode must be rejected")
	}
	if gitT(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("rejected reset moved HEAD")
	}
	assertFile(t, repo, "a.txt", "v2\n")

	// hard: working tree matches the target.
	if err := svc.ResetBranch(repo, base, "hard"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "a.txt", "v1\n")
	if st := gitT(t, repo, "status", "--porcelain"); st != "" {
		t.Fatalf("hard: tree not clean: %q", st)
	}
}

func TestUndoLastCommitKeepsChangesStaged(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	base := commitFile(t, repo, "a.txt", "v1\n", "one")
	commitFile(t, repo, "b.txt", "new\n", "two")

	if err := svc.UndoLastCommit(repo); err != nil {
		t.Fatal(err)
	}
	if got := gitT(t, repo, "rev-parse", "HEAD"); got != base {
		t.Fatalf("HEAD %s, want %s", got, base)
	}
	if staged := gitT(t, repo, "diff", "--cached", "--name-only"); staged != "b.txt" {
		t.Fatalf("undone commit's change should be staged, got %q", staged)
	}
	assertFile(t, repo, "b.txt", "new\n")
}

func TestDropCommitKeepsLaterCommitsAndLocalChanges(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "a\n", "one")
	drop := commitFile(t, repo, "b.txt", "b\n", "two")
	commitFile(t, repo, "c.txt", "c\n", "three")
	// Uncommitted edit of a tracked file must survive the rebase (autostash).
	writeFile(t, repo, "a.txt", "a local edit\n")

	if _, err := svc.DropCommit(repo, drop); err != nil {
		t.Fatal(err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"three", "one"}) {
		t.Fatalf("history after drop: %v", got)
	}
	assertNoFile(t, repo, "b.txt")
	assertFile(t, repo, "c.txt", "c\n")
	assertFile(t, repo, "a.txt", "a local edit\n")
	if state := detectRepoState(repo); state != "normal" {
		t.Fatalf("repo left in state %q", state)
	}
}

func TestDropCommitsNonAdjacent(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "base.txt", "base\n", "base")
	c1 := commitFile(t, repo, "1.txt", "1\n", "c1")
	commitFile(t, repo, "2.txt", "2\n", "c2")
	c3 := commitFile(t, repo, "3.txt", "3\n", "c3")
	commitFile(t, repo, "4.txt", "4\n", "c4")

	// Git Log passes the selection newest first.
	if _, err := svc.DropCommits(repo, []string{c3, c1}); err != nil {
		t.Fatal(err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"c4", "c2", "base"}) {
		t.Fatalf("history after drop: %v", got)
	}
	assertNoFile(t, repo, "1.txt")
	assertNoFile(t, repo, "3.txt")
	assertFile(t, repo, "2.txt", "2\n")
	assertFile(t, repo, "4.txt", "4\n")
}

func TestDropCommitsRejectsCommitOutsideBranch(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "side")
	other := commitFile(t, repo, "side.txt", "s\n", "side work")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "b.txt", "b\n", "main work")
	head := gitT(t, repo, "rev-parse", "HEAD")

	if _, err := svc.DropCommits(repo, []string{other}); err == nil {
		t.Fatal("dropping a commit from another branch must fail")
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("failed drop rewrote main")
	}
}

func TestSquashCommitsNonAdjacentKeepsTree(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "base.txt", "base\n", "base")
	c1 := commitFile(t, repo, "1.txt", "1\n", "c1")
	commitFile(t, repo, "2.txt", "2\n", "c2")
	c3 := commitFile(t, repo, "3.txt", "3\n", "c3")
	treeBefore := gitT(t, repo, "rev-parse", "HEAD^{tree}")

	if _, err := svc.SquashCommits(repo, []string{c3, c1}, "c1 and c3"); err != nil {
		t.Fatal(err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"c2", "c1 and c3", "base"}) {
		t.Fatalf("history after squash: %v", got)
	}
	if tree := gitT(t, repo, "rev-parse", "HEAD^{tree}"); tree != treeBefore {
		t.Fatal("squash changed the final file tree")
	}
	if files := gitT(t, repo, "show", "--name-only", "--format=", "HEAD~1"); files != "1.txt\n3.txt" {
		t.Fatalf("squashed commit files: %q", files)
	}
}

// Zero-context patches in the shape the side-by-side diff builds (chunkPatch.ts).
func TestDiscardAndUnstageHunkTouchOnlyThatBlock(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "f.txt", "l1\nl2\nl3\nl4\nl5\nl6\n", "base")

	writeFile(t, repo, "f.txt", "l1\nL2\nl3\nl4\nl5\nl6\nl7\n")
	changeL2 := "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -2,1 +2,1 @@\n-l2\n+L2\n"
	if err := svc.DiscardHunk(repo, changeL2); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "l1\nl2\nl3\nl4\nl5\nl6\nl7\n")

	// Pure insertion block: zero lines on the A side.
	addL7 := "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -6,0 +7,1 @@\n+l7\n"
	if err := svc.DiscardHunk(repo, addL7); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "l1\nl2\nl3\nl4\nl5\nl6\n")

	// Pure deletion block, then unstage it: the index goes back, the working tree keeps the edit.
	writeFile(t, repo, "f.txt", "l1\nl2\nl4\nl5\nl6\n")
	gitT(t, repo, "add", "f.txt")
	delL3 := "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -3,1 +2,0 @@\n-l3\n"
	if err := svc.UnstageHunk(repo, delL3); err != nil {
		t.Fatal(err)
	}
	if staged := gitT(t, repo, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("index should match HEAD after unstage, staged %q", staged)
	}
	assertFile(t, repo, "f.txt", "l1\nl2\nl4\nl5\nl6\n")

	// A stale patch (file changed since the diff was shown) must fail, not mangle the file.
	if err := svc.DiscardHunk(repo, changeL2); err == nil {
		t.Fatal("stale hunk must be rejected")
	}
	assertFile(t, repo, "f.txt", "l1\nl2\nl4\nl5\nl6\n")
}

func TestDiscardHunkWithoutTrailingNewline(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "f.txt", "a\nb", "base")
	writeFile(t, repo, "f.txt", "a\nB")

	patch := "diff --git a/f.txt b/f.txt\n--- a/f.txt\n+++ b/f.txt\n@@ -2,1 +2,1 @@\n" +
		"-b\n\\ No newline at end of file\n+B\n\\ No newline at end of file\n"
	if err := svc.DiscardHunk(repo, patch); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "a\nb")
}

func TestRevertAndCherryPick(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "1\n", "base")
	bad := commitFile(t, repo, "b.txt", "oops\n", "bad")

	if res, err := svc.RevertCommit(repo, bad); err != nil || res != "ok" {
		t.Fatalf("revert: %q %v", res, err)
	}
	assertNoFile(t, repo, "b.txt")
	if got := subjects(t, repo); len(got) != 3 || got[1] != "bad" {
		t.Fatalf("revert must add a commit, history %v", got)
	}

	gitT(t, repo, "checkout", "-q", "-b", "feat", "HEAD~2")
	fix := commitFile(t, repo, "fix.txt", "fix\n", "fix")
	gitT(t, repo, "checkout", "-q", "main")
	if res, err := svc.CherryPick(repo, fix); err != nil || res != "ok" {
		t.Fatalf("cherry-pick: %q %v", res, err)
	}
	assertFile(t, repo, "fix.txt", "fix\n")
	if subjects(t, repo)[0] != "fix" {
		t.Fatal("cherry-picked commit is not on top")
	}
}

func TestCherryPickConflictThenAbortRestores(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	theirs := commitFile(t, repo, "a.txt", "feat\n", "feat change")
	gitT(t, repo, "checkout", "-q", "main")
	head := commitFile(t, repo, "a.txt", "main\n", "main change")

	res, err := svc.CherryPickCommits(repo, []string{theirs})
	if err != nil || res != "CONFLICT" {
		t.Fatalf("want CONFLICT, got %q %v", res, err)
	}
	if err := svc.AbortCherryPick(repo); err != nil {
		t.Fatal(err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("abort did not restore HEAD")
	}
	assertFile(t, repo, "a.txt", "main\n")
}

func conflictingMerge(t *testing.T) (repo string, svc *Service, head string) {
	t.Helper()
	repo = initTestRepo(t)
	svc = NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	commitFile(t, repo, "keep.txt", "k\n", "keep")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "a.txt", "theirs\n", "feat change")
	gitT(t, repo, "checkout", "-q", "main")
	head = commitFile(t, repo, "a.txt", "ours\n", "main change")
	if res, err := svc.MergeBranch(repo, "feat"); err != nil || res != "conflicts" {
		t.Fatalf("want conflicts, got %q %v", res, err)
	}
	return repo, svc, head
}

func TestMergeConflictAcceptTheirsAndComplete(t *testing.T) {
	repo, svc, head := conflictingMerge(t)
	if err := svc.AcceptConflictSide(repo, "a.txt", "theirs"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "a.txt", "theirs\n")
	if err := svc.CompleteMerge(repo); err != nil {
		t.Fatal(err)
	}
	if parents := strings.Fields(gitT(t, repo, "log", "-1", "--format=%P")); len(parents) != 2 || parents[0] != head {
		t.Fatalf("expected a merge commit on top of %s, parents %v", head, parents)
	}
	assertFile(t, repo, "keep.txt", "k\n")
}

func TestAcceptConflictSideRejectsUnknownSide(t *testing.T) {
	repo, svc, _ := conflictingMerge(t)
	if err := svc.AcceptConflictSide(repo, "a.txt", "both"); err == nil {
		t.Fatal("unknown side must be rejected")
	}
	if !strings.Contains(mustRead(t, filepath.Join(repo, "a.txt")), "<<<<<<<") {
		t.Fatal("rejected call changed the conflicted file")
	}
}

func TestAbortMergeRestoresBranch(t *testing.T) {
	repo, svc, head := conflictingMerge(t)
	if err := svc.AbortMerge(repo); err != nil {
		t.Fatal(err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("abort moved HEAD")
	}
	assertFile(t, repo, "a.txt", "ours\n")
	if st := gitT(t, repo, "status", "--porcelain"); st != "" {
		t.Fatalf("tree not clean after abort: %q", st)
	}
}

func TestDeleteBranchRefusesUnmergedWithoutForce(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "f.txt", "f\n", "unmerged work")
	gitT(t, repo, "checkout", "-q", "main")

	if err := svc.DeleteBranch(repo, "feat", false); err == nil {
		t.Fatal("unmerged branch deleted without force")
	}
	if gitT(t, repo, "branch", "--list", "feat") == "" {
		t.Fatal("branch is gone after refused delete")
	}
	if err := svc.DeleteBranch(repo, "feat", true); err != nil {
		t.Fatal(err)
	}
	if gitT(t, repo, "branch", "--list", "feat") != "" {
		t.Fatal("forced delete left the branch")
	}
}

func TestStashApplyKeepsEntryAndDropRemovesOnlyChosen(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	writeFile(t, repo, "a.txt", "first\n")
	gitT(t, repo, "stash", "push", "-q", "-m", "first")
	writeFile(t, repo, "a.txt", "second\n")
	gitT(t, repo, "stash", "push", "-q", "-m", "second")

	// Apply the older entry: content restored, entry still listed.
	if err := svc.StashApply(repo, "stash@{1}"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "a.txt", "first\n")
	if n := len(strings.Split(gitT(t, repo, "stash", "list"), "\n")); n != 2 {
		t.Fatalf("apply must keep the entry, have %d", n)
	}

	// Drop the older entry: the newer one must stay.
	if err := svc.StashDrop(repo, "stash@{1}"); err != nil {
		t.Fatal(err)
	}
	list := gitT(t, repo, "stash", "list")
	if strings.Contains(list, "first") || !strings.Contains(list, "second") {
		t.Fatalf("wrong entry dropped: %q", list)
	}
}

func TestPullRebaseKeepsLocalWorkAndAbortRestores(t *testing.T) {
	bare := t.TempDir()
	gitT(t, bare, "init", "-q", "--bare", "-b", "main")
	repo := initTestRepo(t)
	svc := NewService()
	gitT(t, repo, "remote", "add", "origin", bare)
	commitFile(t, repo, "a.txt", "base\n", "base")
	commitFile(t, repo, "shared.txt", "base\n", "shared")
	gitT(t, repo, "push", "-q", "-u", "origin", "main")

	// Someone else pushes two commits; one of them touches shared.txt.
	other := initTestRepo(t)
	gitT(t, other, "remote", "add", "origin", bare)
	gitT(t, other, "pull", "-q", "origin", "main")
	commitFile(t, other, "remote.txt", "r\n", "remote work")
	commitFile(t, other, "shared.txt", "remote\n", "remote shared")
	gitT(t, other, "push", "-q", "origin", "main")

	// Local commit without conflict + an uncommitted edit.
	commitFile(t, repo, "local.txt", "l\n", "local work")
	writeFile(t, repo, "a.txt", "dirty\n")
	if _, err := svc.PullRebase(repo, "origin/main"); err != nil {
		t.Fatal(err)
	}
	if got := subjects(t, repo); !slices.Equal(got[:3], []string{"local work", "remote shared", "remote work"}) {
		t.Fatalf("history after pull --rebase: %v", got)
	}
	assertFile(t, repo, "a.txt", "dirty\n")
	assertFile(t, repo, "remote.txt", "r\n")

	// Conflicting local commit: reported as conflicts, abort brings everything back.
	gitT(t, repo, "checkout", "-q", "--", "a.txt")
	commitFile(t, other, "shared.txt", "remote 2\n", "remote shared 2")
	gitT(t, other, "push", "-q", "origin", "main")
	head := commitFile(t, repo, "shared.txt", "local\n", "local shared")
	res, err := svc.PullRebase(repo, "origin/main")
	if err != nil || res != "conflicts" {
		t.Fatalf("want conflicts, got %q %v", res, err)
	}
	if err := svc.AbortRebase(repo); err != nil {
		t.Fatal(err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("abort did not restore HEAD")
	}
	assertFile(t, repo, "shared.txt", "local\n")
}
