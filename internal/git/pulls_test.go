package git

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func fakeGitHub(t *testing.T, pulls map[int]map[string]any) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case path == "/user":
			_, _ = w.Write([]byte(`{"login":"igor"}`))
		case path == "/repos/acme/app/pulls" && r.Method == http.MethodGet:
			list := []map[string]any{}
			for _, p := range pulls {
				list = append(list, p)
			}
			_ = json.NewEncoder(w).Encode(list)
		case path == "/repos/acme/app/pulls" && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 99, "title": body["title"], "state": "open",
				"head": map[string]any{"ref": body["head"]}, "base": map[string]any{"ref": body["base"]}, "user": map[string]any{"login": "igor"},
			})
		case strings.HasPrefix(path, "/repos/acme/app/pulls/") && strings.Count(path, "/") == 5:
			var n int
			_, _ = fmt.Sscanf(path, "/repos/acme/app/pulls/%d", &n)
			p, ok := pulls[n]
			if !ok {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"message":"Not Found"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(p)
		case strings.HasSuffix(path, "/check-runs"):
			_, _ = w.Write([]byte(`{"check_runs":[{"name":"ci","status":"completed","conclusion":"success"},{"name":"lint","status":"completed","conclusion":"failure"}]}`))
		case strings.HasSuffix(path, "/status"):
			_, _ = w.Write([]byte(`{"statuses":[{"context":"deploy","state":"pending"}]}`))
		case strings.HasSuffix(path, "/reviews"):
			_, _ = w.Write([]byte(`[{"user":{"login":"ann"},"state":"APPROVED","submitted_at":"2026-01-02T00:00:00Z","body":"LGTM"}]`))
		case strings.HasSuffix(path, "/comments"):
			_, _ = w.Write([]byte(`[{"user":{"login":"bob"},"body":"hi","created_at":"2026-01-01T00:00:00Z"}]`))
		case strings.HasSuffix(path, "/files"):
			_, _ = w.Write([]byte(`[{"filename":"a.go","status":"modified","additions":1,"deletions":0,"patch":"@@ -1 +1 @@\n-a\n+b"}]`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &auth
}

func pr(number int, headRef, headRepo, sha string) map[string]any {
	return map[string]any{
		"number": number, "title": fmt.Sprintf("PR %d", number), "state": "open",
		"user": map[string]any{"login": "igor"},
		"head": map[string]any{"ref": headRef, "sha": sha, "repo": map[string]any{"full_name": headRepo}},
		"base": map[string]any{"ref": "main", "repo": map[string]any{"full_name": "acme/app"}},
		"body": "Body", "html_url": "https://github.com/acme/app/pull/" + fmt.Sprint(number),
	}
}

func TestPullRequestsAgainstFakeGitHub(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "tok123")
	t.Setenv("GH_TOKEN", "")

	// "origin" is a local bare repo, addressed through a github.com URL via insteadOf.
	work := initTestRepo(t)
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGit := func(dir string, args ...string) string {
		t.Helper()
		out, err := runGitOK(dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(out)
	}
	mustGit(work, "add", ".")
	mustGit(work, "commit", "-m", "base")
	mustGit(work, "checkout", "-b", "feature")
	_ = os.WriteFile(filepath.Join(work, "a.txt"), []byte("feature\n"), 0o644)
	mustGit(work, "commit", "-am", "feature work")
	featureSHA := mustGit(work, "rev-parse", "HEAD")
	mustGit(work, "checkout", "main")

	bare := filepath.Join(t.TempDir(), "origin.git")
	mustGit(work, "clone", "--bare", work, bare)
	mustGit(bare, "update-ref", "refs/pull/7/head", featureSHA)
	mustGit(bare, "update-ref", "refs/pull/8/head", featureSHA)

	clone := filepath.Join(t.TempDir(), "clone")
	mustGit(work, "clone", bare, clone)
	mustGit(clone, "remote", "set-url", "origin", "https://github.com/acme/app.git")
	mustGit(clone, "config", "url.file://"+bare+".insteadOf", "https://github.com/acme/app.git")

	srv, auth := fakeGitHub(t, map[int]map[string]any{
		7: pr(7, "feature", "acme/app", featureSHA),
		8: pr(8, "main", "someone/app", featureSHA), // fork PR whose branch name collides with ours
	})
	old := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = old })

	s := NewService()
	st := s.GetGitHubAuthStatus(clone)
	if st.RepoSlug != "acme/app" || !st.HasToken || st.TokenSource != "env" || st.Login != "igor" {
		t.Fatalf("auth status = %+v", st)
	}

	list, err := s.ListPullRequests(clone, "open")
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}

	d, err := s.GetPullRequest(clone, 7)
	if err != nil {
		t.Fatal(err)
	}
	if d.IsFork || len(d.Checks) != 3 || d.Checks[0].Name != "lint" || len(d.Reviews) != 1 || len(d.Comments) < 2 {
		t.Fatalf("detail = %+v", d)
	}

	branch, err := s.CheckoutPullRequest(clone, 7)
	if err != nil || branch != "feature" {
		t.Fatalf("checkout 7: %q %v", branch, err)
	}
	if head := mustGit(clone, "rev-parse", "HEAD"); head != featureSHA {
		t.Fatalf("HEAD = %s, want %s", head, featureSHA)
	}

	branch, err = s.CheckoutPullRequest(clone, 8)
	if err != nil || branch != "pr/8" {
		t.Fatalf("fork checkout: %q %v", branch, err)
	}

	files, err := s.GetPullRequestFiles(clone, 7)
	if err != nil || len(files) != 1 || files[0].Filename != "a.go" {
		t.Fatalf("files = %+v, %v", files, err)
	}

	created, err := s.CreatePullRequest(clone, CreatePullRequestOptions{Base: "main", Head: "feature", Title: "New"})
	if err != nil || created.PR.Number != 99 || created.PR.HeadRef != "feature" {
		t.Fatalf("create = %+v, %v", created, err)
	}

	if _, err := s.GetPullRequest(clone, 404); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error, got %v", err)
	}
	if err := s.MergePullRequest(clone, 7, "octopus"); err == nil {
		t.Fatal("expected invalid merge method error")
	}

	for _, a := range *auth {
		if a != "Bearer tok123" {
			t.Fatalf("unexpected Authorization header %q", a)
		}
	}
}

func TestGitHubRepoRequiresGitHubOrigin(t *testing.T) {
	repo := initTestRepo(t)
	if _, _, err := NewService().githubRepo(repo); err == nil {
		t.Fatal("expected error without origin")
	}
	if _, err := runGitOK(repo, "remote", "add", "origin", "https://gitlab.com/a/b.git"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewService().githubRepo(repo); err == nil {
		t.Fatal("expected error for non-GitHub origin")
	}
}
