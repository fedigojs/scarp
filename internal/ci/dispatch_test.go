package ci

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

const deployYAML = `name: Deploy
on:
  workflow_dispatch:
    inputs:
      branch:
        description: Branch to deploy
        type: string
        default: master
        required: true
      wait:
        description: Minutes between the Telegram heads-up and the restart
        type: choice
        options: ["0", "2", "5"]
        default: "2"
      skip_backup:
        description: Skip the pre-deploy backup
        type: boolean
      target:
        type: environment
jobs: {}
`

func TestParseDispatchKeepsInputsInFileOrder(t *testing.T) {
	name, in, ok, err := parseDispatch([]byte(deployYAML))
	if err != nil || !ok || name != "Deploy" {
		t.Fatalf("name %q ok %v err %v", name, ok, err)
	}
	var names []string
	for _, i := range in {
		names = append(names, i.Name)
	}
	if !slices.Equal(names, []string{"branch", "wait", "skip_backup", "target"}) {
		t.Fatalf("order: %v", names)
	}
	if !in[0].Required || in[0].Default != "master" || in[0].Type != "string" {
		t.Errorf("branch: %+v", in[0])
	}
	if in[1].Type != "choice" || !slices.Equal(in[1].Options, []string{"0", "2", "5"}) || in[1].Default != "2" {
		t.Errorf("wait: %+v", in[1])
	}
	// A boolean without a default is unchecked, as on GitHub.
	if in[2].Type != "boolean" || in[2].Default != "false" {
		t.Errorf("skip_backup: %+v", in[2])
	}
}

func TestParseDispatchTriggerForms(t *testing.T) {
	cases := map[string]bool{
		"on: workflow_dispatch\n":                           true,
		"on: [push, workflow_dispatch]\n":                   true,
		"on:\n  workflow_dispatch:\n  push:\n":              true,
		"on: push\n":                                        false,
		"on: [push, pull_request]\n":                        false,
		"on:\n  push:\n    branches: [main]\n":              false,
		"name: x\n":                                         false,
		"on:\n  workflow_call:\n    inputs:\n      a: {}\n": false,
	}
	for src, want := range cases {
		_, _, ok, err := parseDispatch([]byte(src))
		if err != nil || ok != want {
			t.Errorf("%q: ok %v err %v, want %v", src, ok, err, want)
		}
	}
	if _, _, _, err := parseDispatch([]byte("on: [unclosed\n")); err == nil {
		t.Error("broken YAML must be an error, not a workflow")
	}
}

