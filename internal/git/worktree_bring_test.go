package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A repo with main checked out here and an "agent" worktree on branch "agent" with two commits.
func bringSetup(t *testing.T) (repo, agent string) {
	t.Helper()
	repo = initTestRepo(t)
	commitFile(t, repo, "shared.txt", "one\ntwo\nthree\n", "base")
	agent = addWorktree(t, repo, filepath.Base(repo)+"-agent", "agent")
	commitFile(t, agent, "feature.txt", "feature\n", "agent: add feature")
	commitFile(t, agent, "shared.txt", "one\ntwo\nthree\nfour\n", "agent: extend shared")
	return repo, agent
}

func TestPreviewBringInChangesNothing(t *testing.T) {
	repo, agent := bringSetup(t)
	svc := NewService()
	writeFile(t, agent, "wip.txt", "not committed\n")
	headBefore := gitT(t, repo, "rev-parse", "HEAD")

	p, err := svc.PreviewBringIn(repo, agent)
	if err != nil {
		t.Fatal(err)
	}
	if p.SourceLabel != "agent" || p.Target != "main" || len(p.Commits) != 2 ||
		p.Commits[0].Subject != "agent: add feature" {
		t.Fatalf("unexpected preview: %+v", p)
	}
	if len(p.Files) != 2 || p.ConflictCheck != "clean" || p.SourceChanges != 1 {
		t.Fatalf("files/conflicts/source changes: %+v", p)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != headBefore {
		t.Fatal("preview moved HEAD")
	}
	assertNoFile(t, repo, "feature.txt")
	if s := gitT(t, repo, "status", "--porcelain"); s != "" {
		t.Fatalf("preview left changes: %q", s)
	}
	list, _ := svc.GetWorktrees(repo)
	if list[1].NewCommits != 2 {
		t.Fatalf("the agent tree should show 2 new commits, got %+v", list[1])
	}
}

func TestPreviewBringInPredictsConflicts(t *testing.T) {
	repo, agent := bringSetup(t)
	svc := NewService()
	commitFile(t, repo, "shared.txt", "one\nTWO\nthree\nmine\n", "main edits shared")

	p, err := svc.PreviewBringIn(repo, agent)
	if err != nil {
		t.Fatal(err)
	}
	if p.ConflictCheck != "conflicts" || len(p.Conflicts) != 1 || p.Conflicts[0] != "shared.txt" {
		t.Fatalf("want a predicted conflict in shared.txt, got %+v", p)
	}
	if detectRepoState(repo) != "normal" {
		t.Fatal("the dry run must not start a merge")
	}
}

func TestBringInSquashMakesOneCommitAndLeavesTheOtherTreeAlone(t *testing.T) {
	repo, agent := bringSetup(t)
	svc := NewService()
	agentHead := gitT(t, agent, "rev-parse", "HEAD")
	writeFile(t, repo, "mine.txt", "my unrelated edit\n")

	if _, err := svc.BringInSquash(repo, agent, ""); err != nil {
		t.Fatal(err)
	}
	subj := subjects(t, repo)
	if len(subj) != 2 || !strings.HasPrefix(subj[0], "Squash 'agent' into main") {
		t.Fatalf("want one squashed commit on top of base, got %v", subj)
	}
	assertFile(t, repo, "feature.txt", "feature\n")
	assertFile(t, repo, "shared.txt", "one\ntwo\nthree\nfour\n")
	assertFile(t, repo, "mine.txt", "my unrelated edit\n")
	if gitT(t, agent, "rev-parse", "HEAD") != agentHead {
		t.Fatal("the other tree's branch must not move")
	}
	// The squashed commits keep their own hashes, so they still look new; the preview must
	// see that their content is already here, and a second squash must refuse.
	if p, _ := svc.PreviewBringIn(repo, agent); !p.AlreadyIn {
		t.Fatalf("preview after squash should say the work is already in: %+v", p)
	}
	if _, err := svc.BringInSquash(repo, agent, ""); err == nil || len(subjects(t, repo)) != 2 {
		t.Fatalf("a repeated squash must refuse and add nothing, err=%v", err)
	}
}

func TestBringInSquashRefusesConflictsAndStagedFiles(t *testing.T) {
	repo, agent := bringSetup(t)
	svc := NewService()

	writeFile(t, repo, "staged.txt", "staged\n")
	gitT(t, repo, "add", "staged.txt")
	if _, err := svc.BringInSquash(repo, agent, ""); err == nil || !strings.Contains(err.Error(), "staged") {
		t.Fatalf("staged files must block the squash, got %v", err)
	}
	gitT(t, repo, "commit", "-q", "-m", "staged")

	commitFile(t, repo, "shared.txt", "one\nTWO\nthree\nmine\n", "main edits shared")
	head := gitT(t, repo, "rev-parse", "HEAD")
	if _, err := svc.BringInSquash(repo, agent, ""); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("predicted conflicts must block the squash, got %v", err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head || gitT(t, repo, "status", "--porcelain") != "" {
		t.Fatal("a refused squash must leave the tree as it was")
	}
}

func TestCreateWorktree(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")

	path, err := svc.SuggestWorktreePath(repo, "feat/login")
	if err != nil || filepath.Base(path) != filepath.Base(repo)+"-feat-login" {
		t.Fatalf("suggested %q, %v", path, err)
	}
	if err := svc.CreateWorktree(repo, path, "feat/login", true, ""); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "a.txt", "base\n")
	if b := gitT(t, path, "symbolic-ref", "--short", "HEAD"); b != "feat/login" {
		t.Fatalf("new tree on %q", b)
	}
	if next, _ := svc.SuggestWorktreePath(repo, "feat/login"); next != path+"-2" {
		t.Fatalf("a taken folder must get a suffix, got %q", next)
	}

	// Never into a folder that has the user's files.
	busy := filepath.Join(filepath.Dir(repo), "busy")
	writeFileAbs(t, filepath.Join(busy, "keep.txt"), "mine\n")
	if err := svc.CreateWorktree(repo, busy, "other", true, ""); err == nil {
		t.Fatal("a non-empty folder must be refused")
	}
	assertFile(t, busy, "keep.txt", "mine\n")
	// A branch already checked out in another tree can't be checked out again.
	if err := svc.CreateWorktree(repo, filepath.Join(filepath.Dir(repo), "dup"), "main", false, ""); err == nil {
		t.Fatal("checking out main twice must fail")
	}
}

func writeFileAbs(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
