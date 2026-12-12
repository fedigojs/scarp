package gitaccounts

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type memSecrets struct{ m map[string]string }

func (m *memSecrets) Get(id string) (string, error) {
	v, ok := m.m[id]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}
func (m *memSecrets) Set(id, token string) error { m.m[id] = token; return nil }
func (m *memSecrets) Delete(id string) error     { delete(m.m, id); return nil }

func newTestService(t *testing.T) (*Service, *memSecrets) {
	t.Helper()
	sec := &memSecrets{m: map[string]string{}}
	return &Service{st: newStore(filepath.Join(t.TempDir(), "git-accounts.json"), sec)}, sec
}

// isolateGit keeps the user's global git config (helpers, identity) out of the tests.
func isolateGit(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
}

func gitInit(t *testing.T, remote string) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", remote}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

func fakeGitHub(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/user":
			w.Header().Set("X-OAuth-Scopes", "repo, read:org")
			_, _ = w.Write([]byte(`{"login":"octo","name":"Octo Cat","email":"octo@example.com"}`))
		case "/user/emails":
			_, _ = w.Write([]byte(`[{"email":"octo@example.com","verified":true}]`))
		case "/repos/acme/app":
			_, _ = w.Write([]byte(`{"permissions":{"admin":false,"push":true,"pull":true}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	old := apiBaseFor
	apiBaseFor = func(Account) string { return srv.URL }
	t.Cleanup(func() { apiBaseFor = old })
}

func TestParseRemoteURL(t *testing.T) {
	cases := []struct{ in, scheme, host, path string }{
		{"https://github.com/acme/app.git", "https", "github.com", "acme/app"},
		{"https://user@GitLab.example.com:8443/group/sub/app", "https", "gitlab.example.com", "group/sub/app"},
		{"git@github.com:acme/app.git", "ssh", "github.com", "acme/app"},
		{"ssh://git@bitbucket.org:22/team/app.git", "ssh", "bitbucket.org", "team/app"},
		{"/srv/repos/app.git", "file", "", ""},
	}
	for _, c := range cases {
		got, ok := parseRemoteURL(c.in)
		if !ok || got.Scheme != c.scheme || got.Host != c.host || got.Path != c.path {
			t.Errorf("parseRemoteURL(%q) = %+v, %v", c.in, got, ok)
		}
	}
}

func TestSaveAccountVerifiesTokenAndKeepsItOutOfJSON(t *testing.T) {
	fakeGitHub(t)
	s, sec := newTestService(t)

	if _, err := s.SaveAccount(AccountInput{Provider: ProviderGitHub, Token: "bad"}); err == nil {
		t.Fatal("a rejected token must not be saved")
	}
	acc, err := s.SaveAccount(AccountInput{Provider: ProviderGitHub, Token: "good"})
	if err != nil {
		t.Fatal(err)
	}
	if acc.Host != "github.com" || acc.Login != "octo" || acc.Name != "Octo Cat" || acc.Email != "octo@example.com" || !acc.HasToken {
		t.Fatalf("unexpected account %+v", acc)
	}
	if sec.m[acc.ID] != "good" {
		t.Fatal("token not stored in the keychain")
	}
	data, _ := os.ReadFile(s.st.path)
	if strings.Contains(string(data), "good") {
		t.Fatal("token leaked into the JSON file")
	}

	// Editing without a token keeps the stored one.
	acc2, err := s.SaveAccount(AccountInput{ID: acc.ID, Provider: ProviderGitHub, Name: "Octo", Email: "octo@example.com"})
	if err != nil || !acc2.HasToken || acc2.Login != "octo" || sec.m[acc.ID] != "good" {
		t.Fatalf("edit lost the token: %+v %v", acc2, err)
	}

	if err := s.RemoveAccount(acc.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := sec.m[acc.ID]; ok || len(s.ListAccounts()) != 0 {
		t.Fatal("remove must delete the account and its keychain entry")
	}
}

func TestBindingControlsAuthorAndCredentials(t *testing.T) {
	isolateGit(t)
	s, _ := newTestService(t)
	acc, err := s.SaveAccount(AccountInput{Provider: ProviderOther, Host: "git.example.com", Username: "me", Name: "Me Myself", Email: "me@example.com", Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	repo := gitInit(t, "https://git.example.com/acme/app.git")

	plan := s.PrepareNetwork(repo)
	if !plan.NeedsChoice || plan.NoAccounts || len(plan.Candidates) != 1 {
		t.Fatalf("an unbound project must ask even with one matching account: %+v", plan)
	}
	if err := s.SetProjectAccount(repo, acc.ID); err != nil {
		t.Fatal(err)
	}
	if name, _ := gitQuick(repo, "config", "--local", "user.name"); name != "Me Myself" {
		t.Fatalf("user.name = %q", name)
	}
	if email, _ := gitQuick(repo, "config", "--local", "user.email"); email != "me@example.com" {
		t.Fatalf("user.email = %q", email)
	}
	if p := s.PrepareNetwork(repo); p.NeedsChoice {
		t.Fatalf("a bound project must not ask again: %+v", p)
	}

	local, _, err := s.gitOptions(repo, false)
	if err != nil || !strings.Contains(strings.Join(local, " "), "user.email=me@example.com") {
		t.Fatalf("local commands must carry the account author: %v %v", local, err)
	}
	args, env, err := s.gitOptions(filepath.Join(repo, "."), true)
	if err != nil || len(args) == 0 {
		t.Fatalf("bound project must get credentials: %v", err)
	}
	for _, a := range args {
		if strings.Contains(a, "tok") && !strings.Contains(a, envToken) {
			t.Fatal("token must not appear in argv")
		}
	}

	// git must hand out the account for git.example.com and nothing at all for other hosts, even
	// when the user's own config has credential helpers (global and host-specific).
	gc := os.Getenv("GIT_CONFIG_GLOBAL")
	sys := "\t\thelper = \"!f() { echo username=system; echo password=system; }; f\"\n"
	if err := os.WriteFile(gc, []byte("[credential]\n"+sys+"[credential \"https://other.example.com\"]\n"+sys), 0o600); err != nil {
		t.Fatal(err)
	}
	fill := func(host string) string {
		cmd := exec.Command("git", append(append([]string{"-C", repo}, args...), "credential", "fill")...)
		cmd.Env = gitEnv(env...)
		cmd.Stdin = strings.NewReader("protocol=https\nhost=" + host + "\n\n")
		out, _ := cmd.CombinedOutput()
		return string(out)
	}
	if out := fill("git.example.com"); !strings.Contains(out, "username=me") || !strings.Contains(out, "password=tok") {
		t.Fatalf("account host got %q", out)
	}
	for _, h := range []string{"other.example.com", "github.com"} {
		if out := fill(h); strings.Contains(out, "password=") {
			t.Fatalf("%s must get no credentials, got %q", h, out)
		}
	}

	if err := s.SetProjectAccount(repo, SystemBinding); err != nil {
		t.Fatal(err)
	}
	if a, _, _ := s.gitOptions(repo, true); a != nil {
		t.Fatal("system binding must use plain git")
	}
}

func TestEnforcedRefusesNetworkWithoutAccount(t *testing.T) {
	isolateGit(t)
	SetEnforced(true)
	t.Cleanup(func() { SetEnforced(false) })
	s, _ := newTestService(t)
	repo := gitInit(t, "https://git.example.com/acme/app.git")

	if p := s.PrepareNetwork(repo); !p.NeedsChoice || !p.NoAccounts {
		t.Fatalf("no accounts must ask to add one: %+v", p)
	}
	if _, _, err := s.gitOptions(repo, true); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("network command without an account must be refused, got %v", err)
	}
	if _, _, err := s.gitOptions(repo, false); err != nil {
		t.Fatalf("local commands must keep working: %v", err)
	}
	if _, _, err := s.gitOptions(t.TempDir(), true); err != nil {
		t.Fatalf("outside a repository (clone) nothing is refused: %v", err)
	}
}

func TestPrepareNetworkListsMatchingAccountsFirst(t *testing.T) {
	isolateGit(t)
	s, _ := newTestService(t)
	for _, in := range []AccountInput{
		{Provider: ProviderOther, Host: "elsewhere.example.com", Label: "other", Username: "o"},
		{Provider: ProviderOther, Host: "git.example.com", Label: "work", Username: "w"},
	} {
		if _, err := s.SaveAccount(in); err != nil {
			t.Fatal(err)
		}
	}
	repo := gitInit(t, "git@git.example.com:acme/app.git")
	plan := s.PrepareNetwork(repo)
	if !plan.NeedsChoice || len(plan.Candidates) != 2 || plan.Candidates[0].Label != "work" || plan.RemoteHost != "git.example.com" {
		t.Fatalf("unexpected plan %+v", plan)
	}
	if err := s.SetProjectAccount(repo, plan.Candidates[0].ID); err != nil {
		t.Fatal(err)
	}
	if p := s.PrepareNetwork(repo); p.NeedsChoice {
		t.Fatal("chosen account must stick to the project")
	}
}

func TestCheckAccessGitHub(t *testing.T) {
	isolateGit(t)
	fakeGitHub(t)
	s, _ := newTestService(t)
	acc, err := s.SaveAccount(AccountInput{Provider: ProviderGitHub, Token: "good", Email: "other@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	repo := gitInit(t, "git@github.com:acme/app.git")
	res := s.CheckAccess(acc.ID, repo)
	if !res.TokenOK || res.Login != "octo" || res.RepoAccess != "push" || res.Repo != "acme/app" {
		t.Fatalf("unexpected result %+v", res)
	}
	if len(res.Scopes) != 2 || res.RemoteChecked {
		t.Fatalf("scopes %v, ssh remote must not be ls-remote'd with the token: %+v", res.Scopes, res)
	}
	joined := strings.Join(res.Notes, "\n")
	if !strings.Contains(joined, "not a verified address") || !strings.Contains(joined, "SSH key") {
		t.Fatalf("expected e-mail and SSH notes, got %q", joined)
	}
}

func TestSaveAccountValidation(t *testing.T) {
	s, _ := newTestService(t)
	for _, in := range []AccountInput{
		{Provider: "svn"},
		{Provider: ProviderOther},
		{Provider: ProviderOther, Host: "h", Token: "a b"},
		{Provider: ProviderOther, Host: "h", Email: "nope"},
		{Provider: ProviderOther, Host: "h", Name: "x\ny"},
		{Provider: ProviderBitbucket, Token: "t"},
	} {
		if _, err := s.SaveAccount(in); err == nil {
			t.Errorf("expected an error for %+v", in)
		}
	}
	acc, err := s.SaveAccount(AccountInput{Provider: ProviderOther, Host: "https://Git.Example.com/x", Email: "a@b.c"})
	if err != nil || acc.Host != "git.example.com" || acc.HasToken || acc.Label != "a@b.c" {
		t.Fatalf("identity-only account: %+v %v", acc, err)
	}
}
