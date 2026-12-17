package git

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"scarp/internal/gitaccounts"
)

type ghCall struct {
	Method, Path, Query, Auth string
	Body                      map[string]any
}

// fakeAPI serves GitHub API routes ("METHOD /path") and records every call.
func fakeAPI(t *testing.T, routes map[string]func(w http.ResponseWriter, r *http.Request, body map[string]any)) *[]ghCall {
	t.Helper()
	var mu sync.Mutex
	calls := &[]ghCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		*calls = append(*calls, ghCall{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization"), Body: body})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if h, ok := routes[r.Method+" "+r.URL.Path]; ok {
			h(w, r, body)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	t.Cleanup(srv.Close)
	old := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = old })
	return calls
}

func reply(status int, v any) func(w http.ResponseWriter, r *http.Request, body map[string]any) {
	return func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
}

// githubRepoFixture is a repo whose origin is github.com/acme/app, with the environment token
// "env-token" and no project account.
func githubRepoFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("GITHUB_TOKEN", "env-token")
	t.Setenv("GH_TOKEN", "")
	repo := initTestRepo(t)
	if _, err := runGitOK(repo, "remote", "add", "origin", "https://github.com/acme/app.git"); err != nil {
		t.Fatal(err)
	}
	return repo
}

func useProjectToken(t *testing.T, fn func(root, host string) (string, string, bool, error)) {
	t.Helper()
	old := projectAPIToken
	projectAPIToken = fn
	t.Cleanup(func() { projectAPIToken = old })
}

// A project bound to a Git account must talk to GitHub as that account even when another token
// is around (GITHUB_TOKEN, gh CLI), and must not fall back to one when the account can't be used.
func TestPullRequestsUseTheProjectAccount(t *testing.T) {
	repo := githubRepoFixture(t)
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"GET /user":                 reply(200, map[string]any{"login": "work-me"}),
		"GET /repos/acme/app/pulls": reply(200, []any{}),
	})
	s := NewService()

	useProjectToken(t, func(string, string) (string, string, bool, error) { return "work-token", "work", true, nil })
	st := s.GetGitHubAuthStatus(repo)
	if st.TokenSource != "project" || st.Account != "work" || st.Login != "work-me" {
		t.Fatalf("status = %+v", st)
	}
	if _, err := s.ListPullRequests(repo, "open"); err != nil {
		t.Fatal(err)
	}
	for _, c := range *calls {
		if c.Auth != "Bearer work-token" {
			t.Fatalf("%s %s sent %q, want the project account's token", c.Method, c.Path, c.Auth)
		}
	}

	*calls = nil
	useProjectToken(t, func(string, string) (string, string, bool, error) { return "", "", false, gitaccounts.ErrNoAccount })
	st = s.GetGitHubAuthStatus(repo)
	if !st.NeedsAccount || st.HasToken {
		t.Fatalf("unbound enforced project must ask for an account: %+v", st)
	}
	if _, err := s.CreatePullRequest(repo, CreatePullRequestOptions{Base: "main", Head: "f", Title: "x"}); !errors.Is(err, gitaccounts.ErrNoAccount) {
		t.Fatalf("create without account: %v", err)
	}
	useProjectToken(t, func(string, string) (string, string, bool, error) {
		return "", "lab", true, gitaccounts.ErrAccountHasNoToken
	})
	if err := s.CommentOnPullRequest(repo, 1, "hi"); !errors.Is(err, gitaccounts.ErrAccountHasNoToken) {
		t.Fatalf("comment with an unusable account: %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("nothing may reach GitHub without the project's account, got %+v", *calls)
	}
}

