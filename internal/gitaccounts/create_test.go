package gitaccounts

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type createCall struct {
	Path string
	Auth string
	Body map[string]any
}

// fakeRepoHost answers /user and repository creation; publicAnyway makes it ignore "private".
func fakeRepoHost(t *testing.T, publicAnyway bool) *[]createCall {
	t.Helper()
	var mu sync.Mutex
	calls := &[]createCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"octo"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/user/orgs":
			_, _ = w.Write([]byte(`[{"login":"acme"}]`))
		case r.Method == http.MethodPost && (r.URL.Path == "/user/repos" || strings.HasPrefix(r.URL.Path, "/orgs/")):
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			*calls = append(*calls, createCall{Path: r.URL.Path, Body: body})
			mu.Unlock()
			if body["name"] == "taken" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Repository creation failed.","errors":[{"message":"name already exists on this account"}]}`))
				return
			}
			owner := "octo"
			if strings.HasPrefix(r.URL.Path, "/orgs/") {
				owner = strings.Split(r.URL.Path, "/")[2]
			}
			private := body["private"] == true && !publicAnyway
			_ = json.NewEncoder(w).Encode(map[string]any{
				"full_name": owner + "/" + body["name"].(string),
				"clone_url": "https://github.com/" + owner + "/" + body["name"].(string) + ".git",
				"html_url":  "https://github.com/" + owner + "/" + body["name"].(string),
				"private":   private,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	old := apiBaseFor
	apiBaseFor = func(Account) string { return srv.URL }
	t.Cleanup(func() { apiBaseFor = old })
	return calls
}

func githubAccount(t *testing.T, s *Service) Account {
	t.Helper()
	// SaveAccount verifies the token against /user, which the fake answers.
	acc, err := s.SaveAccount(AccountInput{Provider: ProviderGitHub, Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	return acc
}

// The repository goes to the owner picked in the dialog (an organization gets its own endpoint,
// not the user's), private stays private, and nothing is auto-initialized on the host (a README
// there would make the first push of local history fail).
func TestCreateRemoteRepositoryOwnerAndVisibility(t *testing.T) {
	calls := fakeRepoHost(t, false)
	s, _ := newTestService(t)
	acc := githubAccount(t, s)

	owners, err := s.ListRepoOwners(acc.ID)
	if err != nil || owners.Login != "octo" || len(owners.Orgs) != 1 || owners.Orgs[0] != "acme" {
		t.Fatalf("owners: %+v %v", owners, err)
	}

	r, err := s.CreateRemoteRepository(CreateRepoInput{AccountID: acc.ID, Owner: "acme", Name: "app", Private: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.FullName != "acme/app" || !r.Private || r.CloneURL != "https://github.com/acme/app.git" {
		t.Fatalf("created %+v", r)
	}
	r, err = s.CreateRemoteRepository(CreateRepoInput{AccountID: acc.ID, Owner: "octo", Name: "tool"})
	if err != nil || r.FullName != "octo/tool" || r.Private {
		t.Fatalf("user repository: %+v %v", r, err)
	}
	if len(*calls) != 2 || (*calls)[0].Path != "/orgs/acme/repos" || (*calls)[1].Path != "/user/repos" {
		t.Fatalf("calls %+v", *calls)
	}
	for _, c := range *calls {
		if c.Body["auto_init"] != false {
			t.Fatalf("auto_init must be false: %+v", c.Body)
		}
	}
	if (*calls)[0].Body["private"] != true || (*calls)[1].Body["private"] != false {
		t.Fatalf("private flags %+v", *calls)
	}
}

func TestCreateRemoteRepositoryRefusesAndExplains(t *testing.T) {
	calls := fakeRepoHost(t, false)
	s, _ := newTestService(t)
	acc := githubAccount(t, s)

	for _, bad := range []CreateRepoInput{
		{AccountID: acc.ID, Name: "../admin"},
		{AccountID: acc.ID, Name: "a/b"},
		{AccountID: acc.ID, Name: ".."},
		{AccountID: acc.ID, Name: "ok", Owner: "acme/../x"},
	} {
		if _, err := s.CreateRemoteRepository(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("invalid input reached the API: %+v", *calls)
	}
	_, err := s.CreateRemoteRepository(CreateRepoInput{AccountID: acc.ID, Name: "taken"})
	if err == nil || !strings.Contains(err.Error(), "already has a repository named taken") {
		t.Fatalf("name clash not explained: %v", err)
	}

	noToken, err := s.SaveAccount(AccountInput{Provider: ProviderOther, Host: "git.example.com", Username: "me"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRemoteRepository(CreateRepoInput{AccountID: noToken.ID, Name: "x"}); err == nil {
		t.Fatal("an account without API support must be refused")
	}
}

// A host that ignores "private" must not get its public repository reported as a success: the
// next step would push the project's code into public view.
func TestCreateRemoteRepositoryCatchesPublicInsteadOfPrivate(t *testing.T) {
	fakeRepoHost(t, true)
	s, _ := newTestService(t)
	acc := githubAccount(t, s)
	_, err := s.CreateRemoteRepository(CreateRepoInput{AccountID: acc.ID, Name: "secret", Private: true})
	if err == nil || !strings.Contains(err.Error(), "PUBLIC") {
		t.Fatalf("public repository not reported: %v", err)
	}
}
