package git

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var rollupNow = time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)

// rollupFixture is a repository built by Woodpecker on master and by GitHub Actions on feat/x.
const rollupFixture = `{"data":{"repository":{
 "b0":{"name":"master","target":{"history":{"nodes":[
  {"oid":"aaa111","statusCheckRollup":{"contexts":{"nodes":[
   {"__typename":"StatusContext","context":"ci/woodpecker/push/build-staff","state":"SUCCESS","targetUrl":"https://ci.example/repos/1/pipeline/9/1","createdAt":"2026-12-15T14:00:00Z"},
   {"__typename":"StatusContext","context":"ci/woodpecker/push/build-chat","state":"FAILURE","targetUrl":"https://ci.example/repos/1/pipeline/9/2","createdAt":"2026-12-15T14:01:00Z"},
   {"__typename":"StatusContext","context":"ci/woodpecker/deployment/deploy-staff","state":"PENDING","targetUrl":"https://ci.example/repos/1/pipeline/10/1","createdAt":"2026-12-15T14:30:00Z"}
  ]}}},
  {"oid":"aaa000","statusCheckRollup":{"contexts":{"nodes":[
   {"__typename":"StatusContext","context":"ci/woodpecker/push/build-staff","state":"PENDING","targetUrl":"https://ci.example/repos/1/pipeline/3/1","createdAt":"2026-09-23T13:45:25Z"}
  ]}}},
  {"oid":"nostatus","statusCheckRollup":null}
 ]}}},
 "b1":null,
 "b2":{"name":"feat/x","target":{"history":{"nodes":[
  {"oid":"bbb222","statusCheckRollup":{"contexts":{"nodes":[
   {"__typename":"CheckRun","name":"Go Lint","status":"COMPLETED","conclusion":"SUCCESS","detailsUrl":"https://github.com/o/r/actions/runs/5/job/1","completedAt":"2026-12-15T14:10:00Z","checkSuite":{"workflowRun":{"workflow":{"name":"CI"}}}},
   {"__typename":"CheckRun","name":"Go Tests","status":"IN_PROGRESS","conclusion":null,"detailsUrl":"https://github.com/o/r/actions/runs/5/job/2","startedAt":"2026-12-15T14:05:00Z","checkSuite":{"workflowRun":{"workflow":{"name":"CI"}}}},
   {"__typename":"StatusContext","context":"ci/woodpecker/pr/build","state":"SUCCESS","targetUrl":"https://ci.example/repos/1/pipeline/11/1","createdAt":"2026-12-15T14:00:00Z"}
  ]}}}
 ]}}}
}}}`

func TestFetchGitHubCIRollupReadsOutsideCIStatuses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("unexpected request %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		// Branch names travel as variables, never spliced into the query.
		if req.Variables["r2"] != "refs/heads/feat/x" || strings.Contains(req.Query, "feat/x") {
			t.Errorf("branches must be passed as variables: vars=%v", req.Variables)
		}
		_, _ = io.WriteString(w, rollupFixture)
	}))
	defer srv.Close()

	res, err := fetchGitHubCIRollup(srv.URL, "o", "r", "tok", []string{"master", "gone", "feat/x"}, rollupNow)
	if err != nil {
		t.Fatalf("fetchGitHubCIRollup: %v", err)
	}

	head := res.ByCommit["aaa111"]
	if head.Status != "failure" || head.Workflow != "build-chat" || head.URL != "https://ci.example/repos/1/pipeline/9/2" {
		t.Errorf("a failed Woodpecker workflow must decide the badge and its link, got %+v", head)
	}
	if want := "build-staff: success · build-chat: failure · deploy-staff: pending"; head.Summary != want {
		t.Errorf("summary = %q, want %q", head.Summary, want)
	}
	if res.ByBranch["master"] != head {
		t.Errorf("branch badge must be its head commit's, got %+v", res.ByBranch["master"])
	}

	// A status pending for months will never finish; reporting it as pending keeps the UI polling.
	if old := res.ByCommit["aaa000"]; old.Status != "cancelled" {
		t.Errorf("stale pending status = %+v, want cancelled", old)
	}
	if _, ok := res.ByCommit["nostatus"]; ok {
		t.Errorf("a commit without CI must have no badge")
	}

	feat := res.ByCommit["bbb222"]
	if feat.Status != "pending" || feat.Workflow != "CI" {
		t.Errorf("an unfinished job must keep its workflow pending, got %+v", feat)
	}
	if want := "CI: in_progress · pr/build: success"; feat.Summary != want {
		t.Errorf("jobs must fold into their workflow and PR statuses keep their event: summary = %q, want %q", feat.Summary, want)
	}
}