// Once the PR exists, failing to request reviewers or assign people must not turn into an error:
// the user would press Create again and get "already exists" (or a duplicate).
func TestCreatePullRequestReportsLaterFailuresAsWarnings(t *testing.T) {
	repo := githubRepoFixture(t)
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"POST /repos/acme/app/pulls": reply(201, map[string]any{
			"number": 12, "title": "T", "state": "open", "head": map[string]any{"ref": "feat"}, "base": map[string]any{"ref": "main"},
		}),
		// GitHub silently drops "ghost" (no access) from assignees.
		"PATCH /repos/acme/app/issues/12": reply(200, map[string]any{
			"labels": []any{map[string]any{"name": "bug"}}, "assignees": []any{map[string]any{"login": "ann"}},
		}),
		"POST /repos/acme/app/pulls/12/requested_reviewers": reply(422, map[string]any{
			"message": "Review cannot be requested from pull request author.",
		}),
	})
	s := NewService()
	res, err := s.CreatePullRequest(repo, CreatePullRequestOptions{
		Base: "main", Head: "feat", Title: "T", Labels: []string{"bug", "bug "}, Assignees: []string{"ann", "ghost"},
		Reviewers: []string{"me"}, Milestone: 3,
	})
	if err != nil {
		t.Fatalf("create must succeed once the PR exists: %v", err)
	}
	if res.PR.Number != 12 || len(res.PR.Labels) != 1 {
		t.Fatalf("pr = %+v", res.PR)
	}
	w := strings.Join(res.Warnings, "\n")
	if !strings.Contains(w, "ghost could not be assigned") || !strings.Contains(w, "Review cannot be requested") {
		t.Fatalf("warnings = %q", w)
	}
	for _, c := range *calls {
		if c.Method == "PATCH" {
			if fmt.Sprint(c.Body["labels"]) != "[bug]" || fmt.Sprint(c.Body["milestone"]) != "3" {
				t.Fatalf("issue patch = %+v", c.Body)
			}
		}
	}

	// A duplicate PR gets an answer the user can act on.
	fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"POST /repos/acme/app/pulls": reply(422, map[string]any{
			"message": "Validation Failed", "errors": []any{map[string]any{"message": "A pull request already exists for acme:feat."}},
		}),
	})
	if _, err := s.CreatePullRequest(repo, CreatePullRequestOptions{Base: "main", Head: "feat", Title: "T"}); err == nil || !strings.Contains(err.Error(), "already open") {
		t.Fatalf("duplicate: %v", err)
	}
}

// Saving a description must not overwrite an edit someone made on GitHub in the meantime.
func TestUpdatePullRequestRefusesToOverwriteOtherEdits(t *testing.T) {
	repo := githubRepoFixture(t)
	current := "Line one\r\nedited by Ann\r\n"
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"GET /repos/acme/app/pulls/5": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"number": 5, "state": "open", "body": current})
		},
		"PATCH /repos/acme/app/pulls/5": reply(200, map[string]any{"number": 5, "state": "open"}),
	})
	s := NewService()
	body, expect := "My new text", "Line one\n"
	if _, err := s.UpdatePullRequest(repo, 5, PullRequestUpdate{Body: &body, ExpectBody: &expect}); !errors.Is(err, ErrPullRequestChanged) {
		t.Fatalf("got %v, want ErrPullRequestChanged", err)
	}
	for _, c := range *calls {
		if c.Method == "PATCH" {
			t.Fatal("a stale description must not be sent")
		}
	}
	// Same text, only CRLF vs LF (browser edits): allowed.
	expect = "Line one\nedited by Ann"
	if _, err := s.UpdatePullRequest(repo, 5, PullRequestUpdate{Body: &body, ExpectBody: &expect}); err != nil {
		t.Fatal(err)
	}
	empty := "  "
	if _, err := s.UpdatePullRequest(repo, 5, PullRequestUpdate{Title: &empty}); err == nil {
		t.Fatal("an empty title must be refused")
	}
}

