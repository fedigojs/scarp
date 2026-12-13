package git

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComputeMergeBlockers(t *testing.T) {
	f := false
	detail := &PullRequestDetail{
		PullRequestSummary: PullRequestSummary{
			Number:  12,
			State:   "open",
			Draft:   true,
			BaseRef: "main",
		},
		Mergeable: &f,
		Checks: []PullRequestCheck{
			{Name: "ci/build", Status: "completed", Conclusion: "failure"},
			{Name: "ci/lint", Status: "completed", Conclusion: "timed_out"},
			{Name: "ci/e2e", Status: "in_progress", Conclusion: ""},
		},
	}
	ms := &PullRequestMergeStatus{
		Mergeable:         "CONFLICTING",
		MergeStateStatus:  "BEHIND",
		ReviewDecision:    "CHANGES_REQUESTED",
		UnresolvedThreads: 2,
	}

	blockers := computeMergeBlockers(detail, ms)
	codes := map[string]string{}
	for _, b := range blockers {
		codes[b.Code] = b.Severity
	}
	for _, want := range []string{"draft", "conflicts", "changes_requested", "checks_failed", "checks_pending", "unresolved_threads", "behind"} {
		if _, ok := codes[want]; !ok {
			t.Fatalf("missing blocker %q in %+v", want, blockers)
		}
	}

	// Clean open PR has zero blockers.
	tr := true
	clean := &PullRequestDetail{
		PullRequestSummary: PullRequestSummary{Number: 13, State: "open", BaseRef: "main"},
		Mergeable:          &tr,
		Checks:             []PullRequestCheck{{Name: "ci", Status: "completed", Conclusion: "success"}},
	}
	cleanMS := &PullRequestMergeStatus{Mergeable: "MERGEABLE", MergeStateStatus: "CLEAN", ReviewDecision: "APPROVED"}
	if got := computeMergeBlockers(clean, cleanMS); len(got) != 0 {
		t.Fatalf("expected 0 blockers for clean PR, got %+v", got)
	}

	// Closed PR never emits blockers.
	detail.State = "closed"
	if got := computeMergeBlockers(detail, ms); len(got) != 0 {
		t.Fatalf("expected 0 blockers for closed PR, got %+v", got)
	}
}

