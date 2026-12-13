package gitaccounts

import (
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

// API features (pull requests, comments) must act as the project's account, never as another
// stored or ambient identity, and must not silently fall back when that account can't be used.
func TestAPITokenUsesOnlyTheProjectAccount(t *testing.T) {
	isolateGit(t)
	s, _ := newTestService(t)
	repo := gitInit(t, "https://github.com/acme/app.git")

	work, err := s.st.upsert(Account{Label: "work", Provider: ProviderGitHub, Host: "github.com", HasToken: true}, "work-token")
	if err != nil {
		t.Fatal(err)
	}
	// Another GitHub account stored first: picking "the first account on the host" would use it.
	if _, err := s.st.upsert(Account{Label: "personal", Provider: ProviderGitHub, Host: "github.com", HasToken: true}, "personal-token"); err != nil {
		t.Fatal(err)
	}
	gitlab, err := s.st.upsert(Account{Label: "lab", Provider: ProviderGitLab, Host: "gitlab.com", HasToken: true}, "lab-token")
	if err != nil {
		t.Fatal(err)
	}
	noTok, err := s.st.upsert(Account{Label: "notoken", Provider: ProviderGitHub, Host: "github.com"}, "")
	if err != nil {
		t.Fatal(err)
	}

	// Unbound, not enforced: caller may fall back.
	if tok, _, use, err := s.apiToken(repo, "github.com"); tok != "" || use || err != nil {
		t.Fatalf("unbound: got %q %v %v", tok, use, err)
	}
	// Unbound, enforced: must ask, like a push does.
	SetEnforced(true)
	t.Cleanup(func() { SetEnforced(false) })
	if _, _, use, err := s.apiToken(repo, "github.com"); use || !errors.Is(err, ErrNoAccount) {
		t.Fatalf("enforced unbound must return ErrNoAccount, got %v %v", use, err)
	}

	if err := s.st.setBinding(repo, work.ID); err != nil {
		t.Fatal(err)
	}
	tok, name, use, err := s.apiToken(repo, "github.com")
	if tok != "work-token" || name != "work" || !use || err != nil {
		t.Fatalf("bound: got %q %q %v %v", tok, name, use, err)
	}

	// Account for another host, or without a token: no fallback to some other token.
	for _, id := range []string{gitlab.ID, noTok.ID} {
		if err := s.st.setBinding(repo, id); err != nil {
			t.Fatal(err)
		}
		tok, _, use, err := s.apiToken(repo, "github.com")
		if tok != "" || !use || !errors.Is(err, ErrAccountHasNoToken) {
			t.Fatalf("account %s: got %q %v %v", id, tok, use, err)
		}
	}

	if err := s.st.setBinding(repo, SystemBinding); err != nil {
		t.Fatal(err)
	}
	if tok, _, use, err := s.apiToken(repo, "github.com"); tok != "" || use || err != nil {
		t.Fatalf("system binding must let the caller use system tokens: %q %v %v", tok, use, err)
	}
}

// A linked worktree is the same repository as its main checkout: switching to it must keep the
// main checkout's account (it used to be "no account chosen", and the PR badge flooded the log
// with ErrNoAccount on every status refresh). An account chosen for the worktree itself wins.
func TestWorktreeUsesMainCheckoutAccount(t *testing.T) {
	isolateGit(t)
	s, _ := newTestService(t)
	SetEnforced(true)
	t.Cleanup(func() { SetEnforced(false) })
	repo := gitInit(t, "https://github.com/acme/app.git")
	wt := filepath.Join(t.TempDir(), "app-feature")
	for _, args := range [][]string{
		{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"},
		{"worktree", "add", "-q", "-b", "feature", wt},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}

	work, err := s.st.upsert(Account{Label: "work", Provider: ProviderGitHub, Host: "github.com", HasToken: true}, "work-token")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.st.upsert(Account{Label: "other", Provider: ProviderGitHub, Host: "github.com", HasToken: true}, "other-token")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.setBinding(repo, work.ID); err != nil {
		t.Fatal(err)
	}

	if tok, _, _, err := s.apiToken(wt, "github.com"); tok != "work-token" || err != nil {
		t.Fatalf("worktree API token: got %q %v, want the main checkout's account", tok, err)
	}
	if _, _, err := s.gitOptions(wt, true); err != nil {
		t.Fatalf("worktree network git: %v", err)
	}
	if plan := s.PrepareNetwork(wt); plan.NeedsChoice {
		t.Fatal("worktree must not ask for an account when its repository has one")
	}
	if pa := s.GetProjectAccount(wt); pa.Account == nil || pa.Account.ID != work.ID {
		t.Fatalf("worktree project account: %+v", pa)
	}

	if err := s.st.setBinding(wt, other.ID); err != nil {
		t.Fatal(err)
	}
	if tok, _, _, _ := s.apiToken(wt, "github.com"); tok != "other-token" {
		t.Fatalf("the worktree's own account must win, got %q", tok)
	}
	if tok, _, _, _ := s.apiToken(repo, "github.com"); tok != "work-token" {
		t.Fatalf("the main checkout keeps its account, got %q", tok)
	}
}