// fakeDispatchGitHub serves o/app with a dispatchable Deploy and a push-only CI, and records
// what dispatches it receives. status is what a dispatch answers.
func fakeDispatchGitHub(t *testing.T, status int, reply string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	content := func(src string) string {
		b, _ := json.Marshal(map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(src))})
		return string(b)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			got = append(got, r.URL.Path+" "+string(b))
			mu.Unlock()
			w.WriteHeader(status)
			_, _ = io.WriteString(w, reply)
		case r.URL.Path == "/user":
			_, _ = io.WriteString(w, `{"login":"k"}`)
		case r.URL.Path == "/repos/o/app/actions/workflows":
			_, _ = io.WriteString(w, `{"total_count":3,"workflows":[
			  {"id":11,"name":"CI","path":".github/workflows/ci.yml","state":"active"},
			  {"id":12,"name":"deploy.yml","path":".github/workflows/deploy.yml","state":"active"},
			  {"id":13,"name":"Old","path":".github/workflows/old.yml","state":"disabled_manually"},
			  {"id":14,"name":"CodeQL","path":"dynamic/github-code-scanning/codeql","state":"active"}]}`)
		case r.URL.Path == "/repos/o/app/contents/.github/workflows/ci.yml":
			_, _ = io.WriteString(w, content("on: [push]\n"))
		case r.URL.Path == "/repos/o/app/contents/.github/workflows/deploy.yml":
			if r.URL.Query().Get("ref") != "feature/x" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, content(deployYAML))
		case r.URL.Path == "/repos/o/app/environments":
			_, _ = io.WriteString(w, `{"environments":[{"name":"staging"},{"name":"production"}]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

func dispatchService(api, token string) *Service {
	s := testService("git@github.com:o/app.git")
	s.githubAPI = api
	s.githubToken = func(string) string { return token }
	return s
}

func allowRunWorkflows(t *testing.T) {
	allowActions(t)
	SetRunWorkflowsAllowed(true)
	t.Cleanup(func() { SetRunWorkflowsAllowed(false) })
}

func TestDispatchWorkflowsReadsTheChosenBranch(t *testing.T) {
	srv, _ := fakeDispatchGitHub(t, http.StatusNoContent, "")
	s := dispatchService(srv.URL, "tok")
	list, err := s.DispatchWorkflows("/repo", "feature/x")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != 12 || list[0].Name != "Deploy" {
		t.Fatalf("only Deploy has workflow_dispatch: %+v", list)
	}
	if env := list[0].Inputs[3]; !slices.Equal(env.Options, []string{"staging", "production"}) {
		t.Errorf("environment input offers the repository's environments: %+v", env)
	}
	// On a branch without the file there is nothing to run.
	list, err = s.DispatchWorkflows("/repo", "main")
	if err != nil || len(list) != 0 {
		t.Fatalf("main: %+v %v", list, err)
	}
}

func TestRunWorkflowIsOffByDefault(t *testing.T) {
	srv, posts := fakeDispatchGitHub(t, http.StatusNoContent, "")
	s := dispatchService(srv.URL, "tok")
	if _, err := s.RunWorkflow("/repo", 12, "main", nil); !errors.Is(err, errActionsOff) {
		t.Errorf("with actions off: %v", err)
	}
	// Allow Actions alone does not run workflows: Run Workflows is a switch of its own.
	allowActions(t)
	if _, err := s.RunWorkflow("/repo", 12, "main", nil); !errors.Is(err, errRunWorkflowsOff) {
		t.Errorf("with Run Workflows off: %v", err)
	}
	if len(posts()) != 0 {
		t.Errorf("nothing may reach GitHub while the switches are off: %q", posts())
	}
}

func TestRunWorkflowSendsRefAndInputs(t *testing.T) {
	srv, posts := fakeDispatchGitHub(t, http.StatusOK, `{"workflow_run_id":555,"run_url":"x","html_url":"y"}`)
	allowRunWorkflows(t)
	s := dispatchService(srv.URL, "tok")
	id, err := s.RunWorkflow("/repo", 12, "master", map[string]string{"wait": "2", "skip_backup": "false"})
	if err != nil || id != 555 {
		t.Fatalf("id %d err %v", id, err)
	}
	p := posts()
	if len(p) != 1 || !strings.HasPrefix(p[0], "/repos/o/app/actions/workflows/12/dispatches ") {
		t.Fatalf("posts: %q", p)
	}
	var body struct {
		Ref     string            `json:"ref"`
		Inputs  map[string]string `json:"inputs"`
		Details bool              `json:"return_run_details"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(p[0], " ", 2)[1]), &body); err != nil {
		t.Fatal(err)
	}
	if body.Ref != "master" || body.Inputs["wait"] != "2" || body.Inputs["skip_backup"] != "false" || !body.Details {
		t.Errorf("body: %+v", body)
	}
}

func TestRunWorkflowWithout204RunID(t *testing.T) {
	srv, _ := fakeDispatchGitHub(t, http.StatusNoContent, "")
	allowRunWorkflows(t)
	id, err := dispatchService(srv.URL, "tok").RunWorkflow("/repo", 12, "main", nil)
	if err != nil || id != 0 {
		t.Fatalf("an older GitHub answers 204 without the run: id %d err %v", id, err)
	}
}

func TestRunWorkflowExplainsAMissingPermission(t *testing.T) {
	for _, st := range []int{http.StatusForbidden, http.StatusNotFound} {
		srv, _ := fakeDispatchGitHub(t, st, `{"message":"Resource not accessible by personal access token"}`)
		allowRunWorkflows(t)
		_, err := dispatchService(srv.URL, "tok").RunWorkflow("/repo", 12, "main", nil)
		if err == nil || !strings.Contains(err.Error(), "Actions → Read and write") {
			t.Errorf("%d: %v", st, err)
		}
	}
}

func TestRunWorkflowShowsGitHubsReasonForABadInput(t *testing.T) {
	srv, _ := fakeDispatchGitHub(t, http.StatusUnprocessableEntity, `{"message":"Unexpected inputs provided: [\"x\"]"}`)
	allowRunWorkflows(t)
	_, err := dispatchService(srv.URL, "tok").RunWorkflow("/repo", 12, "main", map[string]string{"x": "1"})
	if err == nil || !strings.Contains(err.Error(), `Unexpected inputs provided`) {
		t.Errorf("422: %v", err)
	}
}

func TestRunWorkflowNeedsAnAccount(t *testing.T) {
	srv, posts := fakeDispatchGitHub(t, http.StatusNoContent, "")
	allowRunWorkflows(t)
	_, err := dispatchService(srv.URL, "").RunWorkflow("/repo", 12, "main", nil)
	if err == nil || !strings.Contains(err.Error(), "Settings → Git") || len(posts()) != 0 {
		t.Errorf("anonymous: %v, posts %q", err, posts())
	}
}
