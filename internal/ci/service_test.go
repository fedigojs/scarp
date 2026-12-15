package ci

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (m *memSecrets) Get(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.m[id]
	if !ok {
		return "", errors.New("not found")
	}
	return t, nil
}

func (m *memSecrets) Set(id, t string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.m[id] = t
	return nil
}

func (m *memSecrets) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.m, id)
	return nil
}

func TestNormalizeServerURL(t *testing.T) {
	ok := map[string]string{
		"ci.ksu.ks.ua": "https://ci.ksu.ks.ua",
		"https://CI.example.org/repos/2/pipeline": "https://ci.example.org",
		"https://ci.example.org:8443/":            "https://ci.example.org:8443",
		"http://localhost:8000":                   "http://localhost:8000",
	}
	for in, want := range ok {
		got, err := normalizeServerURL(in)
		if err != nil || got != want {
			t.Errorf("normalizeServerURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// A token must never travel over plain http across a network, nor sit in a URL.
	for _, in := range []string{"http://ci.example.org", "https://user:pw@ci.example.org", "ftp://ci.example.org", ""} {
		if got, err := normalizeServerURL(in); err == nil {
			t.Errorf("normalizeServerURL(%q) = %q, want an error", in, got)
		}
	}
}

func TestRepoFullName(t *testing.T) {
	cases := map[string]string{
		"https://github.com/ksu-24/ksu24.front-angular.git": "ksu-24/ksu24.front-angular",
		"git@github.com:ksu-24/ksu24.fabs_v2.git":           "ksu-24/ksu24.fabs_v2",
		"ssh://git@gitlab.example.org:2222/group/sub/app":   "group/sub/app",
		"https://gitea.example.org/owner/app/":              "owner/app",
		"/Users/me/repos/app":                               "",
		"file:///Users/me/repos/app":                        "",
		"":                                                  "",
	}
	for in, want := range cases {
		if got := repoFullName(in); got != want {
			t.Errorf("repoFullName(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeWoodpecker serves the endpoints the tool window uses for one repository.
func fakeWoodpecker(t *testing.T, token, fullName string, repoID int64) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("Authorization")+" "+r.URL.Path)
		mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/user":
			_, _ = io.WriteString(w, `{"login":"kateryna"}`)
		case r.URL.Path == "/api/repos/lookup/"+fullName:
			fmt.Fprintf(w, `{"id":%d,"active":true}`, repoID)
		case strings.HasPrefix(r.URL.Path, "/api/repos/lookup/"):
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == fmt.Sprintf("/api/repos/%d/pipelines", repoID):
			if q := r.URL.Query(); q.Get("branch") != "dev" || q.Get("event") != "push,manual" || q.Get("status") != "failure" {
				t.Errorf("filters not passed: %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `[{"number":1157,"status":"blocked","event":"push","branch":"dev","commit":"c67a","message":"feat: x\n","created":1765720863}]`)
		case r.URL.Path == fmt.Sprintf("/api/repos/%d/pipelines/1151", repoID):
			_, _ = io.WriteString(w, `{"number":1151,"status":"failure","event":"push","branch":"dev","errors":[{"message":"bad yaml"}],
			  "workflows":[{"id":7,"name":"build-staff","state":"failure","children":[
			    {"id":70,"name":"clone","state":"success","type":"clone"},
			    {"id":71,"name":"check","state":"failure","type":"commands","exit_code":2,"error":"exit code 2"}]}]}`)
		case r.URL.Path == fmt.Sprintf("/api/repos/%d/logs/1151/71", repoID):
			fmt.Fprintf(w, `[{"line":0,"time":1,"data":%q,"type":0},{"line":1,"time":2,"data":%q,"type":0}]`,
				base64.StdEncoding.EncodeToString([]byte("npm run lint\n")),
				base64.StdEncoding.EncodeToString([]byte("src/app.ts:3:1 error\r\n")))
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func testService(remote string) *Service {
	s := newService(newServerStore("", &memSecrets{m: map[string]string{}}))
	s.remoteOf = func(string) string { return remote }
	s.emit = func(LogEvent) {}
	return s
}

func TestProjectFoundOnTheServerThatBuildsIt(t *testing.T) {
	other, otherSeen := fakeWoodpecker(t, "other-token", "someone/else", 9)
	mine, _ := fakeWoodpecker(t, "my-token", "ksu-24/front", 2)
	s := testService("git@github.com:ksu-24/front.git")

	if p, _ := s.Project("/repo"); p.Found || p.Reason != "no-server" {
		t.Fatalf("without servers: %+v", p)
	}
	// httptest servers are http on 127.0.0.1, which normalizeServerURL allows.
	if _, err := s.SaveServer(other.URL, "other-token"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveServer(mine.URL, "my-token"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveServer(mine.URL, "wrong"); err == nil {
		t.Error("a token the server rejects must not be saved")
	}

	p, err := s.Project("/repo")
	if err != nil || !p.Found || p.RepoID != 2 || p.ServerURL != strings.ToLower(mine.URL) || p.FullName != "ksu-24/front" {
		t.Fatalf("Project = %+v, %v", p, err)
	}
	// Each server only ever sees its own token.
	for _, line := range *otherSeen {
		if strings.Contains(line, "my-token") {
			t.Errorf("a token went to another server: %q", line)
		}
	}
}

func TestPipelinesStepsAndLog(t *testing.T) {
	srv, _ := fakeWoodpecker(t, "tok", "ksu-24/front", 2)
	s := testService("https://github.com/ksu-24/front.git")
	if _, err := s.SaveServer(srv.URL, "tok"); err != nil {
		t.Fatal(err)
	}

	list, err := s.Pipelines("/repo", PipelineFilter{Branch: "dev", Event: "push,manual", Status: "failure"}, 1)
	if err != nil || len(list) != 1 {
		t.Fatalf("Pipelines = %+v, %v", list, err)
	}
	if pl := list[0]; pl.Status != "blocked" || pl.Message != "feat: x" || !strings.HasSuffix(pl.WebURL, "/repos/2/pipeline/1157") {
		t.Errorf("pipeline = %+v", pl)
	}

	pl, err := s.Pipeline("/repo", 1151)
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Errors) != 1 || len(pl.Workflows) != 1 || len(pl.Workflows[0].Steps) != 2 {
		t.Fatalf("pipeline detail = %+v", pl)
	}
	if st := pl.Workflows[0].Steps[1]; st.Name != "check" || st.ExitCode != 2 || st.State != "failure" {
		t.Errorf("step = %+v", st)
	}

	log, err := s.StepLog("/repo", 1151, 71)
	if err != nil || len(log) != 2 || log[1].Text != "src/app.ts:3:1 error" {
		t.Fatalf("StepLog = %+v, %v", log, err)
	}
}

func TestProjectNotBuiltIsNotAnError(t *testing.T) {
	srv, _ := fakeWoodpecker(t, "tok", "ksu-24/front", 2)
	s := testService("https://github.com/fedigojs/scarp.git")
	if _, err := s.SaveServer(srv.URL, "tok"); err != nil {
		t.Fatal(err)
	}
	p, err := s.Project("/repo")
	if err != nil || p.Found || p.Reason != "not-built" {
		t.Fatalf("Project = %+v, %v", p, err)
	}
	if _, err := s.Pipelines("/repo", PipelineFilter{}, 1); err == nil {
		t.Error("pipelines of a project no server builds must fail")
	}
}

func TestRemoveServerDeletesTheToken(t *testing.T) {
	srv, _ := fakeWoodpecker(t, "tok", "ksu-24/front", 2)
	sec := &memSecrets{m: map[string]string{}}
	s := newService(newServerStore("", sec))
	if _, err := s.SaveServer(srv.URL, "tok"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveServer(srv.URL); err != nil {
		t.Fatal(err)
	}
	if len(sec.m) != 0 || len(s.ListServers()) != 0 {
		t.Errorf("after removal: secrets=%v servers=%v", sec.m, s.ListServers())
	}
}

func TestFollowLogBatchesLinesAndEndsWithTheStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for i := range 5 {
			fmt.Fprintf(w, "data: {\"line\":%d,\"data\":%q}\n\n", i, base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("line %d\n", i))))
		}
		fl.Flush()
		_, _ = io.WriteString(w, ": keep-alive\n\nevent: error\ndata: eof\n\n")
	}))
	defer srv.Close()

	var got []LogLine
	calls := 0
	err := followLog(context.Background(), &client{base: srv.URL, token: "tok", http: srv.Client()}, "/stream/logs/2/1/3", func(l []LogLine) {
		calls++
		got = append(got, l...)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[4].Text != "line 4" {
		t.Fatalf("lines = %+v", got)
	}
	if calls > 2 {
		t.Errorf("5 lines at once should arrive in one or two batches, got %d", calls)
	}
}

func TestStopFollowEndsTheStream(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user":
			_, _ = io.WriteString(w, `{"login":"k"}`)
		case "/api/repos/lookup/o/r":
			_, _ = io.WriteString(w, `{"id":2,"active":true}`)
		default: // the log stream: open until the client leaves
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}
	}))
	defer srv.Close()
	defer close(release)

	s := testService("https://github.com/o/r")
	if _, err := s.SaveServer(srv.URL, "tok"); err != nil {
		t.Fatal(err)
	}
	id, err := s.FollowStepLog("/repo", 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	s.StopFollow(id)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		n := len(s.streams)
		s.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the stream is still open after StopFollow")
}