// GraphQL reports failures with HTTP 200 and an "errors" array.
func TestSetPullRequestDraftSurfacesGraphQLErrors(t *testing.T) {
	repo := githubRepoFixture(t)
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"GET /repos/acme/app/pulls/5": reply(200, map[string]any{"node_id": "PR_x", "draft": true, "state": "open"}),
		"POST /graphql": reply(200, map[string]any{
			"data": nil, "errors": []any{map[string]any{"message": "Resource not accessible by integration"}},
		}),
	})
	s := NewService()
	err := s.SetPullRequestDraft(repo, 5, false)
	if err == nil || !strings.Contains(err.Error(), "Resource not accessible") {
		t.Fatalf("got %v", err)
	}
	last := (*calls)[len(*calls)-1]
	if last.Body["variables"].(map[string]any)["id"] != "PR_x" || !strings.Contains(last.Body["query"].(string), "markPullRequestReadyForReview") {
		t.Fatalf("graphql call = %+v", last.Body)
	}
}

// Labels and assignable users beyond the first page must not disappear.
func TestPullRequestMetaReadsAllPages(t *testing.T) {
	repo := githubRepoFixture(t)
	labels := func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		page := r.URL.Query().Get("page")
		n := 100
		if page == "2" {
			n = 30
		}
		out := []any{}
		for i := 0; i < n; i++ {
			out = append(out, map[string]any{"name": fmt.Sprintf("l%s-%d", page, i), "color": "ff0000"})
		}
		_ = json.NewEncoder(w).Encode(out)
	}
	fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"GET /user":                      reply(200, map[string]any{"login": "me"}),
		"GET /repos/acme/app":            reply(200, map[string]any{"permissions": map[string]any{"push": true}}),
		"GET /repos/acme/app/assignees":  reply(200, []any{map[string]any{"login": "Zed"}, map[string]any{"login": "ann"}}),
		"GET /repos/acme/app/labels":     labels,
		"GET /repos/acme/app/milestones": reply(200, []any{map[string]any{"number": 1, "title": "Plugins"}}),
	})
	m, err := NewService().GetPullRequestMeta(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Labels) != 130 || m.Viewer != "me" || !m.CanPush || m.Assignable[0].Login != "ann" || len(m.Milestones) != 1 {
		t.Fatalf("meta: %d labels, %+v", len(m.Labels), m)
	}
}

