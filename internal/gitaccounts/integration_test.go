package gitaccounts_test

import (
	"context"
	"net/http"
	"net/http/cgi" //nolint:gosec // G504: local test git server; httpoxy only affects Go < 1.6.3
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"scarp/internal/git"
	"scarp/internal/gitaccounts"
)

// End-to-end checks of strict sender control through the real Git service: a project without a
// chosen account never talks to a remote, and a bound project pushes with its own token and
// author, never with the user's own credentials or identity.

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	run(t, dir, "init", "-q", "-b", "main")
	run(t, dir, "config", "user.name", "Personal Me")
	run(t, dir, "config", "user.email", "personal@example.com")
	run(t, dir, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", "a.txt")
	return dir
}

func newBare(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "init", "-q", "--bare", "-b", "main")
	run(t, dir, "config", "http.receivepack", "true")
	return dir
}

func hasMain(bare string) bool {
	return exec.Command("git", "-C", bare, "rev-parse", "--verify", "-q", "main").Run() == nil
}

func TestUnboundProjectNeverTalksToRemote(t *testing.T) {
	gitaccounts.IsolateGit(t)
	acc := gitaccounts.UseTestShared(t)
	gitaccounts.SetEnforced(true)
	t.Cleanup(func() { gitaccounts.SetEnforced(false) })

	bare := newBare(t, t.TempDir())
	repo := newRepo(t)
	svc := git.NewService()
	if _, err := svc.Commit(repo, "local work", false); err != nil {
		t.Fatalf("local commands must work without an account: %v", err)
	}
	run(t, repo, "remote", "add", "origin", bare)

	ops := map[string]func() error{
		"Push":       func() error { _, err := svc.Push(repo); return err },
		"PushBranch": func() error { _, err := svc.PushBranch(repo, "main", "origin", "main", false, ""); return err },
		"Update":     func() error { _, err := svc.UpdateBranch(repo, "", "merge", false); return err },
		"PullRebase": func() error { _, err := svc.PullRebase(repo, "origin/main"); return err },
		"Fetch":      func() error { _, err := svc.Fetch(context.Background(), repo); return err },
		"FetchPrune": func() error { _, err := svc.FetchPrune(repo); return err },
	}
	for name, op := range ops {
		if err := op(); err == nil || !strings.Contains(err.Error(), "no Git account") {
			t.Errorf("%s in an unbound project: want refusal, got %v", name, err)
		}
	}
	if hasMain(bare) {
		t.Fatal("remote received a push from an unbound project")
	}

	// Choosing plain system Git is an explicit per-project decision and then works.
	if err := acc.SetProjectAccount(repo, gitaccounts.SystemBinding); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushBranch(repo, "main", "origin", "main", false, ""); err != nil {
		t.Fatalf("system-bound project must push: %v", err)
	}
	if !hasMain(bare) {
		t.Fatal("push did not reach the remote")
	}
}

// gitHTTPServer serves bare repositories under root over HTTPS with basic auth and records every
// user:password pair it was offered. Only want is accepted.
func gitHTTPServer(t *testing.T, root, want string) (*httptest.Server, func() []string) {
	t.Helper()
	execPath := run(t, ".", "--exec-path")
	backend := &cgi.Handler{
		Path: filepath.Join(execPath, "git-http-backend"),
		Env:  []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=tester"},
	}
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); ok {
			mu.Lock()
			seen = append(seen, u+":"+p)
			mu.Unlock()
			if u+":"+p == want {
				backend.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
}

func TestBoundProjectPushesWithAccountTokenAndAuthor(t *testing.T) {
	gitaccounts.IsolateGit(t)
	t.Setenv("GIT_SSL_NO_VERIFY", "1")
	accounts := gitaccounts.UseTestShared(t)
	gitaccounts.SetEnforced(true)
	t.Cleanup(func() { gitaccounts.SetEnforced(false) })

	// The user's own config offers other credentials for every host: they must never be used.
	helper := "[credential]\n\thelper = \"!f() { echo username=personal; echo password=personal-pass; }; f\"\n"
	if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(helper), 0o600); err != nil {
		t.Fatal(err)
	}

	srvRoot := t.TempDir()
	bare := newBare(t, filepath.Join(srvRoot, "app.git"))
	srv, seen := gitHTTPServer(t, srvRoot, "me:tok")
	host := strings.TrimPrefix(srv.URL, "https://")

	acc, err := accounts.SaveAccount(gitaccounts.AccountInput{
		Provider: gitaccounts.ProviderOther, Host: host, Username: "me", Token: "tok",
		Name: "Work Me", Email: "work@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := newRepo(t)
	run(t, repo, "remote", "add", "origin", (&url.URL{Scheme: "https", Host: host, Path: "/app.git"}).String())
	if err := accounts.SetProjectAccount(repo, acc.ID); err != nil {
		t.Fatal(err)
	}
	// Even if the repository config drifts later, Scarp commits as the account.
	run(t, repo, "config", "user.name", "Personal Me")
	run(t, repo, "config", "user.email", "personal@example.com")

	svc := git.NewService()
	if _, err := svc.Commit(repo, "work", false); err != nil {
		t.Fatal(err)
	}
	if who := run(t, repo, "log", "-1", "--format=%an <%ae> / %cn <%ce>"); who != "Work Me <work@example.com> / Work Me <work@example.com>" {
		t.Fatalf("commit identity = %q", who)
	}
	if _, err := svc.PushBranch(repo, "main", "origin", "main", false, ""); err != nil {
		t.Fatalf("push with the account token failed: %v", err)
	}
	if !hasMain(bare) {
		t.Fatal("push did not reach the server")
	}
	if _, err := svc.Fetch(context.Background(), repo); err != nil {
		t.Fatalf("fetch with the account token failed: %v", err)
	}
	creds := seen()
	if len(creds) == 0 {
		t.Fatal("server never got credentials")
	}
	for _, c := range creds {
		if c != "me:tok" {
			t.Fatalf("server was offered foreign credentials %q (all: %v)", c, creds)
		}
	}
}

// A sub-project initialized inside a repository bound to an account is a new, unbound
// repository: its commits must not silently take the outer project's account as author (the
// repository location of the folder was cached before git init).
func TestNestedInitDoesNotInheritOuterAccount(t *testing.T) {
	gitaccounts.IsolateGit(t)
	accounts := gitaccounts.UseTestShared(t)
	if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte("[user]\n\tname = Own Me\n\temail = own@example.com\n[commit]\n\tgpgsign = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	acc, err := accounts.SaveAccount(gitaccounts.AccountInput{
		Provider: gitaccounts.ProviderOther, Host: "git.example.com", Username: "me",
		Name: "Work Me", Email: "work@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	outer := newRepo(t)
	if err := accounts.SetProjectAccount(outer, acc.ID); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(outer, "service")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	svc := git.NewService()
	// Scarp asks about the folder before it becomes a repository (status refresh).
	if _, err := svc.GetStatus(sub); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InitRepository(sub, git.InitOptions{AllowNested: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InitialCommit(sub, "first"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, sub, "log", "-1", "--format=%ae"); got != "own@example.com" {
		t.Fatalf("nested repository committed as %q, want the user's own identity", got)
	}
}
