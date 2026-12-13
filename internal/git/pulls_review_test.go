package git

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func initReviewTestRepo(t *testing.T, srvURL string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GITHUB_TOKEN", "ghp_test_review_token")

	prev := githubAPIBase
	githubAPIBase = srvURL
	t.Cleanup(func() { githubAPIBase = prev })

	repo := initTestRepo(t)
	if _, err := runGitOK(repo, "remote", "add", "origin", "git@github.com:acme/app.git"); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestPullRequestReviewThreadsRepliesResolveAndSubmit(t *testing.T) {
	var mu sync.Mutex
	var lastLineComment map[string]any
	var lastReply map[string]any
	var lastReview map[string]any
	var lastGraphQL map[string]any
	failResolveWithGraphQLError := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/graphql" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastGraphQL = body
			failResolve := failResolveWithGraphQLError
			mu.Unlock()
			q, _ := body["query"].(string)
			switch {
			case strings.Contains(q, "reviewThreads"):
				_, _ = w.Write([]byte(`{
				  "data": {
				    "repository": {
				      "pullRequest": {
				        "reviewThreads": {
				          "nodes": [{
				            "id": "PRRT_1",
				            "path": "pkg/a.go",
				            "line": 12,
				            "startLine": 10,
				            "originalLine": 12,
				            "diffSide": "RIGHT",
				            "isResolved": false,
				            "isOutdated": false,
				            "resolvedBy": null,
				            "comments": {
				              "nodes": [{
				                "databaseId": 501,
				                "id": "PRRC_501",
				                "author": {"login": "ann"},
				                "body": "Please rename\n` + "```suggestion" + `\nfunc greet() {}\n` + "```" + `",
				                "createdAt": "2026-01-01T10:00:00Z",
				                "url": "https://github.com/acme/app/pull/7#discussion_r501",
				                "outdated": false
				              }]
				            }
				          }]
				        }
				      }
				    }
				  }
				}`))
			case strings.Contains(q, "resolveReviewThread"):
				if failResolve {
					_, _ = w.Write([]byte(`{"data":null,"errors":[{"message":"Viewer does not have permission to resolve thread"}]}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":{"resolveReviewThread":{"thread":{"id":"PRRT_1","isResolved":true}}}}`))
			case strings.Contains(q, "unresolveReviewThread"):
				_, _ = w.Write([]byte(`{"data":{"unresolveReviewThread":{"thread":{"id":"PRRT_1","isResolved":false}}}}`))
			default:
				w.WriteHeader(400)
			}
		case r.URL.Path == "/repos/acme/app/pulls/7" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"number":7,"title":"Fix","state":"open","head":{"ref":"feat","sha":"abc1234"},"base":{"ref":"main"},"user":{"login":"igor"}}`))
		case r.URL.Path == "/repos/acme/app/pulls/7/comments" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastLineComment = body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":601,"node_id":"PRRC_601","user":{"login":"igor"},"body":"nit","created_at":"2026-01-01T11:00:00Z","path":"pkg/a.go","line":14,"start_line":12,"side":"RIGHT"}`))
		case r.URL.Path == "/repos/acme/app/pulls/7/comments/501/replies" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastReply = body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":602,"node_id":"PRRC_602","user":{"login":"igor"},"body":"Done!","created_at":"2026-01-01T11:05:00Z","path":"pkg/a.go","line":12,"side":"RIGHT"}`))
		case r.URL.Path == "/repos/acme/app/pulls/7/reviews" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			lastReview = body
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":900,"state":"CHANGES_REQUESTED"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	repo := initReviewTestRepo(t, srv.URL)
	svc := NewService()

	// 1. Fetch threads via GraphQL
	threads, err := svc.GetPullRequestThreads(repo, 7)
	if err != nil {
		t.Fatalf("GetPullRequestThreads: %v", err)
	}
	if len(threads) != 1 || threads[0].ID != "PRRT_1" || threads[0].StartLine != 10 || threads[0].Line != 12 {
		t.Fatalf("unexpected threads: %+v", threads)
	}
	if len(threads[0].Comments) != 1 || threads[0].Comments[0].ID != 501 {
		t.Fatalf("unexpected thread comments: %+v", threads[0].Comments)
	}

	// 2. Post multi-line diff comment
	created, err := svc.CreatePullRequestLineComment(repo, 7, DraftReviewComment{
		Path: "pkg/a.go", StartLine: 12, Line: 14, Side: "RIGHT", Body: "nit",
	})
	if err != nil {
		t.Fatalf("CreatePullRequestLineComment: %v", err)
	}
	if created.ID != 601 || created.StartLine != 12 || created.Line != 14 {
		t.Fatalf("unexpected created comment: %+v", created)
	}
	mu.Lock()
	if lastLineComment["commit_id"] != "abc1234" || lastLineComment["start_line"] != float64(12) {
		t.Fatalf("unexpected line comment payload: %+v", lastLineComment)
	}
	mu.Unlock()

	// Reject inverted line range
	if _, err := svc.CreatePullRequestLineComment(repo, 7, DraftReviewComment{
		Path: "pkg/a.go", StartLine: 15, Line: 12, Side: "RIGHT", Body: "bad",
	}); err == nil {
		t.Fatal("expected error for startLine >= line")
	}

	// 3. Reply to thread
	reply, err := svc.ReplyToPullRequestThread(repo, 7, 501, "Done!")
	if err != nil {
		t.Fatalf("ReplyToPullRequestThread: %v", err)
	}
	if reply.ID != 602 || lastReply["body"] != "Done!" {
		t.Fatalf("unexpected reply: %+v payload=%+v", reply, lastReply)
	}

	// 4. Resolve & Unresolve + GraphQL HTTP-200 error surfacing
	if err := svc.SetPullRequestThreadResolved(repo, "PRRT_1", true); err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if err := svc.SetPullRequestThreadResolved(repo, "PRRT_1", false); err != nil {
		t.Fatalf("unresolve failed: %v", err)
	}
	mu.Lock()
	if q, _ := lastGraphQL["query"].(string); !strings.Contains(q, "unresolveReviewThread") {
		t.Fatalf("expected unresolveReviewThread mutation, got %q", q)
	}
	failResolveWithGraphQLError = true
	mu.Unlock()
	if err := svc.SetPullRequestThreadResolved(repo, "PRRT_1", true); err == nil || !strings.Contains(err.Error(), "permission") {
		t.Fatalf("expected GraphQL error to be surfaced, got: %v", err)
	}

	// 5. Submit review validation + batched inline comments
	if err := svc.SubmitPullRequestReview(repo, 7, SubmitReviewOptions{Event: "REQUEST_CHANGES"}); err == nil {
		t.Fatal("expected error when REQUEST_CHANGES has empty body and no comments")
	}
	if err := svc.SubmitPullRequestReview(repo, 7, SubmitReviewOptions{Event: "BOGUS"}); err == nil {
		t.Fatal("expected error for unknown review event")
	}
	if err := svc.SubmitPullRequestReview(repo, 7, SubmitReviewOptions{
		Event:    "REQUEST_CHANGES",
		Body:     "Please address these two items.",
		CommitID: "abc1234",
		Comments: []DraftReviewComment{
			{Path: "pkg/a.go", Line: 20, Side: "RIGHT", Body: "check error"},
		},
	}); err != nil {
		t.Fatalf("SubmitPullRequestReview failed: %v", err)
	}
	mu.Lock()
	if lastReview["event"] != "REQUEST_CHANGES" {
		t.Fatalf("unexpected review payload: %+v", lastReview)
	}
	if cs, ok := lastReview["comments"].([]any); !ok || len(cs) != 1 {
		t.Fatalf("expected 1 batched comment in review payload, got: %+v", lastReview["comments"])
	}
	mu.Unlock()
}