func resetCIRateLimit(t *testing.T) {
	t.Helper()
	ciCacheMu.Lock()
	ciRateLimitedUntil = time.Time{}
	ciCacheMu.Unlock()
	t.Cleanup(func() {
		ciCacheMu.Lock()
		ciRateLimitedUntil = time.Time{}
		ciCacheMu.Unlock()
	})
}

const runsFixture = `{"workflow_runs":[{"name":"CI","head_branch":"main","head_sha":"ccc333","status":"completed","conclusion":"success","html_url":"https://github.com/o/r/actions/runs/1"}]}`

func TestFetchCIStatusWithoutTokenUsesActionsRuns(t *testing.T) {
	resetCIRateLimit(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			t.Errorf("anonymous polling must not call GraphQL, which refuses it")
		}
		_, _ = io.WriteString(w, runsFixture)
	}))
	defer srv.Close()

	res, err := fetchCIStatus(srv.URL, "o", "r", "", true, []string{"main"})
	if err != nil || res.ByCommit["ccc333"].Status != "success" {
		t.Fatalf("fetchCIStatus = %+v, %v", res, err)
	}
}

func TestFetchCIStatusFallsBackWhenRollupFails(t *testing.T) {
	resetCIRateLimit(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			// GraphQL errors come with HTTP 200.
			_, _ = io.WriteString(w, `{"data":null,"errors":[{"type":"FORBIDDEN","message":"Resource not accessible by integration"}]}`)
			return
		}
		_, _ = io.WriteString(w, runsFixture)
	}))
	defer srv.Close()

	res, err := fetchCIStatus(srv.URL, "o", "r", "tok", true, []string{"main"})
	if err != nil || res.ByCommit["ccc333"].Status != "success" {
		t.Fatalf("a failed rollup must fall back to the runs list, got %+v, %v", res, err)
	}
}

func TestFetchCIStatusRateLimitedRollupDoesNotHitRunsList(t *testing.T) {
	resetCIRateLimit(t)
	var restCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			_, _ = io.WriteString(w, `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`)
			return
		}
		restCalls.Add(1)
		_, _ = io.WriteString(w, runsFixture)
	}))
	defer srv.Close()

	_, err := fetchCIStatus(srv.URL, "o", "r", "tok", true, []string{"main"})
	if err == nil || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("want the rate limit error, got %v", err)
	}
	if n := restCalls.Load(); n != 0 {
		t.Errorf("a rate-limited account must not be spent on the runs list too (%d calls)", n)
	}
	ciCacheMu.Lock()
	limited := time.Now().Before(ciRateLimitedUntil)
	ciCacheMu.Unlock()
	if !limited {
		t.Errorf("a GraphQL rate limit must pause CI polling")
	}
}

func TestFetchCIStatusSwitchedOffStaysOnActionsRuns(t *testing.T) {
	resetCIRateLimit(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			t.Errorf("with outside statuses switched off the rollup must not be requested, even with a token")
		}
		_, _ = io.WriteString(w, runsFixture)
	}))
	defer srv.Close()

	res, err := fetchCIStatus(srv.URL, "o", "r", "tok", false, []string{"main"})
	if err != nil || res.ByCommit["ccc333"].Status != "success" {
		t.Fatalf("fetchCIStatus = %+v, %v", res, err)
	}
}

