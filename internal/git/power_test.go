package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteBranchTagDeleteAndFetchPrune(t *testing.T) {
	bare := t.TempDir()
	if _, err := runGitOK(bare, "init", "--bare", "-b", "main"); err != nil {
		t.Fatal(err)
	}

	repo := initTestRepo(t)
	svc := NewService()
	if _, err := runGitOK(repo, "remote", "add", "origin", bare); err != nil {
		t.Fatal(err)
	}

	// Commit 1 on main & push
	f := filepath.Join(repo, "hello.txt")
	_ = os.WriteFile(f, []byte("v1\n"), 0o644)
	_ = svc.StageAll(repo)
	if _, err := svc.Commit(repo, "init", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushBranch(repo, "main", "origin", "main", false, ""); err != nil {
		t.Fatal(err)
	}

	// Create & push feature branch, then delete it on remote
	if err := svc.CreateBranch(repo, "feat/demo", "", true); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(f, []byte("v2\n"), 0o644)
	_ = svc.StageAll(repo)
	if _, err := svc.Commit(repo, "feat work", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushBranch(repo, "feat/demo", "origin", "feat/demo", false, ""); err != nil {
		t.Fatal(err)
	}
	_ = svc.CheckoutBranch(repo, "main")

	if msg, err := svc.DeleteRemoteBranch(repo, "", "origin/feat/demo"); err != nil || !strings.Contains(msg, "origin/feat/demo") {
		t.Fatalf("DeleteRemoteBranch failed: msg=%q err=%v", msg, err)
	}
	if _, err := svc.FetchPrune(repo); err != nil {
		t.Fatalf("FetchPrune failed: %v", err)
	}
	branches, _ := svc.GetBranches(repo)
	for _, b := range branches {
		if b.IsRemote && b.Name == "origin/feat/demo" {
			t.Fatalf("expected origin/feat/demo to be deleted, still present: %+v", b)
		}
	}

	// Tag push, delete remote tag, delete local tag
	if err := svc.CreateTag(repo, "v0.9.0", "HEAD"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushTag(repo, "origin", "v0.9.0"); err != nil {
		t.Fatalf("PushTag failed: %v", err)
	}
	if _, err := svc.DeleteRemoteTag(repo, "origin", "v0.9.0"); err != nil {
		t.Fatalf("DeleteRemoteTag failed: %v", err)
	}
	if err := svc.DeleteLocalTag(repo, "v0.9.0"); err != nil {
		t.Fatalf("DeleteLocalTag failed: %v", err)
	}
	tags, _ := svc.GetTags(repo)
	if len(tags) != 0 {
		t.Fatalf("expected 0 tags after delete, got %+v", tags)
	}
}

func TestCompareBranchesMultiCommitReflogStashPatchRemotesAndWebURLs(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	a := filepath.Join(repo, "a.txt")
	b := filepath.Join(repo, "b.txt")
	_ = os.WriteFile(a, []byte("base\n"), 0o644)
	_ = svc.StageAll(repo)
	_, _ = svc.Commit(repo, "c1 base", false)

	_ = os.WriteFile(a, []byte("c2\n"), 0o644)
	_ = svc.StageAll(repo)
	_, _ = svc.Commit(repo, "c2 update a", false)

	_ = os.WriteFile(b, []byte("c3\n"), 0o644)
	_ = svc.StageAll(repo)
	_, _ = svc.Commit(repo, "c3 add b", false)

	// Branch compare
	_ = svc.CreateBranch(repo, "topic", "", true)
	_ = os.WriteFile(b, []byte("topic change\n"), 0o644)
	_ = svc.StageAll(repo)
	_, _ = svc.Commit(repo, "c4 topic", false)
	_ = svc.CheckoutBranch(repo, "main")

	cmp, err := svc.CompareBranches(repo, "main", "topic")
	if err != nil {
		t.Fatalf("CompareBranches failed: %v", err)
	}
	if len(cmp.TargetOnly) != 1 || cmp.TargetOnly[0].Subject != "c4 topic" || len(cmp.Files) != 1 {
		t.Fatalf("unexpected CompareBranches result: %+v", cmp)
	}

	// Checkout file from older commit
	logEntries, _ := svc.GetLog(repo, "main", "", false, false, "", "", "", 10)
	if len(logEntries) < 3 {
		t.Fatalf("expected 3 commits on main, got %d", len(logEntries))
	}
	// Multi-commit aggregated files for c3 & c2
	multiFiles, err := svc.GetMultiCommitFiles(repo, []string{logEntries[0].Hash, logEntries[1].Hash})
	if err != nil || len(multiFiles) != 2 {
		t.Fatalf("expected 2 aggregated files across c2+c3, got %+v err=%v", multiFiles, err)
	}

	// Restore a.txt from c1 (oldest commit)
	if err := svc.CheckoutFileFromCommit(repo, logEntries[2].Hash, "a.txt"); err != nil {
		t.Fatalf("CheckoutFileFromCommit failed: %v", err)
	}
	rawA, _ := os.ReadFile(a)
	if string(rawA) != "base\n" {
		t.Fatalf("expected a.txt restored to 'base\\n', got %q", string(rawA))
	}
	// Create patch & stash only a.txt
	_ = svc.UnstageAll(repo)
	patch, err := svc.CreatePatch(repo, []string{"a.txt"}, false)
	if err != nil || !strings.Contains(patch, "-c2") || !strings.Contains(patch, "+base") {
		t.Fatalf("unexpected patch: %q err=%v", patch, err)
	}
	if err := svc.StashSaveOptions(repo, "stash only a", false, false, []string{"a.txt"}); err != nil {
		t.Fatalf("StashSaveOptions failed: %v", err)
	}
	// Apply the saved patch back!
	if _, err := svc.ApplyPatchContent(repo, patch, true); err != nil {
		t.Fatalf("ApplyPatchContent --check failed: %v", err)
	}
	if _, err := svc.ApplyPatchContent(repo, patch, false); err != nil {
		t.Fatalf("ApplyPatchContent failed: %v", err)
	}
	_ = svc.DiscardFiles(repo, []string{"a.txt"})

	// Reflog
	reflog, err := svc.GetReflog(repo, 20)
	if err != nil || len(reflog) == 0 {
		t.Fatalf("expected non-empty reflog, got %+v err=%v", reflog, err)
	}

	// Remotes CRUD + WebURLs
	if err := svc.AddRemote(repo, "origin", "git@github.com:acme/demo.git"); err != nil {
		t.Fatalf("AddRemote failed: %v", err)
	}
	remotes, err := svc.GetRemotes(repo)
	if err != nil || len(remotes) != 1 || remotes[0].Name != "origin" {
		t.Fatalf("unexpected remotes: %+v err=%v", remotes, err)
	}
	urls, err := svc.GetWebURLs(repo, "deadbeef", "feat/x")
	if err != nil || urls.Provider != "github" || urls.CommitURL != "https://github.com/acme/demo/commit/deadbeef" {
		t.Fatalf("unexpected web URLs: %+v err=%v", urls, err)
	}
	if err := svc.SetRemoteURL(repo, "origin", "https://gitlab.com/acme/demo.git"); err != nil {
		t.Fatalf("SetRemoteURL failed: %v", err)
	}
	if err := svc.RenameRemote(repo, "origin", "upstream"); err != nil {
		t.Fatalf("RenameRemote failed: %v", err)
	}
	if err := svc.RemoveRemote(repo, "upstream"); err != nil {
		t.Fatalf("RemoveRemote failed: %v", err)
	}
}

func TestCompareBranchesRejectsUnknownAndOptionLikeRefs(t *testing.T) {
	dir := initTestRepo(t)
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644)
	s := NewService()
	_ = s.StageAll(dir)
	if _, err := s.Commit(dir, "init", false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompareBranches(dir, "main", "main"); err != nil {
		t.Fatalf("valid compare failed: %v", err)
	}
	if _, err := s.CompareBranches(dir, "main", "does-not-exist"); err == nil {
		t.Fatal("expected error for unknown ref")
	}
	if _, err := s.CompareBranches(dir, "main", "--output=/tmp/scarp-pwn"); err == nil {
		t.Fatal("expected error for option-like ref")
	}
}
