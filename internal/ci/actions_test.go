package ci

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeActionsServer records the POSTs of a Woodpecker server that builds o/r as repository 2.
func fakeActionsServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/user":
			_, _ = io.WriteString(w, `{"login":"k"}`)
		case r.URL.Path == "/api/repos/lookup/o/r":
			_, _ = io.WriteString(w, `{"id":2,"active":true}`)
		case r.Method == http.MethodPost:
			mu.Lock()
			posts = append(posts, r.URL.Path+"?"+r.URL.RawQuery)
			mu.Unlock()
			if strings.HasSuffix(r.URL.Path, "/approve") || strings.HasSuffix(r.URL.Path, "/decline") || strings.HasSuffix(r.URL.Path, "/cancel") {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_, _ = io.WriteString(w, `{"number":1200}`)
		case r.URL.Path == "/api/repos/2/pipelines":
			_, _ = io.WriteString(w, `[{"number":9,"event":"deployment","deploy_to":"prod","variables":{"SITE":"staff"}},
			  {"number":8,"event":"deployment","deploy_to":"unu","variables":{"SITE":"all"}}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(posts)
	}
}

// allowActions turns the setting on for one test.
func allowActions(t *testing.T) {
	SetActionsAllowed(true)
	t.Cleanup(func() { SetActionsAllowed(false) })
}

func TestActionsAreOffByDefault(t *testing.T) {
	srv, posts := fakeActionsServer(t)
	s := testService("git@github.com:o/r.git")
	if _, err := s.SaveServer(srv.URL, "tok"); err != nil {
		t.Fatal(err)
	}
	errs := []error{s.ApprovePipeline("/repo", 1), s.DeclinePipeline("/repo", 1), s.CancelPipeline("/repo", 1)}
	_, err := s.RestartPipeline("/repo", 1, false)
	errs = append(errs, err)
	_, err = s.DeployPipeline("/repo", 1, "prod", nil)
	errs = append(errs, err)
	for i, err := range errs {
		if !errors.Is(err, errActionsOff) {
			t.Errorf("action %d with the setting off: %v", i, err)
		}
	}
	if len(posts()) != 0 {
		t.Errorf("nothing may reach the server while actions are off: %q", posts())
	}
}

func TestWoodpeckerPipelineActions(t *testing.T) {
	allowActions(t)
	srv, posts := fakeActionsServer(t)
	s := testService("git@github.com:o/r.git")
	if _, err := s.SaveServer(srv.URL, "tok"); err != nil {
		t.Fatal(err)
	}
	for _, call := range []func() error{
		func() error { return s.ApprovePipeline("/repo", 5) },
		func() error { return s.DeclinePipeline("/repo", 6) },
		func() error { return s.CancelPipeline("/repo", 7) },
	} {
		if err := call(); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.RestartPipeline("/repo", 8, false)
	if err != nil || n != 1200 {
		t.Fatalf("restart = %d, %v", n, err)
	}
	n, err = s.DeployPipeline("/repo", 8, " prod ", map[string]string{"SITE": "staff", "event": "push"})
	if err != nil || n != 1200 {
		t.Fatalf("deploy = %d, %v", n, err)
	}
	got := posts()
	want := []string{
		"/api/repos/2/pipelines/5/approve?",
		"/api/repos/2/pipelines/6/decline?",
		"/api/repos/2/pipelines/7/cancel?",
		"/api/repos/2/pipelines/8?",
	}
	if !slices.Equal(got[:4], want) {
		t.Errorf("posts = %q", got)
	}
	q, _ := url.ParseQuery(strings.SplitN(got[4], "?", 2)[1])
	// A variable may not turn the deploy into another event.
	if q.Get("event") != "deployment" || q.Get("deploy_to") != "prod" || q.Get("SITE") != "staff" {
		t.Errorf("deploy query = %v", q)
	}
	if _, err := s.DeployPipeline("/repo", 8, "  ", nil); err == nil {
		t.Error("a deploy without a target must not be sent")
	}
}

func TestDeployOptionsFromEarlierDeploysAndConfig(t *testing.T) {
	srv, _ := fakeActionsServer(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "woodpecker"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "when:\n  - event: deployment\n    evaluate: 'SITE in [\"staff\", \"census\"] && CI_PIPELINE_DEPLOY_TARGET == \"prod\"'\n" +
		"  - evaluate: 'REGION == \"eu\"'\n"
	if err := os.WriteFile(filepath.Join(root, "woodpecker", "deploy.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	s := testService("git@github.com:o/r.git")
	if _, err := s.SaveServer(srv.URL, "tok"); err != nil {
		t.Fatal(err)
	}
	opts, err := s.DeployOptions(root)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(opts.Targets, []string{"prod", "unu"}) {
		t.Errorf("targets = %v", opts.Targets)
	}
	if !slices.Equal(opts.Variables["SITE"], []string{"all", "census", "staff"}) || !slices.Equal(opts.Variables["REGION"], []string{"eu"}) {
		t.Errorf("variables = %v", opts.Variables)
	}
	if _, ok := opts.Variables["CI_PIPELINE_DEPLOY_TARGET"]; ok {
		t.Error("Woodpecker's own variables are not the user's to set")
	}
}

func TestGitHubApprovesOnlyWhatTheAccountMay(t *testing.T) {
	allowActions(t)
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r/actions/workflows":
			_, _ = io.WriteString(w, `{"total_count":1}`)
		case r.URL.Path == "/repos/o/r/actions/runs/1/pending_deployments" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"environment":{"id":11,"name":"prod"},"current_user_can_approve":true},
			  {"environment":{"id":12,"name":"secret"},"current_user_can_approve":false}]`)
		case r.URL.Path == "/repos/o/r/actions/runs/2/pending_deployments":
			_, _ = io.WriteString(w, `[{"environment":{"id":12,"name":"secret"},"current_user_can_approve":false}]`)
		case r.URL.Path == "/repos/o/r/actions/runs/1/pending_deployments":
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = io.WriteString(w, `[]`)
		case r.URL.Path == "/repos/o/r/actions/runs/1/rerun-failed-jobs", r.URL.Path == "/repos/o/r/actions/runs/1/cancel":
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	s := testService("https://github.com/o/r")
	s.githubAPI = srv.URL
	s.githubToken = func(string) string { return "" }

	if err := s.ApprovePipeline("/repo", 1); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(body["environment_ids"]) != "[11]" || body["state"] != "approved" {
		t.Errorf("review body = %v", body)
	}
	if err := s.ApprovePipeline("/repo", 2); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Errorf("approving what the account may not: %v", err)
	}
	if n, err := s.RestartPipeline("/repo", 1, true); err != nil || n != 1 {
		t.Errorf("rerun failed jobs = %d, %v", n, err)
	}
	if err := s.CancelPipeline("/repo", 1); err != nil {
		t.Error(err)
	}
	if _, err := s.DeployPipeline("/repo", 1, "prod", nil); err == nil {
		t.Error("GitHub deploys are not made from here")
	}
}