func TestMergePullRequestWithOptionsAndAutoMerge(t *testing.T) {
	var mergeBody map[string]any
	var deletedRefPath string
	var gqlOps []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/repos/acme/app/pulls/15/merge":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &mergeBody)
			_, _ = w.Write([]byte(`{"sha":"deadbeef","merged":true,"message":"Pull Request successfully merged"}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/repos/acme/app/git/refs/heads/"):
			deletedRefPath = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/repos/acme/app/pulls/15/update-branch":
			_, _ = w.Write([]byte(`{"message":"Updating pull request branch."}`))
		case r.Method == http.MethodPost && r.URL.Path == "/graphql":
			b, _ := io.ReadAll(r.Body)
			var req struct {
				Query     string         `json:"query"`
				Variables map[string]any `json:"variables"`
			}
			_ = json.Unmarshal(b, &req)
			switch {
			case strings.Contains(req.Query, "enablePullRequestAutoMerge"):
				gqlOps = append(gqlOps, "enable:"+req.Variables["method"].(string))
				_, _ = w.Write([]byte(`{"data":{"enablePullRequestAutoMerge":{"pullRequest":{"id":"PR_1"}}}}`))
			case strings.Contains(req.Query, "disablePullRequestAutoMerge"):
				gqlOps = append(gqlOps, "disable")
				_, _ = w.Write([]byte(`{"data":{"disablePullRequestAutoMerge":{"pullRequest":{"id":"PR_1"}}}}`))
			default:
				http.Error(w, "unexpected graphql query", http.StatusBadRequest)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	repo := initReviewTestRepo(t, srv.URL)
	svc := NewService()

	// Invalid merge method rejected.
	if _, err := svc.MergePullRequestWithOptions(repo, 15, MergePullRequestOptions{Method: "fast-forward"}); err == nil {
		t.Fatal("expected error for invalid merge method")
	}

	// Squash with custom message + delete feature branch.
	res, err := svc.MergePullRequestWithOptions(repo, 15, MergePullRequestOptions{
		Method:        "squash",
		CommitTitle:   "feat: add search (#15)",
		CommitMessage: "Detailed squash body",
		SHA:           "abc123",
		DeleteBranch:  true,
		HeadRef:       "feat/search",
		BaseRef:       "main",
	})
	if err != nil {
		t.Fatalf("MergePullRequestWithOptions: %v", err)
	}
	if !res.Merged || res.SHA != "deadbeef" || !res.BranchDeleted {
		t.Fatalf("unexpected merge result: %+v", res)
	}
	if mergeBody["commit_title"] != "feat: add search (#15)" || mergeBody["commit_message"] != "Detailed squash body" || mergeBody["sha"] != "abc123" {
		t.Fatalf("unexpected merge payload: %+v", mergeBody)
	}
	if deletedRefPath != "/repos/acme/app/git/refs/heads/feat/search" {
		t.Fatalf("expected ref deletion path, got %q", deletedRefPath)
	}

	// Fork PR must NOT attempt to delete head branch in upstream repo.
	deletedRefPath = ""
	resFork, err := svc.MergePullRequestWithOptions(repo, 15, MergePullRequestOptions{
		Method:       "merge",
		DeleteBranch: true,
		HeadRef:      "feat/search",
		BaseRef:      "main",
		IsFork:       true,
	})
	if err != nil {
		t.Fatalf("MergePullRequestWithOptions fork: %v", err)
	}
	if deletedRefPath != "" || resFork.BranchDeleted {
		t.Fatalf("fork branch should not be deleted, got path=%q res=%+v", deletedRefPath, resFork)
	}

	// Remote Update Branch (merge).
	upd, err := svc.UpdatePullRequestBranch(repo, 15, "merge", "abc123")
	if err != nil {
		t.Fatalf("UpdatePullRequestBranch: %v", err)
	}
	if upd.Status != "updated" {
		t.Fatalf("expected updated status, got %+v", upd)
	}

	// Enable & Disable Auto-Merge.
	if err := svc.EnablePullRequestAutoMerge(repo, AutoMergeOptions{
		PullRequestID: "PR_1",
		Method:        "squash",
		CommitTitle:   "feat: auto",
	}); err != nil {
		t.Fatalf("EnablePullRequestAutoMerge: %v", err)
	}
	if err := svc.DisablePullRequestAutoMerge(repo, "PR_1"); err != nil {
		t.Fatalf("DisablePullRequestAutoMerge: %v", err)
	}
	if strings.Join(gqlOps, ",") != "enable:SQUASH,disable" {
		t.Fatalf("unexpected auto-merge gql ops: %v", gqlOps)
	}
}

func TestResolvePullRequestConflictsLocally(t *testing.T) {
	// Set up a real bare remote + working clone with conflicting main and PR #9 branches.
	bare := t.TempDir()
	runGitOrFail(t, bare, "init", "--bare", "-b", "main")

	seed := t.TempDir()
	runGitOrFail(t, seed, "clone", bare, ".")
	runGitOrFail(t, seed, "config", "user.name", "Test")
	runGitOrFail(t, seed, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(seed, "app.txt"), []byte("line1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitOrFail(t, seed, "add", ".")
	runGitOrFail(t, seed, "commit", "-m", "init")
	runGitOrFail(t, seed, "push", "-u", "origin", "main")

	// Create PR branch with conflicting edit to app.txt.
	runGitOrFail(t, seed, "checkout", "-b", "feat/conflict")
	if err := os.WriteFile(filepath.Join(seed, "app.txt"), []byte("from-pr\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitOrFail(t, seed, "commit", "-am", "pr edit")
	runGitOrFail(t, seed, "push", "origin", "HEAD:refs/heads/feat/conflict", "HEAD:refs/pull/9/head")

	// Advance main with a conflicting edit.
	runGitOrFail(t, seed, "checkout", "main")
	if err := os.WriteFile(filepath.Join(seed, "app.txt"), []byte("from-main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitOrFail(t, seed, "commit", "-am", "main edit")
	runGitOrFail(t, seed, "push", "origin", "main")

	// Mock GitHub API returning PR #9 metadata.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/9":
			_, _ = w.Write([]byte(`{
				"number": 9, "title": "Conflicting PR", "state": "open",
				"user": {"login": "alice"},
				"head": {"ref": "feat/conflict", "sha": "111", "repo": {"full_name": "acme/app"}},
				"base": {"ref": "main"},
				"mergeable": false, "mergeable_state": "dirty"
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/graphql":
			_, _ = w.Write([]byte(`{"data":{"repository":{"pullRequest":{"id":"PR_9","reviewThreads":{"nodes":[]}}}}}`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer srv.Close()

	// Use a fresh clone whose origin points to bare, plus override GitHub slug via githubAPIBase + remote URL trick:
	// Set origin push/fetch to bare via url.insteadOf so origin URL looks like github.com/acme/app!
	work := t.TempDir()
	runGitOrFail(t, work, "clone", bare, ".")
	runGitOrFail(t, work, "config", "user.name", "Test")
	runGitOrFail(t, work, "config", "user.email", "test@example.com")
	runGitOrFail(t, work, "remote", "set-url", "origin", "https://github.com/acme/app.git")
	runGitOrFail(t, work, "config", "url."+bare+".insteadOf", "https://github.com/acme/app.git")

	t.Setenv("HOME", t.TempDir())
	t.Setenv("GITHUB_TOKEN", "test-token")
	prev := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = prev })

	svc := NewService()

	// 1. Dirty working tree must be refused without touching edits.
	dirtyFile := filepath.Join(work, "uncommitted.txt")
	if err := os.WriteFile(dirtyFile, []byte("keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolvePullRequestConflictsLocally(work, 9, "merge"); err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("expected dirty working tree error, got %v", err)
	}
	_ = os.Remove(dirtyFile)

	// 2. Clean tree triggers merge conflicts and reports conflicted file.
	res, err := svc.ResolvePullRequestConflictsLocally(work, 9, "merge")
	if err != nil {
		t.Fatalf("ResolvePullRequestConflictsLocally: %v", err)
	}
	if res.Status != "conflicts" || res.Branch != "feat/conflict" {
		t.Fatalf("expected conflicts on feat/conflict, got %+v", res)
	}
	if len(res.ConflictFiles) != 1 || res.ConflictFiles[0] != "app.txt" {
		t.Fatalf("expected conflict in app.txt, got %v", res.ConflictFiles)
	}
}

func TestGetPullRequestActivity(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{
			"data": {
				"viewer": {"login": "alice"},
				"reviewRequested": {
					"nodes": [
						{"number": 21, "title": "Fix cache", "url": "https://github.com/acme/app/pull/21", "isDraft": false, "updatedAt": "2026-01-01T10:00:00Z", "author": {"login": "bob"}}
					]
				},
				"authored": {
					"nodes": [
						{
							"number": 22, "title": "Add merge UI", "url": "https://github.com/acme/app/pull/22", "isDraft": false, "updatedAt": "2026-01-01T11:00:00Z", "author": {"login": "alice"},
							"comments": {"totalCount": 2},
							"reviewThreads": {"nodes": [{"comments": {"totalCount": 3}}, {"comments": {"totalCount": 1}}]},
							"reviews": {"nodes": [
								{"state": "COMMENTED", "submittedAt": "2026-01-01T10:30:00Z", "author": {"login": "alice"}},
								{"state": "CHANGES_REQUESTED", "submittedAt": "2026-01-01T10:15:00Z", "author": {"login": "bob"}}
							]},
							"commits": {"nodes": [{"commit": {"statusCheckRollup": {
								"state": "FAILURE",
								"contexts": {"nodes": [
									{"name": "go-test", "status": "COMPLETED", "conclusion": "FAILURE"},
									{"name": "lint", "status": "COMPLETED", "conclusion": "SUCCESS"},
									{"context": "ci/e2e", "state": "ERROR"}
								]}
							}}}]}
						}
					]
				}
			}
		}`))
	}))
	defer srv.Close()

	repo := initReviewTestRepo(t, srv.URL)
	svc := NewService()

	snap, err := svc.GetPullRequestActivity(repo)
	if err != nil {
		t.Fatalf("GetPullRequestActivity: %v", err)
	}
	if snap.Viewer != "alice" || snap.Repo != "acme/app" {
		t.Fatalf("unexpected viewer/repo: %+v", snap)
	}
	if len(snap.ReviewRequested) != 1 || snap.ReviewRequested[0].Number != 21 || snap.ReviewRequested[0].Author != "bob" {
		t.Fatalf("unexpected reviewRequested: %+v", snap.ReviewRequested)
	}
	if len(snap.Authored) != 1 {
		t.Fatalf("expected 1 authored PR, got %+v", snap.Authored)
	}
	a := snap.Authored[0]
	if a.CommentCount != 6 {
		t.Fatalf("expected 2+3+1=6 comments, got %d", a.CommentCount)
	}
	if a.LatestReviewAuthor != "bob" || a.LatestReviewState != "CHANGES_REQUESTED" {
		t.Fatalf("expected bob's CHANGES_REQUESTED (skipping alice's own review), got %+v", a)
	}
	if strings.Join(a.FailingChecks, ",") != "ci/e2e,go-test" {
		t.Fatalf("expected sorted failing checks [ci/e2e go-test], got %v", a.FailingChecks)
	}
}

func runGitOrFail(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, stderr, err := runGit(dir, "", args...); err != nil {
		t.Fatalf("git %v failed: %v (%s)", args, err, stderr)
	}
}
