package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Recovery helpers: switching branches with local changes, leaving a detached HEAD, a stale
// index.lock, undoing the last operation and remembered conflict resolutions. Each one either
// keeps the user's work or refuses; these tests check both sides on real repositories.

func TestStashAndCheckoutCarriesChangesAside(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "a.txt", "feat\n", "feat change")
	gitT(t, repo, "checkout", "-q", "main")
	writeFile(t, repo, "a.txt", "my edit\n")
	writeFile(t, repo, "new.txt", "untracked\n")

	// A plain checkout refuses: the edit would be overwritten.
	if err := svc.CheckoutBranch(repo, "feat"); err == nil || !strings.Contains(err.Error(), "would be overwritten") {
		t.Fatalf("plain checkout should refuse, got %v", err)
	}

	msg, err := svc.StashAndCheckout(repo, "feat")
	if err != nil {
		t.Fatal(err)
	}
	if currentBranchName(repo) != "feat" {
		t.Fatalf("on %q, want feat", currentBranchName(repo))
	}
	assertFile(t, repo, "a.txt", "feat\n")
	assertNoFile(t, repo, "new.txt")
	list := gitT(t, repo, "stash", "list")
	if !strings.Contains(list, msg) || !strings.Contains(msg, "'main'") || !strings.Contains(msg, "'feat'") {
		t.Fatalf("stash %q should be named after both branches, list %q", msg, list)
	}

	// Back on main the changes come back intact.
	gitT(t, repo, "checkout", "-q", "main")
	gitT(t, repo, "stash", "pop")
	assertFile(t, repo, "a.txt", "my edit\n")
	assertFile(t, repo, "new.txt", "untracked\n")
}

func TestStashAndCheckoutFailedCheckoutRestoresChanges(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	writeFile(t, repo, "a.txt", "my edit\n")
	writeFile(t, repo, "new.txt", "untracked\n")
	gitT(t, repo, "add", "new.txt")

	if _, err := svc.StashAndCheckout(repo, "no-such-branch"); err == nil {
		t.Fatal("checkout of a missing branch must fail")
	}
	assertFile(t, repo, "a.txt", "my edit\n")
	assertFile(t, repo, "new.txt", "untracked\n")
	if list := gitT(t, repo, "stash", "list"); list != "" {
		t.Fatalf("nothing may stay hidden in the stash: %q", list)
	}
	if staged := gitT(t, repo, "diff", "--cached", "--name-only"); staged != "new.txt" {
		t.Fatalf("staged state must come back too, staged %q", staged)
	}
}

func TestUnreachableAfterLeavingHead(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	base := commitFile(t, repo, "a.txt", "1\n", "base")
	if n, err := svc.UnreachableAfterLeavingHead(repo); err != nil || n != 0 {
		t.Fatalf("on a branch: %d %v", n, err)
	}
	gitT(t, repo, "checkout", "-q", "--detach", base)
	if n, _ := svc.UnreachableAfterLeavingHead(repo); n != 0 {
		t.Fatalf("detached on a branch commit: %d", n)
	}
	commitFile(t, repo, "a.txt", "2\n", "detached work 1")
	commitFile(t, repo, "a.txt", "3\n", "detached work 2")
	if n, _ := svc.UnreachableAfterLeavingHead(repo); n != 2 {
		t.Fatalf("want 2 commits only HEAD has, got %d", n)
	}
}

func TestRemoveStaleIndexLock(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "1\n", "base")
	lock := filepath.Join(repo, ".git", "index.lock")

	if err := svc.RemoveStaleIndexLock(repo); err == nil {
		t.Fatal("no lock: want an error")
	}
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// A fresh lock may belong to a running git command: keep it.
	if err := svc.RemoveStaleIndexLock(repo); err == nil {
		t.Fatal("fresh lock must not be removed")
	}
	if _, err := os.Stat(lock); err != nil {
		t.Fatal("fresh lock was removed")
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageAll(repo); err == nil {
		t.Fatal("setup: git should be blocked by the lock")
	}
	if err := svc.RemoveStaleIndexLock(repo); err != nil {
		t.Fatal(err)
	}
	writeFile(t, repo, "a.txt", "2\n")
	if err := svc.StageAll(repo); err != nil {
		t.Fatalf("git still blocked after removing the lock: %v", err)
	}
}

