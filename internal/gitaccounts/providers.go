package gitaccounts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const apiTimeout = 15 * time.Second

// DefaultHost returns the usual host of a provider ("" when there is none).
func DefaultHost(provider string) string {
	switch provider {
	case ProviderGitHub:
		return "github.com"
	case ProviderGitLab:
		return "gitlab.com"
	case ProviderBitbucket:
		return "bitbucket.org"
	}
	return ""
}

// apiBaseFor is a variable so tests can point it at httptest.
var apiBaseFor = defaultAPIBase

func defaultAPIBase(acc Account) string {
	switch acc.Provider {
	case ProviderGitHub:
		if acc.Host == "github.com" {
			return "https://api.github.com"
		}
		return "https://" + acc.Host + "/api/v3"
	case ProviderGitLab:
		return "https://" + acc.Host + "/api/v4"
	case ProviderBitbucket:
		return "https://api.bitbucket.org/2.0"
	case ProviderGitea:
		return "https://" + acc.Host + "/api/v1"
	}
	return ""
}

// identity is what the provider reports for a token.
type identity struct {
	Login   string
	Name    string
	Email   string
	Scopes  []string
	Expires string
	// Emails are the account's verified e-mail addresses, when the token may read them.
	Emails []string
}

type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "the token was rejected (401): it is wrong, expired or revoked"
	case http.StatusForbidden:
		return "access denied (403): the token lacks a required permission"
	case http.StatusNotFound:
		return "not found (404): the token cannot see this resource"
	}
	return fmt.Sprintf("API error %d", e.Status)
}

func authorize(req *http.Request, acc Account, token string) {
	switch acc.Provider {
	case ProviderGitLab:
		req.Header.Set("PRIVATE-TOKEN", token)
	case ProviderBitbucket:
		user := acc.Email
		if user == "" {
			user = acc.Username
		}
		req.SetBasicAuth(user, token)
	case ProviderGitea:
		req.Header.Set("Authorization", "token "+token)
	default:
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/vnd.github+json")
	}
}

func apiGet(ctx context.Context, acc Account, token, path string, out any) (http.Header, error) {
	base := apiBaseFor(acc)
	if base == "" {
		return nil, fmt.Errorf("no API for provider %q", acc.Provider)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path, nil)
	if err != nil {
		return nil, err
	}
	authorize(req, acc, token)
	req.Header.Set("User-Agent", "Scarp-IDE")
	resp, err := (&http.Client{Timeout: apiTimeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.Header, &apiError{Status: resp.StatusCode, Body: string(body)}
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return resp.Header, err
		}
	}
	return resp.Header, nil
}

func splitScopes(h string) []string {
	var out []string
	for _, s := range strings.Split(h, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// verifyToken asks the provider who the token belongs to.
func verifyToken(ctx context.Context, acc Account, token string) (identity, error) {
	var id identity
	switch acc.Provider {
	case ProviderGitHub:
		var u struct {
			Login string `json:"login"`
			Name  string `json:"name"`
			Email string `json:"email"`
		}
		h, err := apiGet(ctx, acc, token, "/user", &u)
		if err != nil {
			return id, err
		}
		id = identity{Login: u.Login, Name: u.Name, Email: u.Email}
		id.Scopes = splitScopes(h.Get("X-OAuth-Scopes"))
		id.Expires = h.Get("GitHub-Authentication-Token-Expiration")
		var emails []struct {
			Email    string `json:"email"`
			Verified bool   `json:"verified"`
		}
		if _, err := apiGet(ctx, acc, token, "/user/emails", &emails); err == nil {
			for _, e := range emails {
				if e.Verified {
					id.Emails = append(id.Emails, e.Email)
				}
			}
		}
	case ProviderGitLab:
		var u struct {
			Username    string `json:"username"`
			Name        string `json:"name"`
			Email       string `json:"email"`
			PublicEmail string `json:"public_email"`
		}
		if _, err := apiGet(ctx, acc, token, "/user", &u); err != nil {
			return id, err
		}
		id = identity{Login: u.Username, Name: u.Name, Email: u.Email}
		if id.Email == "" {
			id.Email = u.PublicEmail
		}
		var self struct {
			Scopes    []string `json:"scopes"`
			ExpiresAt string   `json:"expires_at"`
		}
		if _, err := apiGet(ctx, acc, token, "/personal_access_tokens/self", &self); err == nil {
			id.Scopes, id.Expires = self.Scopes, self.ExpiresAt
		}
	case ProviderBitbucket:
		var u struct {
			Username    string `json:"username"`
			DisplayName string `json:"display_name"`
		}
		if _, err := apiGet(ctx, acc, token, "/user", &u); err != nil {
			return id, err
		}
		id = identity{Login: u.Username, Name: u.DisplayName}
	case ProviderGitea:
		var u struct {
			Login    string `json:"login"`
			FullName string `json:"full_name"`
			Email    string `json:"email"`
		}
		if _, err := apiGet(ctx, acc, token, "/user", &u); err != nil {
			return id, err
		}
		id = identity{Login: u.Login, Name: u.FullName, Email: u.Email}
	}
	return id, nil
}

// repoAccess reports the token's access to owner/repo: "admin", "push", "read" or "" when the
// provider cannot tell. An error means the API call itself failed.
func repoAccess(ctx context.Context, acc Account, token, path string) (string, error) {
	switch acc.Provider {
	case ProviderGitHub, ProviderGitea:
		var r struct {
			Permissions struct {
				Admin bool `json:"admin"`
				Push  bool `json:"push"`
				Pull  bool `json:"pull"`
			} `json:"permissions"`
		}
		if _, err := apiGet(ctx, acc, token, "/repos/"+path, &r); err != nil {
			return "", err
		}
		switch {
		case r.Permissions.Admin:
			return "admin", nil
		case r.Permissions.Push:
			return "push", nil
		case r.Permissions.Pull:
			return "read", nil
		}
		return "read", nil
	case ProviderGitLab:
		var p struct {
			Permissions struct {
				Project *struct {
					AccessLevel int `json:"access_level"`
				} `json:"project_access"`
				Group *struct {
					AccessLevel int `json:"access_level"`
				} `json:"group_access"`
			} `json:"permissions"`
		}
		if _, err := apiGet(ctx, acc, token, "/projects/"+url.PathEscape(path), &p); err != nil {
			return "", err
		}
		level := 0
		if p.Permissions.Project != nil {
			level = p.Permissions.Project.AccessLevel
		}
		if p.Permissions.Group != nil && p.Permissions.Group.AccessLevel > level {
			level = p.Permissions.Group.AccessLevel
		}
		switch {
		case level >= 40:
			return "admin", nil
		case level >= 30:
			return "push", nil
		}
		return "read", nil
	}
	return "", nil
}
