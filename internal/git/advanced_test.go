package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThreeWayMergeConflictAndResolution(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	target := filepath.Join(repo, "config.go")
	if err := os.WriteFile(target, []byte("package cfg\n\nconst Mode = \"base\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageAll(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Commit(repo, "base config", false); err != nil {
		t.Fatal(err)
	}

	// Create branch feature and edit Mode -> "feature"
	if err := svc.CreateBranch(repo, "feature", "", true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("package cfg\n\nconst Mode = \"feature\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageAll(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Commit(repo, "feature mode", false); err != nil {
		t.Fatal(err)
	}

	// Switch back to main and edit Mode -> "main"
	if err := svc.CheckoutBranch(repo, "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("package cfg\n\nconst Mode = \"main\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageAll(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Commit(repo, "main mode", false); err != nil {
		t.Fatal(err)
	}

	// Merge feature into main -> must report conflicts.
	res, err := svc.MergeBranch(repo, "feature")
	if err != nil {
		t.Fatalf("MergeBranch error: %v", err)
	}
	if res != "conflicts" {
		t.Fatalf("expected conflicts, got %q", res)
	}

	st, err := svc.GetStatus(repo)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != "merging" || len(st.Changes) != 1 || !st.Changes[0].Conflicted {
		t.Fatalf("expected merging state with 1 conflicted file, got %+v", st)
	}

	cf, err := svc.GetConflictFile(repo, "config.go")
	if err != nil {
		t.Fatalf("GetConflictFile failed: %v", err)
	}
	if !strings.Contains(cf.BaseContent, `"base"`) ||
		!strings.Contains(cf.OursContent, `"main"`) ||
		!strings.Contains(cf.TheirsContent, `"feature"`) ||
		len(cf.Chunks) != 1 {
		t.Fatalf("unexpected ConflictFile: %+v", cf)
	}

	// Resolve conflict and commit.
	resolved := "package cfg\n\nconst Mode = \"merged\"\n"
	if err := svc.ResolveConflict(repo, "config.go", resolved, true); err != nil {
		t.Fatalf("ResolveConflict failed: %v", err)
	}
	if _, err := svc.Commit(repo, "merge feature into main", false); err != nil {
		t.Fatalf("Commit after resolve failed: %v", err)
	}
}

func TestBlameHistoryAndInteractiveRebase(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	file := filepath.Join(repo, "notes.txt")
	commits := []struct {
		content string
		msg     string
	}{
		{"first\n", "commit 1: base"},
		{"first\nsecond\n", "commit 2: add second"},
		{"first\nsecond\nthird\n", "commit 3: add third"},
		{"first\nsecond\nthird\nfourth\n", "commit 4: temp drop"},
	}

	for _, c := range commits {
		if err := os.WriteFile(file, []byte(c.content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := svc.StageAll(repo); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Commit(repo, c.msg, false); err != nil {
			t.Fatal(err)
		}
	}

	// Check File History
	hist, err := svc.GetFileHistory(repo, "notes.txt", 20)
	if err != nil || len(hist) != 4 {
		t.Fatalf("expected 4 history entries, got %d err=%v", len(hist), err)
	}

	// Check Inline Blame
	blame, err := svc.GetBlame(repo, "notes.txt")
	if err != nil || len(blame) != 4 {
		t.Fatalf("expected 4 blame lines, got %d err=%v", len(blame), err)
	}
	if blame[0].Author != "Scarp Tester" || blame[0].Line != 1 {
		t.Fatalf("unexpected blame[0]: %+v", blame[0])
	}

	// Interactive Rebase from base commit: reword #2, squash #3 into #2, drop #4!
	baseHash := hist[3].Hash
	todo, err := svc.GetRebaseTodo(repo, baseHash)
	if err != nil || len(todo) != 3 {
		t.Fatalf("expected 3 todo items, got %d err=%v", len(todo), err)
	}

	todo[0].Action = "reword"
	todo[0].NewMessage = "combined 2+3"
	todo[1].Action = "squash"
	todo[1].NewMessage = "combined 2+3 final"
	todo[2].Action = "drop"

	res, err := svc.ExecuteInteractiveRebase(repo, baseHash, todo)
	if err != nil || res != "ok" {
		t.Fatalf("ExecuteInteractiveRebase failed: res=%q err=%v", res, err)
	}

	afterLog, err := svc.GetLog(repo, "main", "", false, false, "", "", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(afterLog) != 2 {
		t.Fatalf("expected 2 commits after squash+drop, got %d: %+v", len(afterLog), afterLog)
	}
	if afterLog[0].Subject != "combined 2+3 final" {
		t.Fatalf("expected squashed message 'combined 2+3 final', got %q", afterLog[0].Subject)
	}
}

func TestRebaseOntoAndCheckoutAndRebase(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	writeAndCommit := func(file, content, msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := svc.StageAll(repo); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Commit(repo, msg, false); err != nil {
			t.Fatal(err)
		}
	}

	writeAndCommit("base.txt", "base\n", "base commit")
	if err := svc.CreateBranch(repo, "feat", "", true); err != nil {
		t.Fatal(err)
	}
	writeAndCommit("feat.txt", "feat\n", "feat commit")

	if err := svc.CheckoutBranch(repo, "main"); err != nil {
		t.Fatal(err)
	}
	writeAndCommit("main2.txt", "main2\n", "main second commit")

	// From main, CheckoutAndRebase feat onto main!
	res, err := svc.CheckoutAndRebase(repo, "feat", "main")
	if err != nil || res != "ok" {
		t.Fatalf("CheckoutAndRebase failed: res=%q err=%v", res, err)
	}
	status, err := svc.GetStatus(repo)
	if err != nil || status.Branch != "feat" {
		t.Fatalf("expected branch feat after CheckoutAndRebase, got %+v err=%v", status, err)
	}
	// feat should now have both main2.txt and feat.txt in linear history (3 commits on feat)
	logEntries, err := svc.GetLog(repo, "feat", "", false, false, "", "", "", 10)
	if err != nil || len(logEntries) != 3 {
		t.Fatalf("expected 3 linear commits on feat, got %d err=%v", len(logEntries), err)
	}
	if logEntries[0].Subject != "feat commit" || logEntries[1].Subject != "main second commit" {
		t.Fatalf("unexpected rebased commit order: %+v", logEntries)
	}
}

func TestGetRebaseTodoFromCommitAndMultiSquash(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	writeAndCommit := func(file, content, msg string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := svc.StageAll(repo); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Commit(repo, msg, false); err != nil {
			t.Fatal(err)
		}
		h, err := runGitOK(repo, "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(h)
	}

	writeAndCommit("a.txt", "a\n", "c1 base")
	c2 := writeAndCommit("b.txt", "b\n", "c2 start here")
	writeAndCommit("c.txt", "c\n", "c3 middle")
	writeAndCommit("d.txt", "d\n", "c4 top")

	// GetRebaseTodoFromCommit(c2) must INCLUDE c2, c3, c4 (3 commits)!
	plan, err := svc.GetRebaseTodoFromCommit(repo, c2)
	if err != nil {
		t.Fatalf("GetRebaseTodoFromCommit failed: %v", err)
	}
	if len(plan.Items) != 3 || plan.Items[0].Subject != "c2 start here" || plan.Items[2].Subject != "c4 top" {
		t.Fatalf("unexpected plan items: %+v", plan)
	}

	// Squash c3 and c4 into c2 with one combined message!
	plan.Items[1].Action = "squash"
	plan.Items[2].Action = "squash"
	plan.Items[2].NewMessage = "combined c2+c3+c4"

	res, err := svc.ExecuteInteractiveRebase(repo, plan.OntoHash, plan.Items)
	if err != nil || res != "ok" {
		t.Fatalf("ExecuteInteractiveRebase multi-squash failed: res=%q err=%v", res, err)
	}

	entries, err := svc.GetLog(repo, "main", "", false, false, "", "", "", 10)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 commits after 3-way squash, got %d err=%v", len(entries), err)
	}
	if entries[0].Subject != "combined c2+c3+c4" || entries[1].Subject != "c1 base" {
		t.Fatalf("unexpected log after squash: %+v", entries)
	}
}

func TestRebaseConflictSafetyGateAndContext(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	writeAndCommit := func(file, content, msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := svc.StageAll(repo); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Commit(repo, msg, false); err != nil {
			t.Fatal(err)
		}
	}

	writeAndCommit("shared.txt", "line1\n", "base")
	if err := svc.CreateBranch(repo, "feat", "", true); err != nil {
		t.Fatal(err)
	}
	writeAndCommit("shared.txt", "feat-version\n", "feat edit")

	if err := svc.CheckoutBranch(repo, "main"); err != nil {
		t.Fatal(err)
	}
	writeAndCommit("shared.txt", "main-version\n", "main edit")

	// Switch back to feat and rebase onto main -> must pause on conflict!
	if err := svc.CheckoutBranch(repo, "feat"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.RebaseOnto(repo, "main")
	if err != nil || res != "conflicts" {
		t.Fatalf("expected conflicts from RebaseOnto, got res=%q err=%v", res, err)
	}

	cf, err := svc.GetConflictFile(repo, "shared.txt")
	if err != nil {
		t.Fatalf("GetConflictFile failed: %v", err)
	}
	if cf.Context.State != "rebasing" || cf.Context.RebaseStep != 1 || cf.Context.RebaseTotal != 1 || cf.Context.CommitSubject != "feat edit" {
		t.Fatalf("unexpected conflict context: %+v", cf.Context)
	}

	// Safety gate: ResolveConflict MUST refuse content that still has conflict markers!
	if err := svc.ResolveConflict(repo, "shared.txt", cf.WorkingContent, true); err == nil {
		t.Fatalf("expected ResolveConflict to reject unresolved conflict markers")
	}

	// Clean resolution succeeds and ContinueOperation completes the rebase.
	if err := svc.ResolveConflict(repo, "shared.txt", "main-version\nfeat-version\n", true); err != nil {
		t.Fatalf("ResolveConflict with clean content failed: %v", err)
	}
	contRes, err := svc.ContinueOperation(repo)
	if err != nil || contRes != "ok" {
		t.Fatalf("ContinueOperation failed: res=%q err=%v", contRes, err)
	}
	status, _ := svc.GetStatus(repo)
	if status.State != "normal" {
		t.Fatalf("expected normal state after ContinueOperation, got %q", status.State)
	}
}

func TestAbortMidResolutionRestoresEverything(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	writeAndCommit := func(files map[string]string, msg string) {
		t.Helper()
		for name, content := range files {
			if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := svc.StageAll(repo); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Commit(repo, msg, false); err != nil {
			t.Fatal(err)
		}
	}

	writeAndCommit(map[string]string{"f1.txt": "base1\n", "f2.txt": "base2\n"}, "base")
	if err := svc.CreateBranch(repo, "feat", "", true); err != nil {
		t.Fatal(err)
	}
	writeAndCommit(map[string]string{"f1.txt": "feat1\n", "f2.txt": "feat2\n"}, "feat change")
	origFeatHead, _ := runGitOK(repo, "rev-parse", "HEAD")

	if err := svc.CheckoutBranch(repo, "main"); err != nil {
		t.Fatal(err)
	}
	writeAndCommit(map[string]string{"f1.txt": "main1\n", "f2.txt": "main2\n"}, "main change")

	// Start rebasing feat onto main -> 2 conflicted files (f1.txt and f2.txt)
	if err := svc.CheckoutBranch(repo, "feat"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.RebaseOnto(repo, "main")
	if err != nil || res != "conflicts" {
		t.Fatalf("expected conflicts, got res=%q err=%v", res, err)
	}

	// Simulate user starting resolution: resolves and stages f1.txt, then decides to ABORT the whole rebase!
	if err := svc.ResolveConflict(repo, "f1.txt", "manually-merged-f1\n", true); err != nil {
		t.Fatalf("ResolveConflict(f1) failed: %v", err)
	}

	msg, err := svc.AbortOperation(repo)
	if err != nil {
		t.Fatalf("AbortOperation failed: %v", err)
	}
	if msg == "" {
		t.Fatalf("expected non-empty abort message")
	}

	// Verify everything is back to exact pre-rebase state: branch=feat, HEAD=origFeatHead, state=normal, both files restored!
	status, _ := svc.GetStatus(repo)
	if status.State != "normal" || status.Branch != "feat" {
		t.Fatalf("expected normal state on feat after abort, got %+v", status)
	}
	afterHead, _ := runGitOK(repo, "rev-parse", "HEAD")
	if strings.TrimSpace(afterHead) != strings.TrimSpace(origFeatHead) {
		t.Fatalf("HEAD not restored: want %q got %q", origFeatHead, afterHead)
	}
	b1, _ := os.ReadFile(filepath.Join(repo, "f1.txt"))
	b2, _ := os.ReadFile(filepath.Join(repo, "f2.txt"))
	if string(b1) != "feat1\n" || string(b2) != "feat2\n" {
		t.Fatalf("files not restored after abort: f1=%q f2=%q", string(b1), string(b2))
	}
}