func TestUndoLastOperationRebase(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "f.txt", "f\n", "feat work")
	before := gitT(t, repo, "rev-parse", "HEAD")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "m.txt", "m\n", "main work")
	gitT(t, repo, "checkout", "-q", "feat")

	if res, err := svc.RebaseOnto(repo, "main"); err != nil || res != "ok" {
		t.Fatalf("rebase: %q %v", res, err)
	}
	op, err := svc.GetLastOperation(repo)
	if err != nil || op == nil || op.Name != "Rebase" || !op.CanUndo || op.Before != before {
		t.Fatalf("last op: %+v %v", op, err)
	}
	// Uncommitted work in an unrelated file survives the undo.
	writeFile(t, repo, "f.txt", "local edit\n")

	if _, err := svc.UndoLastOperation(repo); err != nil {
		t.Fatal(err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("undo did not restore the branch")
	}
	assertFile(t, repo, "f.txt", "local edit\n")
	assertNoFile(t, repo, "m.txt")

	// The undo can be undone (redo).
	if op, _ := svc.GetLastOperation(repo); op == nil || op.Name != "Undo Rebase" || !op.CanUndo {
		t.Fatalf("after undo: %+v", op)
	}
	if _, err := svc.UndoLastOperation(repo); err != nil {
		t.Fatal(err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"feat work", "main work", "base"}) {
		t.Fatalf("redo: %v", got)
	}
}

func TestUndoLastOperationRefusesAfterNewCommits(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "1\n", "one")
	c2 := commitFile(t, repo, "a.txt", "2\n", "two")
	commitFile(t, repo, "a.txt", "3\n", "three")
	// Dropping "two" conflicts with "three" (same line): abort it.
	if res, err := svc.DropCommit(repo, c2); err != nil || res != ResultConflicts {
		t.Fatalf("setup: want conflicts, got %q %v", res, err)
	}
	if _, err := svc.AbortOperation(repo); err != nil {
		t.Fatal(err)
	}
	if op, _ := svc.GetLastOperation(repo); op != nil {
		t.Fatalf("an aborted operation must not be undoable: %+v", op)
	}

	c4 := commitFile(t, repo, "b.txt", "b\n", "four")
	commitFile(t, repo, "c.txt", "c\n", "five")
	if _, err := svc.DropCommit(repo, c4); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "d.txt", "d\n", "new work after the drop")
	head := gitT(t, repo, "rev-parse", "HEAD")

	op, _ := svc.GetLastOperation(repo)
	if op == nil || op.Name != "Drop Commit" || op.CanUndo || op.Reason == "" {
		t.Fatalf("want a non-undoable Drop Commit with a reason, got %+v", op)
	}
	if _, err := svc.UndoLastOperation(repo); err == nil {
		t.Fatal("undo must refuse: it would throw away the new commit")
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("refused undo moved the branch")
	}
}

func TestUndoMergeFinishedAfterConflicts(t *testing.T) {
	repo, svc, head := conflictingMerge(t)
	if op, _ := svc.GetLastOperation(repo); op == nil || op.CanUndo {
		t.Fatalf("a merge waiting on conflicts is not undoable yet: %+v", op)
	}
	if err := svc.AcceptConflictSide(repo, "a.txt", "theirs"); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.ContinueOperation(repo); err != nil || res != "ok" {
		t.Fatalf("continue: %q %v", res, err)
	}
	if _, err := svc.UndoLastOperation(repo); err != nil {
		t.Fatal(err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("undo did not remove the merge commit")
	}
	assertFile(t, repo, "a.txt", "ours\n")
}

func TestRerereReappliesResolution(t *testing.T) {
	repo := rebaseStoppedOnConflict(t)
	svc := NewService()
	if _, err := svc.AbortOperation(repo); err != nil {
		t.Fatal(err)
	}
	if st, _ := svc.GetRerereState(repo); st != "off" {
		t.Fatalf("default state %q", st)
	}
	if err := svc.SetRerereState(repo, "on"); err != nil {
		t.Fatal(err)
	}

	// First time: resolve by hand (git records it), then abort.
	if res, _ := svc.RebaseOnto(repo, "main"); res != ResultConflicts {
		t.Fatalf("want conflicts, got %q", res)
	}
	if err := svc.ResolveConflict(repo, "a.txt", "main\nfeat\n", true); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.ContinueOperation(repo); err != nil || res != "ok" {
		t.Fatalf("continue: %q %v", res, err)
	}
	if _, err := svc.UndoLastOperation(repo); err != nil {
		t.Fatal(err)
	}

	// Second time: git applies the same resolution and stages it; nothing left to resolve.
	_, _ = svc.RebaseOnto(repo, "main")
	if hasUnmergedFiles(repo) {
		t.Fatal("remembered resolution was not applied")
	}
	assertFile(t, repo, "a.txt", "main\nfeat\n")

	if err := svc.SetRerereState(repo, "declined"); err != nil {
		t.Fatal(err)
	}
	if st, _ := svc.GetRerereState(repo); st != "on" {
		t.Fatalf("declining the offer must not turn an enabled setting off: %q", st)
	}
}
