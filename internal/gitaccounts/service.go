package gitaccounts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Service is the Wails-facing API for Git accounts. It is also used directly by internal/git to
// authenticate network commands.
type Service struct {
	st *store
}

var (
	sharedOnce sync.Once
	shared     *Service
)

// Shared returns the process-wide accounts service (also registered as a Wails service).
func Shared() *Service {
	sharedOnce.Do(func() {
		dir, err := os.UserConfigDir()
		if err != nil || dir == "" {
			dir = os.TempDir()
		}
		shared = &Service{st: newStore(filepath.Join(dir, "scarp", "git-accounts.json"), osKeyring{})}
	})
	return shared
}

// AccountInput is what the Settings form sends. An empty Token on an existing account keeps the
// stored one.
type AccountInput struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	Host     string `json:"host"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Token    string `json:"token"`
}

// CheckResult is the outcome of "Check access".
type CheckResult struct {
	TokenOK    bool     `json:"tokenOk"`
	Login      string   `json:"login"`
	Scopes     []string `json:"scopes"`
	Expires    string   `json:"expires"`
	TokenError string   `json:"tokenError"`

	Repo       string `json:"repo"`       // owner/repo of the checked remote
	RemoteName string `json:"remoteName"` // e.g. origin
	RepoAccess string `json:"repoAccess"` // admin, push, read or ""
	RepoError  string `json:"repoError"`

	RemoteChecked bool   `json:"remoteChecked"` // git ls-remote was run
	RemoteOK      bool   `json:"remoteOk"`
	RemoteError   string `json:"remoteError"`

	Notes []string `json:"notes"`
}

// ProjectAccount describes which account a project uses.
type ProjectAccount struct {
	IsRepo  bool     `json:"isRepo"`
	Root    string   `json:"root"`
	Binding string   `json:"binding"` // account id, "system" or "" (not chosen yet)
	Account *Account `json:"account"`
}

// NetworkPlan tells the UI, before a push/pull/fetch, whether it must ask for an account.
type NetworkPlan struct {
	NeedsChoice bool      `json:"needsChoice"`
	Candidates  []Account `json:"candidates"`
	RemoteHost  string    `json:"remoteHost"`
	// AutoBound is set when exactly one account matched the remote and was bound right away.
	AutoBound *Account `json:"autoBound"`
}

var validProviders = map[string]bool{
	ProviderGitHub: true, ProviderGitLab: true, ProviderBitbucket: true, ProviderGitea: true, ProviderOther: true,
}

// cleanHost turns "https://Git.Example.com/foo" into "git.example.com".
func cleanHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if i := strings.Index(h, "://"); i >= 0 {
		h = h[i+3:]
	}
	if i := strings.IndexAny(h, "/?#"); i >= 0 {
		h = h[:i]
	}
	if i := strings.LastIndex(h, "@"); i >= 0 {
		h = h[i+1:]
	}
	return strings.TrimSuffix(h, ".")
}

// ListAccounts returns all saved accounts (without tokens).
func (s *Service) ListAccounts() []Account {
	return s.st.list()
}

// DefaultHost returns the usual host for a provider, for the Settings form.
func (s *Service) DefaultHost(provider string) string {
	return DefaultHost(provider)
}

// SaveAccount creates or updates an account. A new token is verified with the provider first;
// empty name/email are filled from the provider profile when it reports them.
func (s *Service) SaveAccount(in AccountInput) (Account, error) {
	acc := Account{
		ID:       strings.TrimSpace(in.ID),
		Label:    strings.TrimSpace(in.Label),
		Provider: strings.TrimSpace(in.Provider),
		Host:     cleanHost(in.Host),
		Username: strings.TrimSpace(in.Username),
		Name:     strings.TrimSpace(in.Name),
		Email:    strings.TrimSpace(in.Email),
	}
	token := strings.TrimSpace(in.Token)
	if !validProviders[acc.Provider] {
		return Account{}, errors.New("unknown provider")
	}
	if acc.Host == "" {
		acc.Host = DefaultHost(acc.Provider)
	}
	if acc.Host == "" {
		return Account{}, errors.New("enter the Git server host, e.g. git.example.com")
	}
	if strings.ContainsAny(token, " \t\r\n") {
		return Account{}, errors.New("the token must not contain whitespace")
	}
	if strings.ContainsAny(acc.Email, " \t\r\n<>") || (acc.Email != "" && !strings.Contains(acc.Email, "@")) {
		return Account{}, errors.New("the e-mail address does not look valid")
	}
	if strings.ContainsAny(acc.Name, "\r\n<>") {
		return Account{}, errors.New("the author name must not contain line breaks or < >")
	}
	if acc.Provider == ProviderBitbucket && token != "" && acc.Email == "" {
		return Account{}, errors.New("enter your Atlassian e-mail: Bitbucket API tokens sign in with it")
	}
	if acc.ID != "" {
		prev, ok := s.st.get(acc.ID)
		if !ok {
			return Account{}, errors.New("account not found")
		}
		if token == "" {
			acc.Login = prev.Login
		}
	}
	if token != "" && acc.Provider != ProviderOther {
		ctx, cancel := context.WithTimeout(context.Background(), 2*apiTimeout)
		defer cancel()
		id, err := verifyToken(ctx, acc, token)
		if err != nil {
			return Account{}, errors.New("token check failed: " + err.Error())
		}
		acc.Login = id.Login
		if acc.Name == "" {
			acc.Name = id.Name
		}
		if acc.Email == "" {
			acc.Email = id.Email
		}
	}
	if acc.Name == "" {
		acc.Name = acc.Login
	}
	if acc.Label == "" {
		acc.Label = acc.Login
		if acc.Label == "" {
			acc.Label = acc.Email
		}
		if acc.Label == "" {
			acc.Label = acc.Host
		}
	}
	saved, err := s.st.upsert(acc, token)
	if err != nil {
		return Account{}, err
	}
	// Keep the identity of already bound repositories in sync with the edited account.
	for _, root := range s.st.projectsBoundTo(saved.ID) {
		_ = applyIdentity(root, saved)
	}
	return saved, nil
}

// RemoveAccount deletes an account, its keychain entry and its project bindings.
func (s *Service) RemoveAccount(id string) error {
	return s.st.remove(id)
}

// GetProjectAccount reports which account the repository containing root uses.
func (s *Service) GetProjectAccount(root string) ProjectAccount {
	top := repoTopLevel(root)
	if top == "" {
		return ProjectAccount{}
	}
	pa := ProjectAccount{IsRepo: true, Root: top, Binding: s.st.binding(top)}
	if pa.Binding != "" && pa.Binding != SystemBinding {
		if acc, ok := s.st.get(pa.Binding); ok {
			pa.Account = &acc
		} else {
			pa.Binding = ""
		}
	}
	return pa
}

// SetProjectAccount binds the repository containing root to an account id, to "system" (plain
// git, never ask) or to "" (ask again on the next push). Binding an account writes its author
// name/email into the repository's .git/config.
func (s *Service) SetProjectAccount(root, binding string) error {
	top := repoTopLevel(root)
	if top == "" {
		return errors.New("not a git repository")
	}
	binding = strings.TrimSpace(binding)
	if binding != "" && binding != SystemBinding {
		acc, ok := s.st.get(binding)
		if !ok {
			return errors.New("account not found")
		}
		if err := applyIdentity(top, acc); err != nil {
			return errors.New("could not set the commit author: " + err.Error())
		}
	}
	return s.st.setBinding(top, binding)
}

// PrepareNetwork is called by the UI before an interactive push/pull/fetch. If the project has
// no account yet: one account matching the remote host is bound automatically; otherwise the UI
// must ask (once: the answer is bound to the project). Without any accounts nothing changes.
func (s *Service) PrepareNetwork(root string) NetworkPlan {
	top := repoTopLevel(root)
	if top == "" {
		return NetworkPlan{}
	}
	if b := s.st.binding(top); b == SystemBinding {
		return NetworkPlan{}
	} else if b != "" {
		if _, ok := s.st.get(b); ok {
			return NetworkPlan{}
		}
	}
	accounts := s.st.list()
	if len(accounts) == 0 {
		return NetworkPlan{}
	}
	remotes := repoRemotes(top)
	if len(remotes) == 0 {
		return NetworkPlan{}
	}
	plan := NetworkPlan{RemoteHost: remotes[0].Host}
	hosts := map[string]bool{}
	for _, r := range remotes {
		if r.Host != "" {
			hosts[r.Host] = true
		}
	}
	var matching []Account
	for _, a := range accounts {
		if hosts[a.Host] {
			matching = append(matching, a)
		}
	}
	if len(matching) == 1 {
		if err := s.SetProjectAccount(top, matching[0].ID); err == nil {
			plan.AutoBound = &matching[0]
			return plan
		}
	}
	plan.NeedsChoice = true
	plan.Candidates = matching
	if len(matching) == 0 {
		// e.g. an SSH host alias such as github-work: let the user pick from all accounts.
		plan.Candidates = accounts
	}
	return plan
}

// CheckAccess verifies an account's token and, when root is a repository, its access to the
// repository's remote on the account's host.
func (s *Service) CheckAccess(id, root string) CheckResult {
	var res CheckResult
	acc, ok := s.st.get(id)
	if !ok {
		res.TokenError = "account not found"
		return res
	}
	token := ""
	if acc.HasToken {
		token = s.st.token(acc.ID)
		if token == "" {
			res.TokenError = "the token is missing from the system keychain: edit the account and paste it again"
			return res
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	switch {
	case token == "":
		res.Notes = append(res.Notes, "No token saved: Scarp only sets the commit author; push/pull use your system Git credentials.")
	case acc.Provider == ProviderOther:
		res.Notes = append(res.Notes, "No API for this server: only the repository check below can verify the token.")
	default:
		ident, err := verifyToken(ctx, acc, token)
		if err != nil {
			res.TokenError = err.Error()
		} else {
			res.TokenOK, res.Login, res.Scopes, res.Expires = true, ident.Login, ident.Scopes, ident.Expires
			if w := emailWarning(acc, ident); w != "" {
				res.Notes = append(res.Notes, w)
			}
		}
	}

	top := repoTopLevel(root)
	if top == "" {
		return res
	}
	var remote *remoteInfo
	remotes := repoRemotes(top)
	for i := range remotes {
		if remotes[i].Host == acc.Host {
			remote = &remotes[i]
			break
		}
	}
	if remote == nil {
		if len(remotes) > 0 {
			res.Notes = append(res.Notes, "This project's remote is on "+remotes[0].Host+", the account is for "+acc.Host+".")
		}
		return res
	}
	res.Repo, res.RemoteName = remote.Path, remote.Name
	if token == "" {
		return res
	}
	if res.TokenOK && remote.Path != "" {
		access, err := repoAccess(ctx, acc, token, remote.Path)
		if err != nil {
			res.RepoError = err.Error()
		} else {
			res.RepoAccess = access
		}
	}
	if remote.Scheme != "https" {
		res.Notes = append(res.Notes, "The remote uses "+remote.Scheme+": git authenticates with your SSH key, not with the token. Switch the remote to HTTPS to push with this account's token.")
		return res
	}
	args, env := credentialArgs(acc, token)
	res.RemoteChecked = true
	if _, err := runGit(ctx, top, env, append(args, "ls-remote", "--heads", remote.Name)...); err != nil {
		res.RemoteError = err.Error()
	} else {
		res.RemoteOK = true
	}
	return res
}

func emailWarning(acc Account, ident identity) string {
	if acc.Email == "" || len(ident.Emails) == 0 {
		return ""
	}
	email := strings.ToLower(acc.Email)
	if strings.HasSuffix(email, "@users.noreply.github.com") {
		return ""
	}
	for _, e := range ident.Emails {
		if strings.ToLower(e) == email {
			return ""
		}
	}
	return "The commit e-mail " + acc.Email + " is not a verified address of this account: commits will not be linked to the profile."
}

// CredentialsFor returns git global options and environment that authenticate network commands
// in the repository at root with its bound account. It is a package function on purpose: Wails
// binds every exported method of Service, and secrets must never reach the frontend.
func CredentialsFor(root string) (args []string, env []string) {
	return Shared().credentialsFor(root)
}

func (s *Service) credentialsFor(root string) (args []string, env []string) {
	if s == nil || !s.st.hasBindings() {
		return nil, nil
	}
	top := repoTopLevel(root)
	if top == "" {
		return nil, nil
	}
	id := s.st.binding(top)
	if id == "" || id == SystemBinding {
		return nil, nil
	}
	acc, ok := s.st.get(id)
	if !ok || !acc.HasToken {
		return nil, nil
	}
	return credentialArgs(acc, s.st.token(id))
}

// TokenForHost returns the token of the first account on host that has one ("" if none).
// Used by GitHub API features when there is no other token. Not a method: see CredentialsFor.
func TokenForHost(host string) string {
	return Shared().tokenForHost(host)
}

func (s *Service) tokenForHost(host string) string {
	if s == nil {
		return ""
	}
	for _, a := range s.st.list() {
		if a.Host == host && a.HasToken {
			if tok := s.st.token(a.ID); tok != "" {
				return tok
			}
		}
	}
	return ""
}
