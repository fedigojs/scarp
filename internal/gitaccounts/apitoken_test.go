package gitaccounts

import (
	"errors"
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