// A cloned repository must not be able to pull a file from outside it into a PR description.
func TestPullRequestTemplatesSkipSymlinks(t *testing.T) {
	repo := t.TempDir()
	secret := filepath.Join(t.TempDir(), "id_rsa")
	if err := os.WriteFile(secret, []byte("PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(repo, ".github", "PULL_REQUEST_TEMPLATE"), 0o755))
	must(os.WriteFile(filepath.Join(repo, ".github", "Pull_Request_Template.md"), []byte("## Summary\r\n"), 0o644))
	must(os.WriteFile(filepath.Join(repo, ".github", "PULL_REQUEST_TEMPLATE", "bugfix.md"), []byte("## Bug"), 0o644))
	must(os.Symlink(secret, filepath.Join(repo, ".github", "PULL_REQUEST_TEMPLATE", "leak.md")))
	must(os.Symlink(secret, filepath.Join(repo, "pull_request_template.md")))
	must(os.Symlink(filepath.Dir(secret), filepath.Join(repo, "docs")))

	got := pullRequestTemplates(repo)
	var names []string
	for _, tpl := range got {
		names = append(names, tpl.Path)
		if strings.Contains(tpl.Body, "PRIVATE") {
			t.Fatalf("template %s leaked a file from outside the repository", tpl.Path)
		}
	}
	if strings.Join(names, ",") != ".github/PULL_REQUEST_TEMPLATE/bugfix.md,.github/Pull_Request_Template.md" &&
		strings.Join(names, ",") != ".github/Pull_Request_Template.md,.github/PULL_REQUEST_TEMPLATE/bugfix.md" {
		t.Fatalf("templates = %v", names)
	}
	for _, tpl := range got {
		if strings.Contains(tpl.Body, "\r") {
			t.Fatal("CRLF must be normalized")
		}
	}
}

// The form must notice unpushed commits: GitHub would open the PR without them.
func TestNewPullRequestInfoDetectsUnpushedCommits(t *testing.T) {
	repo := githubRepoFixture(t)
	git := func(args ...string) {
		t.Helper()
		if _, err := runGitOK(repo, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	commit := func(file, msg string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, file), []byte(msg), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", file)
		git("commit", "-q", "-m", msg)
	}
	commit("base.txt", "base")
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	git("checkout", "-q", "-b", "feature/login-form")
	commit("a.txt", "Add login form\n\nWith validation.")
	git("update-ref", "refs/remotes/origin/feature/login-form", "HEAD")
	commit("b.txt", "Fix typo")

	fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"GET /repos/acme/app":       reply(200, map[string]any{"default_branch": "main"}),
		"GET /repos/acme/app/pulls": reply(200, []any{}),
	})
	info, err := NewService().GetNewPullRequestInfo(repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if info.Head != "feature/login-form" || info.Base != "main" || !info.OnRemote || info.Ahead != 1 || !info.NeedsPush {
		t.Fatalf("info = %+v", info)
	}
	if len(info.Commits) != 2 || info.FilesChanged != 2 || info.SuggestTitle != "Login form" ||
		info.SuggestBody != "- Add login form\n- Fix typo\n" {
		t.Fatalf("suggestions = %+v", info)
	}

	git("update-ref", "refs/remotes/origin/feature/login-form", "HEAD")
	info, err = NewService().GetNewPullRequestInfo(repo, "", "")
	if err != nil || info.NeedsPush {
		t.Fatalf("pushed branch: %+v %v", info, err)
	}
}

// The PR badge is refreshed in the background on every git status change. Without a chosen
// account it must quietly show nothing: an error here was logged as "Binding call failed" every
// few seconds after switching to a worktree, and no request may go out with another token.
func TestBranchPullRequestWithoutAccountIsQuiet(t *testing.T) {
	repo := githubRepoFixture(t)
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){
		"GET /repos/acme/app/pulls": reply(200, []any{}),
	})
	s := NewService()
	for _, accErr := range []error{gitaccounts.ErrNoAccount, gitaccounts.ErrAccountHasNoToken} {
		useProjectToken(t, func(string, string) (string, string, bool, error) { return "", "", true, accErr })
		pr, err := s.GetBranchPullRequest(repo, "feature")
		if pr != nil || err != nil {
			t.Fatalf("%v: got %+v %v, want no badge and no error", accErr, pr, err)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("nothing may reach GitHub without the project's account, got %+v", *calls)
	}
}

// Igor's log: in a repository without 'origin' (or not on GitHub, or without an account) the
// status bar's 3-minute PR polling logged two "Binding call failed" ERROR lines each time, up to
// 48 per session, burying real errors in exported logs. Both lookups must quietly find nothing.
func TestBackgroundPullRequestLookupsOutsideGitHubAreQuiet(t *testing.T) {
	isolateGitConfig(t)
	noOrigin := initTestRepo(t)
	commitFile(t, noOrigin, "a.txt", "a\n", "base")
	otherHost := initTestRepo(t)
	gitT(t, otherHost, "remote", "add", "origin", "https://gitlab.com/acme/app.git")
	noAccount := githubRepoFixture(t)
	calls := fakeAPI(t, map[string]func(http.ResponseWriter, *http.Request, map[string]any){})
	useProjectToken(t, func(string, string) (string, string, bool, error) {
		return "", "", true, gitaccounts.ErrNoAccount
	})

	s := NewService()
	for name, repo := range map[string]string{"no origin": noOrigin, "not GitHub": otherHost, "no account": noAccount} {
		if pr, err := s.GetBranchPullRequest(repo, "main"); pr != nil || err != nil {
			t.Errorf("%s: branch PR got %+v %v, want nothing", name, pr, err)
		}
		if snap, err := s.GetPullRequestActivity(repo); snap != nil || err != nil {
			t.Errorf("%s: activity got %+v %v, want nothing", name, snap, err)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("nothing may reach GitHub, got %+v", *calls)
	}
}
