// Package gitaccounts manages the Git accounts a user adds in Settings: hosting provider, access
// token and commit identity (name/email). Accounts are global; each project can be bound to one
// of them. A bound project commits as the account's identity (written to the repo's
// .git/config) and its push/pull/fetch over HTTPS authenticate with the account's token.
//
// Tokens live in the OS keychain (macOS Keychain, Secret Service, Windows Credential Manager),
// never in Scarp's JSON files, never on the frontend and never in git's argv or URLs.
package gitaccounts

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zalando/go-keyring"

	"scarp/internal/fsutil"
	"scarp/internal/keyringerr"
)

// Providers Scarp knows how to verify through their API. "other" accounts are only checked
// with `git ls-remote`.
const (
	ProviderGitHub    = "github"
	ProviderGitLab    = "gitlab"
	ProviderBitbucket = "bitbucket"
	ProviderGitea     = "gitea"
	ProviderOther     = "other"
)

// SystemBinding pins a project to plain system git (ssh-agent, the user's credential helper),
// so Scarp never asks for an account there.
const SystemBinding = "system"

const keyringService = "Scarp Git Accounts"

// Account is a saved Git account. It never carries the token.
type Account struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	Host     string `json:"host"`
	// Username is what git sends as the HTTPS user name alongside the token.
	Username string `json:"username"`
	// Login is the account name reported by the provider when the token was verified.
	Login     string `json:"login"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	HasToken  bool   `json:"hasToken"`
	CreatedAt int64  `json:"createdAt"`
}

type fileFormat struct {
	Accounts []Account         `json:"accounts"`
	Projects map[string]string `json:"projects"`
}

// secrets abstracts the keychain so tests can run without one.
type secrets interface {
	Get(id string) (string, error)
	Set(id, token string) error
	Delete(id string) error
}

type osKeyring struct{}

func (osKeyring) Get(id string) (string, error) { return keyring.Get(keyringService, id) }
func (osKeyring) Set(id, token string) error    { return keyring.Set(keyringService, id, token) }
func (osKeyring) Delete(id string) error {
	if err := keyring.Delete(keyringService, id); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

type store struct {
	mu       sync.RWMutex
	path     string
	accounts []Account
	projects map[string]string // normalized project root -> account id or SystemBinding
	secrets  secrets
	// tokens caches keychain reads: an ad-hoc signed build would otherwise trigger a Keychain
	// prompt on every fetch.
	tokens map[string]string
}

func newStore(path string, sec secrets) *store {
	s := &store{path: path, projects: map[string]string{}, secrets: sec, tokens: map[string]string{}}
	s.load()
	return s
}

func (s *store) load() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var f fileFormat
	if json.Unmarshal(data, &f) != nil {
		return
	}
	s.accounts = f.Accounts
	for root, id := range f.Projects {
		if k := normalizeRoot(root); k != "" && id != "" {
			s.projects[k] = id
		}
	}
}

func (s *store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(fileFormat{Accounts: s.accounts, Projects: s.projects}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.path, data, 0o600)
}

func (s *store) list() []Account {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := append([]Account(nil), s.accounts...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out
}

func (s *store) get(id string) (Account, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, a := range s.accounts {
		if a.ID == id {
			return a, true
		}
	}
	return Account{}, false
}

// upsert saves acc. token=="" keeps the stored token.
func (s *store) upsert(acc Account, token string) (Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if acc.ID == "" {
		acc.ID = newID()
		acc.CreatedAt = time.Now().Unix()
	}
	if token != "" {
		if err := s.secrets.Set(acc.ID, token); err != nil {
			return Account{}, errors.New("could not save the token in the system keychain: " + keyringerr.Wrap(err).Error())
		}
		s.tokens[acc.ID] = token
		acc.HasToken = true
	}
	replaced := false
	for i := range s.accounts {
		if s.accounts[i].ID == acc.ID {
			if token == "" {
				acc.HasToken = s.accounts[i].HasToken
			}
			acc.CreatedAt = s.accounts[i].CreatedAt
			s.accounts[i] = acc
			replaced = true
		}
	}
	if !replaced {
		s.accounts = append(s.accounts, acc)
	}
	return acc, s.saveLocked()
}

func (s *store) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.accounts[:0]
	for _, a := range s.accounts {
		if a.ID != id {
			kept = append(kept, a)
		}
	}
	s.accounts = kept
	for root, bound := range s.projects {
		if bound == id {
			delete(s.projects, root)
		}
	}
	delete(s.tokens, id)
	if err := s.secrets.Delete(id); err != nil {
		return err
	}
	return s.saveLocked()
}

func (s *store) token(id string) string {
	s.mu.RLock()
	tok, ok := s.tokens[id]
	s.mu.RUnlock()
	if ok {
		return tok
	}
	tok, err := s.secrets.Get(id)
	if err != nil {
		return ""
	}
	s.mu.Lock()
	s.tokens[id] = tok
	s.mu.Unlock()
	return tok
}

func (s *store) hasBindings() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.projects) > 0
}

func (s *store) binding(root string) string {
	key := normalizeRoot(root)
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.projects[key]
}

func (s *store) setBinding(root, id string) error {
	key := normalizeRoot(root)
	if key == "" {
		return errors.New("project root is empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" {
		delete(s.projects, key)
	} else {
		s.projects[key] = id
	}
	return s.saveLocked()
}

func (s *store) projectsBoundTo(id string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []string
	for root, bound := range s.projects {
		if bound == id {
			out = append(out, root)
		}
	}
	sort.Strings(out)
	return out
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func normalizeRoot(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return ""
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return filepath.Clean(abs)
}
