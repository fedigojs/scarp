package git

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGitUnpushedMergedBranchesTagsAndPushUpTo(t *testing.T) {
	// Create a bare remote repo + a working clone so we can test real pushed vs unpushed tracking!
	bare := t.TempDir()
	if _, err := runGitOK(bare, "init", "--bare", "-b", "main"); err != nil {
		t.Fatal(err)
	}

	repo := initTestRepo(t)
	svc := NewService()

	if _, err := runGitOK(repo, "remote", "add", "origin", bare); err != nil {
		t.Fatal(err)
	}

	// Commit 1 and push to origin/main
	f := filepath.Join(repo, "app.txt")
	if err := os.WriteFile(f, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageAll(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Commit(repo, "c1 pushed", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushBranch(repo, "main", "origin", "main", false, ""); err != nil {
		t.Fatalf("PushBranch failed: %v", err)
	}

	// Tag v0.1.0
	if err := svc.CreateTag(repo, "v0.1.0", "HEAD"); err != nil {
		t.Fatal(err)
	}
	tags, err := svc.GetTags(repo)
	if err != nil || len(tags) != 1 || tags[0].Name != "v0.1.0" {
		t.Fatalf("unexpected tags: %+v err=%v", tags, err)
	}

	// Commit 2 and Commit 3 (unpushed!)
	for _, item := range []struct{ body, msg string }{
		{"v2\n", "c2 unpushed"},
		{"v3\n", "c3 unpushed"},
	} {
		if err := os.WriteFile(f, []byte(item.body), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = svc.StageAll(repo)
		if _, err := svc.Commit(repo, item.msg, false); err != nil {
			t.Fatal(err)
		}
	}

	// Verify GetBranches reports Ahead == 2 on main!
	branches, err := svc.GetBranches(repo)
	if err != nil {
		t.Fatal(err)
	}
	foundMain := false
	for _, b := range branches {
		if !b.IsRemote && b.Name == "main" {
			foundMain = true
			if b.Ahead != 2 || b.Behind != 0 {
				t.Fatalf("expected main Ahead=2 Behind=0, got %+v", b)
			}
		}
	}
	if !foundMain {
		t.Fatalf("main branch not found: %+v", branches)
	}

	// Verify GetLog marks c3 & c2 as Unpushed=true, c1 as Unpushed=false!
	entries, err := svc.GetLog(repo, "ALL", "", false, false, "", "", "", 20)
	if err != nil || len(entries) != 3 {
		t.Fatalf("expected 3 log entries, got %d err=%v", len(entries), err)
	}
	if !entries[0].Unpushed || !entries[1].Unpushed || entries[2].Unpushed {
		t.Fatalf("unexpected unpushed flags: c3=%v c2=%v c1=%v", entries[0].Unpushed, entries[1].Unpushed, entries[2].Unpushed)
	}

	// Verify PushPreview shows 2 outgoing commits and aggregated changed files
	preview, err := svc.GetPushPreview(repo, "main")
	if err != nil || len(preview.Commits) != 2 {
		t.Fatalf("expected 2 outgoing commits in preview, got %+v err=%v", preview, err)
	}
	if preview.TargetBranch != "main" || len(preview.Files) != 1 || preview.Files[0].Path != "app.txt" {
		t.Fatalf("unexpected PushPreview files/target: %+v", preview)
	}
	rangeDiff, err := svc.GetRangeFileDiff(repo, preview.BaseRef, preview.Branch, "app.txt")
	if err != nil || rangeDiff.OldContent != "v1\n" || rangeDiff.NewContent != "v3\n" {
		t.Fatalf("unexpected GetRangeFileDiff: %+v err=%v", rangeDiff, err)
	}

	// Push ONLY up to c2! Then c2 becomes pushed, c3 stays unpushed!
	if _, err := svc.PushUpToCommit(repo, entries[1].Hash, "main", "origin"); err != nil {
		t.Fatalf("PushUpToCommit failed: %v", err)
	}
	entriesAfter, _ := svc.GetLog(repo, "ALL", "", false, false, "", "", "", 20)
	if !entriesAfter[0].Unpushed || entriesAfter[1].Unpushed {
		t.Fatalf("expected only c3 unpushed after PushUpTo(c2), got c3=%v c2=%v", entriesAfter[0].Unpushed, entriesAfter[1].Unpushed)
	}

	// Test RewordCommit on HEAD (c3)
	if _, err := svc.RewordCommit(repo, entriesAfter[0].Hash, "c3 reworded"); err != nil {
		t.Fatalf("RewordCommit failed: %v", err)
	}
	entriesReword, _ := svc.GetLog(repo, "main", "", false, false, "", "", "", 5)
	if entriesReword[0].Subject != "c3 reworded" {
		t.Fatalf("expected 'c3 reworded', got %q", entriesReword[0].Subject)
	}

	// Test RenameBranch + unmerged feature branch detection
	if err := svc.CreateBranch(repo, "feat/old", "", true); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenameBranch(repo, "feat/old", "feat/new"); err != nil {
		t.Fatalf("RenameBranch failed: %v", err)
	}
	_ = os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("hi\n"), 0o644)
	_ = svc.StageAll(repo)
	_, _ = svc.Commit(repo, "feat commit", false)

	_ = svc.CheckoutBranch(repo, "main")
	branches2, _ := svc.GetBranches(repo)
	for _, b := range branches2 {
		if !b.IsRemote && b.Name == "feat/new" {
			if b.MergedIntoHead || b.AheadOfHead != 1 {
				t.Fatalf("expected feat/new unmerged with AheadOfHead=1, got %+v", b)
			}
		}
		if b.CommitTime <= 0 {
			t.Fatalf("expected CommitTime on %s, got %+v", b.Name, b)
		}
	}
}

func TestUpdateNonCurrentBranchWithoutCheckout(t *testing.T) {
	bare := t.TempDir()
	if _, err := runGitOK(bare, "init", "--bare", "-b", "main"); err != nil {
		t.Fatal(err)
	}

	repo1 := initTestRepo(t)
	svc := NewService()
	if _, err := runGitOK(repo1, "remote", "add", "origin", bare); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(repo1, "a.txt"), []byte("v1\n"), 0o644)
	_ = svc.StageAll(repo1)
	_, _ = svc.Commit(repo1, "c1", false)
	if _, err := svc.PushBranch(repo1, "main", "origin", "main", false, ""); err != nil {
		t.Fatal(err)
	}

	// Create a second clone, commit c2 on main, and push to origin
	repo2 := t.TempDir()
	if _, err := runGitOK(repo2, "clone", "-b", "main", bare, "."); err != nil {
		t.Fatal(err)
	}
	_, _ = runGitOK(repo2, "config", "user.name", "Test")
	_, _ = runGitOK(repo2, "config", "user.email", "test@example.com")
	_ = os.WriteFile(filepath.Join(repo2, "a.txt"), []byte("v2\n"), 0o644)
	_ = svc.StageAll(repo2)
	_, _ = svc.Commit(repo2, "c2 from remote", false)
	if _, err := svc.PushBranch(repo2, "main", "origin", "main", false, ""); err != nil {
		t.Fatal(err)
	}

	// In repo1, switch to a feature branch `dev`, then update `main` WITHOUT checking it out!
	if err := svc.CreateBranch(repo1, "dev", "", true); err != nil {
		t.Fatal(err)
	}
	msg, err := svc.UpdateBranch(repo1, "main", "rebase", true)
	if err != nil {
		t.Fatalf("UpdateBranch(main) while on dev failed: %v", err)
	}
	if msg == "" {
		t.Fatalf("expected non-empty update message")
	}

	// Verify repo1 is STILL on `dev`, AND `main` now has c2!
	status, _ := svc.GetStatus(repo1)
	if status.Branch != "dev" {
		t.Fatalf("expected to stay on branch dev, got %q", status.Branch)
	}
	entries, err := svc.GetLog(repo1, "main", "", false, false, "", "", "", 10)
	if err != nil || len(entries) != 2 || entries[0].Subject != "c2 from remote" {
		t.Fatalf("expected main to be updated to c2, got %+v err=%v", entries, err)
	}
}

func TestParseUpstreamTrackDiverged(t *testing.T) {
	a, b, gone := parseUpstreamTrack("[ahead 2, behind 3]")
	if a != 2 || b != 3 || gone {
		t.Fatalf("parseUpstreamTrack([ahead 2, behind 3]) = (%d, %d, %v), want (2, 3, false)", a, b, gone)
	}
	a, b, gone = parseUpstreamTrack("[ahead 4]")
	if a != 4 || b != 0 || gone {
		t.Fatalf("parseUpstreamTrack([ahead 4]) = (%d, %d, %v), want (4, 0, false)", a, b, gone)
	}
	a, b, gone = parseUpstreamTrack("[behind 5]")
	if a != 0 || b != 5 || gone {
		t.Fatalf("parseUpstreamTrack([behind 5]) = (%d, %d, %v), want (0, 5, false)", a, b, gone)
	}
}
