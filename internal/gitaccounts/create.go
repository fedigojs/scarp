package gitaccounts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Creating the repository on the Git host for a project that has none there yet ("Create on
// GitHub"). GitHub (also Enterprise) and Gitea/Forgejo share the API shape.

// CreateRepoInput is what the Create Repository dialog sends.
type CreateRepoInput struct {
	AccountID   string `json:"accountId"`
	Owner       string `json:"owner"` // the account's login or one of its organizations
	Name        string `json:"name"`
	Description string `json:"description"`
	Private     bool   `json:"private"`
}

// CreatedRepo is the new repository on the host.
type CreatedRepo struct {
	FullName string `json:"fullName"`
	CloneURL string `json:"cloneUrl"` // HTTPS, so the account's token authenticates pushes
	HTMLURL  string `json:"htmlUrl"`
	Private  bool   `json:"private"`
}

// RepoOwners is where the account may create a repository.
type RepoOwners struct {
	Login string   `json:"login"`
	Orgs  []string `json:"orgs"`
}

// repoNameRe is what GitHub and Gitea accept as a repository name.
var repoNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

// ownerRe is a user or organization name (no path separators or dots that would change the API
// path).
var ownerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9_-]{0,38}[A-Za-z0-9])?$|^[A-Za-z0-9]$`)

func canCreateRepos(acc Account) bool {
	return acc.Provider == ProviderGitHub || acc.Provider == ProviderGitea
}

func (s *Service) creatorAccount(id string) (Account, string, error) {
	acc, ok := s.st.get(id)
	if !ok {
		return acc, "", errors.New("account not found")
	}
	if !canCreateRepos(acc) {
		return acc, "", errors.New("creating repositories is supported for GitHub and Gitea/Forgejo accounts")
	}
	token := ""
	if acc.HasToken {
		token = s.st.token(acc.ID)
	}
	if token == "" {
		return acc, "", errors.New("this account has no token: edit it in Settings → Git and paste one")
	}
	return acc, token, nil
}

// ListRepoOwners returns the account's login and the organizations it belongs to.
func (s *Service) ListRepoOwners(accountID string) (*RepoOwners, error) {
	acc, token, err := s.creatorAccount(accountID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
	defer cancel()
	var u struct {
		Login string `json:"login"`
	}
	if _, err := apiGet(ctx, acc, token, "/user", &u); err != nil {
		return nil, err
	}
	res := &RepoOwners{Login: u.Login, Orgs: []string{}}
	var orgs []struct {
		Login    string `json:"login"`
		Username string `json:"username"` // Gitea
	}
	// Organizations are optional: a token without read:org still creates under the user.
	if _, err := apiGet(ctx, acc, token, "/user/orgs?per_page=100", &orgs); err == nil {
		for _, o := range orgs {
			name := o.Login
			if name == "" {
				name = o.Username
			}
			if name != "" {
				res.Orgs = append(res.Orgs, name)
			}
		}
	}
	return res, nil
}

// CreateRemoteRepository creates an empty repository on the account's host. It is never
// initialized there (no README), so the local history can be pushed as it is.
func (s *Service) CreateRemoteRepository(in CreateRepoInput) (*CreatedRepo, error) {
	acc, token, err := s.creatorAccount(in.AccountID)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if !repoNameRe.MatchString(name) || name == "." || name == ".." {
		return nil, fmt.Errorf("invalid repository name %q: use letters, digits, '.', '-' and '_'", name)
	}
	owner := strings.TrimSpace(in.Owner)
	if owner != "" && !ownerRe.MatchString(owner) {
		return nil, fmt.Errorf("invalid owner %q", owner)
	}
	ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
	defer cancel()
	path := "/user/repos"
	if owner != "" {
		var u struct {
			Login string `json:"login"`
		}
		if _, err := apiGet(ctx, acc, token, "/user", &u); err != nil {
			return nil, err
		}
		if !strings.EqualFold(owner, u.Login) {
			path = "/orgs/" + url.PathEscape(owner) + "/repos"
		}
	}
	body := map[string]any{
		"name":        name,
		"description": strings.TrimSpace(in.Description),
		"private":     in.Private,
		"auto_init":   false,
	}
	var r struct {
		FullName string `json:"full_name"`
		CloneURL string `json:"clone_url"`
		HTMLURL  string `json:"html_url"`
		Private  bool   `json:"private"`
	}
	if err := apiPost(ctx, acc, token, path, body, &r); err != nil {
		return nil, createError(err, owner, name)
	}
	if r.CloneURL == "" {
		return nil, errors.New("the server did not return the new repository's URL")
	}
	// Never report success for a repository that came out public when private was asked for.
	if in.Private && !r.Private {
		return nil, fmt.Errorf("%s was created but is PUBLIC although private was asked for: make it private on the host before pushing", r.FullName)
	}
	return &CreatedRepo{FullName: r.FullName, CloneURL: r.CloneURL, HTMLURL: r.HTMLURL, Private: r.Private}, nil
}

func createError(err error, owner, name string) error {
	var ae *apiError
	if !errors.As(err, &ae) {
		return err
	}
	where := owner
	if where == "" {
		where = "your account"
	}
	switch ae.Status {
	case http.StatusUnprocessableEntity, http.StatusConflict:
		if strings.Contains(strings.ToLower(ae.Body), "already exist") {
			return fmt.Errorf("%s already has a repository named %s", where, name)
		}
		var msg struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal([]byte(ae.Body), &msg)
		if msg.Message != "" {
			return fmt.Errorf("the host refused the repository: %s", msg.Message)
		}
	case http.StatusForbidden, http.StatusNotFound:
		return fmt.Errorf("the token may not create repositories in %s (classic GitHub tokens need the repo scope; fine-grained ones need Administration: read and write)", where)
	}
	return err
}

func apiPost(ctx context.Context, acc Account, token, path string, in, out any) error {
	base := apiBaseFor(acc)
	if base == "" {
		return fmt.Errorf("no API for provider %q", acc.Provider)
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	authorize(req, acc, token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Scarp-IDE")
	resp, err := (&http.Client{Timeout: apiTimeout}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &apiError{Status: resp.StatusCode, Body: string(body)}
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}
