package httpclient

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `@host = {{baseUrl}}/api
@token = secret

### List users
GET {{host}}/users
  ?page=2
  &limit=10
Accept: application/json
Authorization: Bearer {{token}}

###
# @name createUser
POST {{host}}/users HTTP/1.1
Content-Type: application/json

{"name": "{{name}}", "id": "{{$uuid}}"}

> {% client.global.set("id", response.body.id) %}

### Upload
# @no-redirect
PUT {{host}}/upload
Content-Type: application/json

< ./body.json
`

func TestParse(t *testing.T) {
	p := Parse(sample)
	if len(p.Requests) != 3 {
		t.Fatalf("requests = %d, want 3: %+v", len(p.Requests), p.Requests)
	}
	r0 := p.Requests[0]
	if r0.Name != "List users" || r0.Method != "GET" || r0.URL != "{{host}}/users?page=2&limit=10" {
		t.Fatalf("r0 = %+v", r0)
	}
	if len(r0.Headers) != 2 || r0.Headers[1].Value != "Bearer {{token}}" || r0.Body != "" {
		t.Fatalf("r0 headers/body = %+v", r0)
	}
	r1 := p.Requests[1]
	if r1.Name != "createUser" || r1.Method != "POST" || r1.URL != "{{host}}/users" {
		t.Fatalf("r1 = %+v", r1)
	}
	if r1.Body != `{"name": "{{name}}", "id": "{{$uuid}}"}` {
		t.Fatalf("r1 body = %q", r1.Body)
	}
	r2 := p.Requests[2]
	if !r2.NoRedirect || r2.BodyFile != "./body.json" || r2.Body != "" {
		t.Fatalf("r2 = %+v", r2)
	}
	if p.Variables["host"] != "{{baseUrl}}/api" || p.Variables["token"] != "secret" {
		t.Fatalf("vars = %v", p.Variables)
	}
	if r0.RequestLine != 5 {
		t.Fatalf("r0 request line = %d", r0.RequestLine)
	}
}

func TestParseBareURL(t *testing.T) {
	p := Parse("https://example.com/health\n")
	if len(p.Requests) != 1 || p.Requests[0].Method != "GET" {
		t.Fatalf("got %+v", p.Requests)
	}
}

func TestResolverErrorsAndCycles(t *testing.T) {
	r := &resolver{fileVars: map[string]string{"a": "{{b}}", "b": "{{a}}"}, envVars: map[string]string{}}
	if _, err := r.resolve("{{a}}"); err == nil {
		t.Fatal("expected cycle error")
	}
	if _, err := r.resolve("{{missing}}"); err == nil || !strings.Contains(err.Error(), "unknown variable") {
		t.Fatalf("err = %v", err)
	}
	r.envVars["x"] = "1"
	if v, err := r.resolve("n={{ x }}"); err != nil || v != "n=1" {
		t.Fatalf("v=%q err=%v", v, err)
	}
}

func TestExecuteEndToEnd(t *testing.T) {
	var gotAuth, gotBody, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.RawQuery
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		switch r.URL.Path {
		case "/api/upload":
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	httpFile := filepath.Join(dir, "api", "users.http")
	if err := os.MkdirAll(filepath.Dir(httpFile), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, envFileName), []byte(`{"dev":{"baseUrl":"`+srv.URL+`","name":"public"}}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, privateEnvName), []byte(`{"dev":{"name":"Igor"}}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "api", "body.json"), []byte(`{"file":1}`), 0o644)

	s := NewService()
	if envs := s.ListEnvironments(dir, httpFile); len(envs) != 1 || envs[0] != "dev" {
		t.Fatalf("envs = %v", envs)
	}
	opts := ExecuteOptions{WorkspaceRoot: dir, FilePath: httpFile, Content: sample, Env: "dev"}

	resp, err := s.Execute("r1", opts)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 201 || resp.BodyEncoding != "text" || resp.Body != `{"ok":true}` {
		t.Fatalf("resp = %+v", resp)
	}
	if gotAuth != "Bearer secret" || gotQuery != "page=2&limit=10" {
		t.Fatalf("auth=%q query=%q", gotAuth, gotQuery)
	}

	opts.Index = 1
	if _, err := s.Execute("", opts); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(gotBody, `{"name": "Igor", "id": "`) {
		t.Fatalf("private env should override public; body = %q", gotBody)
	}

	opts.Index = 2
	resp, err = s.Execute("", opts)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusFound || gotBody != `{"file":1}` {
		t.Fatalf("no-redirect/body file: status=%d body=%q", resp.Status, gotBody)
	}

	// Unknown environment and missing variables are reported, not sent.
	opts.Env = "prod"
	if _, err := s.Execute("", opts); err == nil {
		t.Fatal("expected unknown environment error")
	}
	opts.Env = ""
	if _, err := s.Execute("", opts); err == nil || !strings.Contains(err.Error(), "baseUrl") {
		t.Fatalf("expected unknown variable error, got %v", err)
	}
}

func TestBodyFileMustStayInsideProject(t *testing.T) {
	dir := t.TempDir()
	if _, err := resolveBodyFile(dir, filepath.Join(dir, "a.http"), "../../etc/passwd"); err == nil {
		t.Fatal("expected outside-project error")
	}
}

func TestRejectsNonHTTPSchemes(t *testing.T) {
	s := NewService()
	_, err := s.Execute("", ExecuteOptions{Content: "GET file:///etc/passwd\n"})
	if err == nil {
		t.Fatal("expected scheme error")
	}
}
