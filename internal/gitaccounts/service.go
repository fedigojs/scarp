package gitaccounts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

// NetworkPlan tells the UI, before a commit, push, pull or fetch, whether it must ask which
// account the project uses.
type NetworkPlan struct {
	NeedsChoice bool `json:"needsChoice"`
	// NoAccounts is set when there is no account at all: the UI offers to add one.
	NoAccounts bool      `json:"noAccounts"`
	Candidates []Account `json:"candidates"` // accounts on the remote's host first
	RemoteHost string    `json:"remoteHost"`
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
	pa := ProjectAccount{IsRepo: true, Root: top, Binding: s.bindingFor(top)}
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

// PrepareNetwork is called by the UI before a commit, push, pull or fetch. A project that has
// no account yet must get one first: the user always chooses (the choice is then pinned to the
// project), and when there are no accounts at all the UI asks to add one. Scarp never picks an
// account, or falls back to the system Git credentials, on its own.
func (s *Service) PrepareNetwork(root string) NetworkPlan {
	top := repoTopLevel(root)
	if top == "" {
		return NetworkPlan{}
	}
	if s.bound(top) {
		return NetworkPlan{}
	}
	plan := NetworkPlan{NeedsChoice: true}
	accounts := s.st.list()
	if len(accounts) == 0 {
		plan.NoAccounts = true
		return plan
	}
	remotes := repoRemotes(top)
	hosts := map[string]bool{}
	for _, r := range remotes {
		if r.Host != "" {
			hosts[r.Host] = true
		}
	}
	if len(remotes) > 0 {
		plan.RemoteHost = remotes[0].Host
	}
	var other []Account
	for _, a := range accounts {
		if hosts[a.Host] {
			plan.Candidates = append(plan.Candidates, a)
		} else {
			other = append(other, a)
		}
	}
	plan.Candidates = append(plan.Candidates, other...)
	return plan
}

// bound reports whether the repository at top has a usable binding (an account or "system").
func (s *Service) bound(top string) bool {
	b := s.bindingFor(top)
	if b == SystemBinding {
		return true
	}
	if b == "" {
		return false
	}
	_, ok := s.st.get(b)
	return ok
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

// enforced is switched on by the app (not by tests of other packages): network commands in a
// repository without a chosen account are refused instead of silently using system credentials.
var enforced atomic.Bool

// SetEnforced turns strict sender control on or off.
func SetEnforced(on bool) { enforced.Store(on) }

// ErrNoAccount is returned for network commands in a repository without a chosen account.
var ErrNoAccount = errors.New("no Git account is chosen for this project: choose one in Settings, Git & Version Control, Accounts")

// GitOptions returns the git global options and environment for a command in the repository at
// root. For a project bound to an account: its author is passed explicitly (so the global
// ~/.gitconfig identity is never used) and, for network commands, every credential helper of the
// user's config is switched off and only the account's token is offered to its host. It is a
// package function on purpose: Wails binds every exported method of Service, and secrets must
// never reach the frontend.
func GitOptions(root string, network bool) (args []string, env []string, err error) {
	return Shared().gitOptions(root, network)
}

func (s *Service) gitOptions(root string, network bool) (args []string, env []string, err error) {
	if s == nil {
		return nil, nil, nil
	}
	if !enforced.Load() && !s.st.hasBindings() {
		return nil, nil, nil
	}
	top := cachedTopLevel(root)
	if top == "" {
		return nil, nil, nil // not a repository yet (clone, init)
	}
	id := s.bindingFor(top)
	if id == SystemBinding {
		return nil, nil, nil
	}
	acc, ok := s.st.get(id)
	if !ok {
		if network && enforced.Load() {
			return nil, nil, ErrNoAccount
		}
		return nil, nil, nil
	}
	if acc.Name != "" {
		args = append(args, "-c", "user.name="+acc.Name)
	}
	if acc.Email != "" {
		args = append(args, "-c", "user.email="+acc.Email)
	}
	if !network {
		return args, nil, nil
	}
	token := ""
	if acc.HasToken {
		token = s.st.token(acc.ID)
	}
	credArgs, credEnv := credentialArgs(acc, token)
	return append(args, credArgs...), credEnv, nil
}

// bindingFor is the binding of the work tree at top. A linked worktree (git worktree add) is the
// same repository as its main work tree, so without a binding of its own it uses the main work
// tree's: switching to a worktree must not turn into "no account chosen". A binding chosen for
// the worktree itself wins.
func (s *Service) bindingFor(top string) string {
	if b := s.st.binding(top); b != "" {
		return b
	}
	if main := cachedMainWorktree(top); main != "" && normalizeRoot(main) != normalizeRoot(top) {
		return s.st.binding(main)
	}
	return ""
}

var (
	topMu    sync.Mutex
	topCache = map[string]string{}

	mainMu    sync.Mutex
	mainCache = map[string]string{}
)

// cachedMainWorktree is mainWorktree memoized per work tree (it is asked on every git call).
func cachedMainWorktree(top string) string {
	mainMu.Lock()
	main, ok := mainCache[top]
	mainMu.Unlock()
	if ok {
		return main
	}
	main = mainWorktree(top)
	if main != "" {
		mainMu.Lock()
		mainCache[top] = main
		mainMu.Unlock()
	}
	return main
}

// cachedTopLevel is repoTopLevel memoized per directory (git status polling calls this often).
// Only hits are cached, so a folder that becomes a repository later is picked up.
func cachedTopLevel(dir string) string {
	topMu.Lock()
	top, ok := topCache[dir]
	topMu.Unlock()
	if ok {
		return top
	}
	top = repoTopLevel(dir)
	if top != "" {
		topMu.Lock()
		topCache[dir] = top
		topMu.Unlock()
	}
	return top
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

// ErrAccountHasNoToken is returned by APIToken when the project's account cannot call the API of
// the remote's host (no token stored, or the account belongs to another host).
var ErrAccountHasNoToken = errors.New("the Git account chosen for this project has no token for this host: add one in Settings, Git & Version Control, Accounts")

// APIToken returns the token that API features (pull requests, CI status) must use for the
// repository at root on host. When the project is bound to an account, that account is the only
// identity used, so a pull request or comment is never posted as somebody else: use is true and
// token is the account's token, or err explains why there is none. With the "system" binding, or
// when accounts are not enforced and the project has none, use is false and the caller may fall
// back to other tokens (environment, gh CLI). In an enforced, unbound project it returns
// ErrNoAccount so the UI asks which account to use, as it does before a push.
func APIToken(root, host string) (token string, account string, use bool, err error) {
	return Shared().apiToken(root, host)
}

func (s *Service) apiToken(root, host string) (string, string, bool, error) {
	if s == nil {
		return "", "", false, nil
	}
	top := cachedTopLevel(root)
	if top == "" {
		return "", "", false, nil
	}
	id := s.bindingFor(top)
	if id == SystemBinding {
		return "", "", false, nil
	}
	acc, ok := s.st.get(id)
	if !ok {
		if enforced.Load() {
			return "", "", false, ErrNoAccount
		}
		return "", "", false, nil
	}
	name := firstNonEmptyString(acc.Label, acc.Login, acc.Username)
	if !strings.EqualFold(acc.Host, host) || !acc.HasToken {
		return "", name, true, ErrAccountHasNoToken
	}
	tok := s.st.token(acc.ID)
	if tok == "" {
		return "", name, true, ErrAccountHasNoToken
	}
	return tok, name, true, nil
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// ForgetTopLevels drops the cached repository locations: after git init a folder (or the
// folders under it) belongs to a different repository than before.
func ForgetTopLevels() {
	topMu.Lock()
	clear(topCache)
	topMu.Unlock()
	mainMu.Lock()
	clear(mainCache)
	mainMu.Unlock()
}
