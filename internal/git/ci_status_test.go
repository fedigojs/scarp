package git

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseGitHubRemote(t *testing.T) {
	cases := []struct {
		url   string
		owner string
		repo  string
	}{
		{"https://github.com/fedigojs/scarp.git", "fedigojs", "scarp"},
		{"https://github.com/fedigojs/scarp", "fedigojs", "scarp"},
		{"git@github.com:fedigojs/scarp.git", "fedigojs", "scarp"},
		{"ssh://git@github.com/fedigojs/scarp.git", "fedigojs", "scarp"},
		{"https://gitlab.com/org/repo.git", "", ""},
	}
	for _, tc := range cases {
		o, r := parseGitHubRemote(tc.url)
		if o != tc.owner || r != tc.repo {
			t.Fatalf("parseGitHubRemote(%q) = (%q, %q), want (%q, %q)", tc.url, o, r, tc.owner, tc.repo)
		}
	}
}

func TestFetchGitHubCIStatusAggregation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(ghRunsResponse{
			WorkflowRuns: []ghWorkflowRun{
				{Name: "CI", HeadBranch: "main", HeadSHA: "aaa111", Status: "completed", Conclusion: "success", HTMLURL: "https://github.com/o/r/actions/runs/1"},
				{Name: "CI", HeadBranch: "feat/x", HeadSHA: "bbb222", Status: "completed", Conclusion: "failure", HTMLURL: "https://github.com/o/r/actions/runs/2"},
				{Name: "Release", HeadBranch: "feat/x", HeadSHA: "bbb222", Status: "completed", Conclusion: "success", HTMLURL: "https://github.com/o/r/actions/runs/3"},
				{Name: "CI", HeadBranch: "dev", HeadSHA: "ccc333", Status: "in_progress", Conclusion: "", HTMLURL: "https://github.com/o/r/actions/runs/4"},
			},
		})
	}))
	defer srv.Close()

	res, err := fetchGitHubCIStatus(srv.URL, "o", "r", "")
	if err != nil {
		t.Fatalf("fetchGitHubCIStatus failed: %v", err)
	}
	if res.ByBranch["main"].Status != "success" {
		t.Fatalf("expected main=success, got %+v", res.ByBranch["main"])
	}
	if res.ByBranch["feat/x"].Status != "failure" {
		t.Fatalf("expected feat/x=failure (failure overrides success), got %+v", res.ByBranch["feat/x"])
	}
	if res.ByCommit["ccc333"].Status != "pending" {
		t.Fatalf("expected ccc333=pending, got %+v", res.ByCommit["ccc333"])
	}
}

func TestGetRemoteOriginURL(t *testing.T) {
	repo := initTestRepo(t)
	if _, _, err := runGit(repo, "", "remote", "add", "origin", "https://github.com/fedigojs/scarp.git"); err != nil {
		t.Fatal(err)
	}
	raw, _, err := runGit(repo, "", "remote", "get-url", "origin")
	if err != nil {
		t.Fatalf("runGit remote get-url failed: %v", err)
	}
	o, r := parseGitHubRemote(raw)
	if o != "fedigojs" || r != "scarp" {
		t.Fatalf("parsed (%q, %q), want (fedigojs, scarp)", o, r)
	}
}
