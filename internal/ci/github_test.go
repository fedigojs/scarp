package ci

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeGitHub serves the Actions endpoints of ksu/app; with token "" it wants anonymous calls.
func fakeGitHub(t *testing.T, token string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" && got != "Bearer "+token || token != "" && got == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user":
			_, _ = io.WriteString(w, `{"login":"katrin"}`)
		case "/repos/ksu/app/actions/workflows":
			_, _ = io.WriteString(w, `{"total_count":2}`)
		case "/repos/ksu/none/actions/workflows":
			_, _ = io.WriteString(w, `{"total_count":0}`)
		case "/repos/ksu/app/actions/runs":
			q := r.URL.Query()
			if q.Get("status") != "in_progress" || q.Get("event") != "workflow_dispatch" || q.Get("branch") != "main" {
				t.Errorf("filters not mapped to GitHub's: %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"workflow_runs":[{"id":9001,"run_number":57,"name":"CI","display_title":"fix: x",
			  "event":"workflow_dispatch","head_branch":"main","head_sha":"abc","status":"in_progress",
			  "created_at":"2026-12-15T10:00:00Z","run_started_at":"2026-12-15T10:00:05Z","actor":{"login":"katrin"},
			  "html_url":"https://github.com/ksu/app/actions/runs/9001"}]}`)
		case "/repos/ksu/app/actions/runs/9001":
			_, _ = io.WriteString(w, `{"id":9001,"run_number":57,"status":"completed","conclusion":"failure","event":"push",
			  "updated_at":"2026-12-15T10:05:00Z","run_started_at":"2026-12-15T10:00:05Z"}`)
		case "/repos/ksu/app/actions/runs/9001/jobs":
			_, _ = io.WriteString(w, `{"jobs":[{"id":77,"name":"test","status":"completed","conclusion":"failure","steps":[
			  {"name":"Set up job","number":1,"status":"completed","conclusion":"success","started_at":"2026-12-15T10:00:06Z","completed_at":"2026-12-15T10:00:07Z"},
			  {"name":"Run tests","number":2,"status":"completed","conclusion":"failure","started_at":"2026-12-15T10:00:10Z","completed_at":"2026-12-15T10:00:12Z"}]},
			  {"id":78,"name":"lint","status":"in_progress","steps":[]}]}`)
		case "/repos/ksu/app/actions/jobs/77":
			_, _ = io.WriteString(w, `{"id":77,"status":"completed","steps":[
			  {"number":2,"started_at":"2026-12-15T10:00:10Z","completed_at":"2026-12-15T10:00:12Z"}]}`)
		case "/repos/ksu/app/actions/jobs/77/logs":
			_, _ = io.WriteString(w, "\uFEFF2026-12-15T10:00:06.1000000Z ##[group]Set up job\r\n"+
				"2026-12-15T10:00:10.2000000Z go test ./...\r\n"+
				"2026-12-15T10:00:11.5000000Z --- FAIL: TestX\n"+
				"    x_test.go:3: boom\n"+
				"2026-12-15T10:00:20.0000000Z Post job cleanup.\n")
		case "/repos/ksu/app/actions/jobs/78":
			_, _ = io.WriteString(w, `{"id":78,"status":"in_progress"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func githubService(t *testing.T, remote, token string) *Service {
	s := testService(remote)
	s.githubAPI = fakeGitHub(t, token).URL
	s.githubToken = func(string) string { return token }
	return s
}

func TestGitHubActionsProject(t *testing.T) {
	s := githubService(t, "git@github.com:ksu/app.git", "gh-tok")
	p, err := s.Project("/repo")
	if err != nil || !p.Found || p.Provider != "github" || p.FullName != "ksu/app" || p.Login != "katrin" {
		t.Fatalf("Project = %+v, %v", p, err)
	}

	// No workflows: not built, not an error.
	s = githubService(t, "https://github.com/ksu/none", "")
	if p, err := s.Project("/repo"); err != nil || p.Found || p.Reason != "not-built" {
		t.Fatalf("without workflows: %+v, %v", p, err)
	}

	// Not on GitHub and no Woodpecker server: nothing to ask.
	s = githubService(t, "git@gitlab.example.org:ksu/app.git", "")
	if p, err := s.Project("/repo"); err != nil || p.Found || p.Reason != "no-server" {
		t.Fatalf("off GitHub: %+v, %v", p, err)
	}
}

func TestWoodpeckerWinsOverGitHubActions(t *testing.T) {
	wp, _ := fakeWoodpecker(t, "tok", "ksu/app", 4)
	s := githubService(t, "git@github.com:ksu/app.git", "gh-tok")
	if _, err := s.SaveServer(wp.URL, "tok"); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Project("/repo"); err != nil || p.Provider != "woodpecker" || p.RepoID != 4 {
		t.Fatalf("Project = %+v, %v", p, err)
	}
}

func TestGitHubRunsJobsAndStepLog(t *testing.T) {
	s := githubService(t, "https://github.com/ksu/app.git", "")
	list, err := s.Pipelines("/repo", PipelineFilter{Branch: "main", Event: "manual", Status: "running"}, 1)
	if err != nil || len(list) != 1 {
		t.Fatalf("Pipelines = %+v, %v", list, err)
	}
	if r := list[0]; r.Number != 9001 || r.Seq != 57 || r.Name != "CI" || r.Status != "running" || r.Event != "manual" || r.Finished != 0 {
		t.Errorf("run = %+v", r)
	}

	pl, err := s.Pipeline("/repo", 9001)
	if err != nil || pl.Status != "failure" || len(pl.Workflows) != 2 || len(pl.Workflows[0].Steps) != 2 {
		t.Fatalf("Pipeline = %+v, %v", pl, err)
	}
	failed := pl.Workflows[0].Steps[1]
	if failed.State != "failure" || failed.ID != 77*ghStepBase+2 {
		t.Fatalf("step = %+v", failed)
	}

	log, err := s.StepLog("/repo", 9001, failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, l := range log {
		texts = append(texts, l.Text)
	}
	if got := strings.Join(texts, "|"); got != "go test ./...|--- FAIL: TestX|    x_test.go:3: boom" {
		t.Errorf("step log = %q", got)
	}
	if log[1].Time != 1 {
		t.Errorf("time since the step started = %d, want 1", log[1].Time)
	}

	// A running job has no log on GitHub yet: say so instead of failing with a 404.
	if _, err := s.StepLog("/repo", 9001, 78*ghStepBase+1); !errors.Is(err, errGitHubLogPending) {
		t.Errorf("running job: %v", err)
	}
	if _, err := s.FollowStepLog("/repo", 9001, 78*ghStepBase+1); !errors.Is(err, errGitHubLogPending) {
		t.Errorf("follow on GitHub: %v", err)
	}
}

func TestGitHubState(t *testing.T) {
	cases := map[[2]string]string{
		{"queued", ""}:                   "pending",
		{"waiting", ""}:                  "blocked",
		{"in_progress", ""}:              "running",
		{"completed", "success"}:         "success",
		{"completed", "timed_out"}:       "failure",
		{"completed", "cancelled"}:       "killed",
		{"completed", "skipped"}:         "skipped",
		{"completed", "startup_failure"}: "error",
	}
	for in, want := range cases {
		if got := ghState(in[0], in[1]); got != want {
			t.Errorf("ghState(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestSliceGitHubLogWithoutStepTimesKeepsAll(t *testing.T) {
	got, err := sliceGitHubLog(strings.NewReader("2026-12-15T10:00:06Z a\n2026-12-15T10:00:07Z b\n"), time.Time{}, time.Time{})
	if err != nil || len(got) != 2 || got[1].Text != "b" {
		t.Fatalf("= %+v, %v", got, err)
	}
}

func TestRemoteHost(t *testing.T) {
	cases := map[string]string{
		"git@github.com:ksu/app.git":          "github.com",
		"https://GitHub.com/ksu/app":          "github.com",
		"ssh://git@gitlab.example.org:22/a/b": "gitlab.example.org",
		"/Users/me/app":                       "",
	}
	for in, want := range cases {
		if got := remoteHost(in); got != want {
			t.Errorf("remoteHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSliceGitHubLogTrimsNeighbourStepsInTheSameSecond(t *testing.T) {
	log := "2026-12-15T10:00:05.100Z checkout done\n" + // previous step, same second
		"2026-12-15T10:00:05.200Z ##[endgroup]\n" +
		"2026-12-15T10:00:05.300Z ##[group]Run actions/setup-go@v7\n" +
		"2026-12-15T10:00:05.400Z ##[endgroup]\n" +
		"2026-12-15T10:00:06.000Z ##[error]go.mod not found\n" +
		"2026-12-15T10:00:07.100Z ##[group]Run go vet ./...\n" + // next step, same second as the end
		"2026-12-15T10:00:07.200Z vet output\n"
	from := time.Date(2026, 12, 15, 10, 0, 5, 0, time.UTC)
	to := time.Date(2026, 12, 15, 10, 0, 7, 0, time.UTC)
	got, err := sliceGitHubLog(strings.NewReader(log), from, to)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, l := range got {
		texts = append(texts, l.Text)
	}
	if s := strings.Join(texts, "|"); s != "Run actions/setup-go@v7|Error: go.mod not found" {
		t.Errorf("step lines = %q", s)
	}
	if got[0].Type != 2 {
		t.Error("the step's header should be shown as meta")
	}
}