func TestRollupAwaitingApprovalIsNeitherRunningNorAbandoned(t *testing.T) {
	commit := func(nodes string) rollupCommit {
		var c rollupCommit
		if err := json.Unmarshal([]byte(`{"oid":"x","statusCheckRollup":{"contexts":{"nodes":[`+nodes+`]}}}`), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	const waiting = `{"__typename":"StatusContext","context":"ci/woodpecker/push/build","state":"PENDING","description":"Pipeline is pending approval","targetUrl":"https://ci.example/repos/2/pipeline/447","createdAt":"2026-09-01T10:00:00Z"}`

	// Months of waiting for a maintainer is still waiting, not a lost pipeline.
	info, _ := rollupCommitInfo(commit(waiting), rollupNow)
	if info.Status != "approval" || info.Summary != "build: awaiting approval" {
		t.Errorf("Woodpecker pipeline awaiting approval = %+v", info)
	}

	// Something actually running decides the badge over something waiting.
	running := `{"__typename":"StatusContext","context":"ci/woodpecker/push/build-chat","state":"PENDING","description":"Pipeline is running","targetUrl":"u","createdAt":"2026-12-15T14:50:00Z"}`
	info, _ = rollupCommitInfo(commit(waiting+","+running), rollupNow)
	if info.Status != "pending" || info.Workflow != "build-chat" {
		t.Errorf("running must outrank awaiting approval, got %+v", info)
	}

	// GitHub Actions: a job held by a deployment review.
	held := `{"__typename":"CheckRun","name":"deploy","status":"WAITING","conclusion":null,"detailsUrl":"u","checkSuite":{"workflowRun":{"workflow":{"name":"Release"}}}}`
	info, _ = rollupCommitInfo(commit(held), rollupNow)
	if info.Status != "approval" || info.Summary != "Release: awaiting approval" {
		t.Errorf("Actions job waiting for review = %+v", info)
	}
}

// Pushing a commit dev already built to another branch posts "pending approval" over dev's green
// status; GitHub's rollup keeps only that newest one. The badge must still say it was built.
func TestRollupApprovalOverFinishedBuildShowsTheBuild(t *testing.T) {
	lookbackCache = &settledCache{m: map[string][]ciItem{}}
	var historyCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/graphql":
			_, _ = io.WriteString(w, `{"data":{"repository":{"b0":{"name":"dev","target":{"history":{"nodes":[
			 {"oid":"c67a","statusCheckRollup":{"contexts":{"nodes":[
			  {"__typename":"StatusContext","context":"ci/woodpecker/push/build-staff","state":"PENDING","description":"Pipeline is pending approval","targetUrl":"https://ci/1157","createdAt":"2026-12-14T13:41:05Z"},
			  {"__typename":"StatusContext","context":"ci/woodpecker/push/build-chat","state":"PENDING","description":"Pipeline is pending approval","targetUrl":"https://ci/1157","createdAt":"2026-12-14T13:41:04Z"}
			 ]}}}]}}}}}}`)
		case "/repos/o/r/commits/c67a/statuses":
			historyCalls.Add(1)
			_, _ = io.WriteString(w, `[
			 {"context":"ci/woodpecker/push/build-staff","state":"pending","description":"Pipeline is pending approval","target_url":"https://ci/1157","created_at":"2026-12-14T13:41:05Z"},
			 {"context":"ci/woodpecker/push/build-chat","state":"pending","description":"Pipeline is pending approval","target_url":"https://ci/1157","created_at":"2026-12-14T13:41:04Z"},
			 {"context":"ci/woodpecker/push/build-staff","state":"success","description":"Pipeline was successful","target_url":"https://ci/1151","created_at":"2026-12-10T18:21:52Z"},
			 {"context":"ci/woodpecker/push/build-staff","state":"pending","description":"Pipeline is running","target_url":"https://ci/1151","created_at":"2026-12-10T18:18:58Z"}
			]`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	for range 2 {
		res, err := fetchGitHubCIRollup(srv.URL, "o", "r", "tok", []string{"dev"}, rollupNow)
		if err != nil {
			t.Fatal(err)
		}
		got := res.ByCommit["c67a"]
		// build-chat never finished on this commit, so it still waits; build-staff was built.
		if want := "build-staff: success, rerun awaiting approval · build-chat: awaiting approval"; got.Summary != want {
			t.Errorf("summary = %q, want %q", got.Summary, want)
		}
		if got.Status != "approval" {
			t.Errorf("a workflow that never ran still waits: status = %q", got.Status)
		}
	}
	if n := historyCalls.Load(); n != 1 {
		t.Errorf("the status history must be read once and kept, read %d times", n)
	}
}
