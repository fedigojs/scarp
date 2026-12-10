package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}

	cmds := [][]string{
		{"init", "-b", "main"},
		{"config", "user.name", "Scarp Tester"},
		{"config", "user.email", "tester@scarp.dev"},
		{"config", "commit.gpgsign", "false"},
	}
	for _, args := range cmds {
		if _, err := runGitOK(dir, args...); err != nil {
			t.Fatalf("git %v failed: %v", args, err)
		}
	}
	return dir
}

func TestGitServiceStatusHunkStagingLogAndBranches(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	// Seed a multi-section file so we can test 2 independent hunks.
	baseLines := []string{
		"line 1", "line 2", "line 3", "line 4", "line 5",
		"line 6", "line 7", "line 8", "line 9", "line 10",
		"line 11", "line 12", "line 13", "line 14", "line 15",
	}
	mainFile := filepath.Join(repo, "app.go")
	if err := os.WriteFile(mainFile, []byte(strings.Join(baseLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := svc.StageAll(repo); err != nil {
		t.Fatalf("StageAll failed: %v", err)
	}
	if _, err := svc.Commit(repo, "initial commit", false); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	// Modify top (hunk 0) and bottom (hunk 1), plus add an untracked file.
	modLines := append([]string(nil), baseLines...)
	modLines[0] = "line 1 UPDATED"
	modLines[14] = "line 15 UPDATED"
	if err := os.WriteFile(mainFile, []byte(strings.Join(modLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	status, err := svc.GetStatus(repo)
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if !status.IsRepo || status.Branch != "main" || len(status.Changes) != 2 {
		t.Fatalf("unexpected status: %+v", status)
	}

	// Inspect unstaged diff: should produce 2 hunks.
	diff, err := svc.GetFileDiff(repo, "app.go", false)
	if err != nil {
		t.Fatalf("GetFileDiff failed: %v", err)
	}
	if len(diff.Hunks) != 2 {
		t.Fatalf("expected 2 hunks, got %d", len(diff.Hunks))
	}

	// Stage ONLY hunk 0 -> app.go must become partially staged!
	if err := svc.StageHunk(repo, diff.Hunks[0].Patch); err != nil {
		t.Fatalf("StageHunk failed: %v", err)
	}

	status, err = svc.GetStatus(repo)
	if err != nil {
		t.Fatal(err)
	}
	foundPartial := false
	for _, ch := range status.Changes {
		if ch.Path == "app.go" && ch.Staged == "partial" {
			foundPartial = true
		}
	}
	if !foundPartial {
		t.Fatalf("expected app.go to be partially staged, got: %+v", status.Changes)
	}

	// Commit staged hunk 0, then discard unstaged hunk 1 & untracked file.
	if _, err := svc.Commit(repo, "feat: update line 1", false); err != nil {
		t.Fatalf("partial commit failed: %v", err)
	}
	if err := svc.DiscardFiles(repo, []string{"app.go", "notes.txt"}); err != nil {
		t.Fatalf("DiscardFiles failed: %v", err)
	}

	// Create a feature branch, make a commit, merge back to main -> test graph lanes.
	if err := svc.CreateBranch(repo, "feat/ui", "", true); err != nil {
		t.Fatalf("CreateBranch failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "ui.svelte"), []byte("<h1>hi</h1>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageAll(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Commit(repo, "feat: add ui", false); err != nil {
		t.Fatal(err)
	}

	branches, err := svc.GetBranches(repo)
	if err != nil || len(branches) != 2 {
		t.Fatalf("expected 2 branches, got %+v err=%v", branches, err)
	}

	// Stash test.
	if err := os.WriteFile(filepath.Join(repo, "ui.svelte"), []byte("<h1>wip</h1>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StashSave(repo, "wip ui", false); err != nil {
		t.Fatalf("StashSave failed: %v", err)
	}
	stashes, err := svc.GetStashList(repo)
	if err != nil || len(stashes) != 1 {
		t.Fatalf("expected 1 stash, got %+v err=%v", stashes, err)
	}
	if err := svc.StashPop(repo, "stash@{0}"); err != nil {
		t.Fatalf("StashPop failed: %v", err)
	}

	// Check Log & CommitDetail & CommitFileDiff.
	logEntries, err := svc.GetLog(repo, "ALL", "", false, false, "", "", "", 50)
	if err != nil || len(logEntries) != 3 {
		t.Fatalf("expected 3 commits in log, got %d err=%v", len(logEntries), err)
	}
	detail, err := svc.GetCommitDetail(repo, logEntries[0].Hash)
	if err != nil || len(detail.Files) != 1 || detail.Files[0].Path != "ui.svelte" {
		t.Fatalf("unexpected commit detail: %+v err=%v", detail, err)
	}
	cdiff, err := svc.GetCommitFileDiff(repo, logEntries[0].Hash, "ui.svelte")
	if err != nil || !strings.Contains(cdiff.NewContent, "<h1>hi</h1>") {
		t.Fatalf("unexpected commit file diff: %+v err=%v", cdiff, err)
	}
}