func TestApplyPullRequestSuggestionAndSecurityGuards(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	// Create a regular file with LF endings
	src := filepath.Join(repo, "pkg", "hello.go")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := "package pkg\n\nfunc hi() string {\n\treturn \"old\"\n}\n"
	if err := os.WriteFile(src, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Single-line replacement
	if err := svc.ApplyPullRequestSuggestion(repo, ApplySuggestionOptions{
		Path: "pkg/hello.go", Line: 4, Body: "\treturn \"new\"",
	}); err != nil {
		t.Fatalf("single-line apply failed: %v", err)
	}
	got, _ := os.ReadFile(src)
	if string(got) != "package pkg\n\nfunc hi() string {\n\treturn \"new\"\n}\n" {
		t.Fatalf("unexpected content after single-line apply: %q", string(got))
	}

	// 2. Multi-line replacement (lines 3..5 -> 2 lines)
	if err := svc.ApplyPullRequestSuggestion(repo, ApplySuggestionOptions{
		Path: "pkg/hello.go", StartLine: 3, Line: 5, Body: "func hi() string { return \"compact\" }",
	}); err != nil {
		t.Fatalf("multi-line apply failed: %v", err)
	}
	got, _ = os.ReadFile(src)
	if string(got) != "package pkg\n\nfunc hi() string { return \"compact\" }\n" {
		t.Fatalf("unexpected content after multi-line apply: %q", string(got))
	}

	// 3. Empty suggestion body deletes the targeted line cleanly
	if err := svc.ApplyPullRequestSuggestion(repo, ApplySuggestionOptions{
		Path: "pkg/hello.go", Line: 2, Body: "",
	}); err != nil {
		t.Fatalf("deletion suggestion failed: %v", err)
	}
	got, _ = os.ReadFile(src)
	if string(got) != "package pkg\nfunc hi() string { return \"compact\" }\n" {
		t.Fatalf("unexpected content after delete apply: %q", string(got))
	}

	// 4. Preserve CRLF line endings
	crlfFile := filepath.Join(repo, "win.txt")
	_ = os.WriteFile(crlfFile, []byte("one\r\ntwo\r\nthree\r\n"), 0o644)
	if err := svc.ApplyPullRequestSuggestion(repo, ApplySuggestionOptions{
		Path: "win.txt", Line: 2, Body: "TWO",
	}); err != nil {
		t.Fatalf("CRLF apply failed: %v", err)
	}
	got, _ = os.ReadFile(crlfFile)
	if string(got) != "one\r\nTWO\r\nthree\r\n" {
		t.Fatalf("expected CRLF preserved, got %q", string(got))
	}

	// 5. Failure modes: out-of-range line, missing file, path traversal, symlink escaping repo root
	if err := svc.ApplyPullRequestSuggestion(repo, ApplySuggestionOptions{
		Path: "pkg/hello.go", Line: 99, Body: "x",
	}); err == nil {
		t.Fatal("expected error when line exceeds file length")
	}

	if err := svc.ApplyPullRequestSuggestion(repo, ApplySuggestionOptions{
		Path: "does/not/exist.go", Line: 1, Body: "x",
	}); err == nil {
		t.Fatal("expected error for missing file")
	}

	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	_ = os.WriteFile(outsideFile, []byte("untouched\n"), 0o644)

	if err := svc.ApplyPullRequestSuggestion(repo, ApplySuggestionOptions{
		Path: "../secret.txt", Line: 1, Body: "pwned",
	}); err == nil {
		t.Fatal("expected error for path traversal")
	}

	escapeLink := filepath.Join(repo, "escape.txt")
	if err := os.Symlink(outsideFile, escapeLink); err != nil {
		t.Fatal(err)
	}
	if err := svc.ApplyPullRequestSuggestion(repo, ApplySuggestionOptions{
		Path: "escape.txt", Line: 1, Body: "pwned",
	}); err == nil {
		t.Fatal("expected error for symlink escaping repository root")
	}
	still, _ := os.ReadFile(outsideFile)
	if string(still) != "untouched\n" {
		t.Fatalf("outside file was modified through symlink! got %q", string(still))
	}
}
