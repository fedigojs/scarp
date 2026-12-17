// Package ci shows a repository's CI pipelines inside Scarp: the pipelines, their workflows
// and steps, and the log of a step, streamed while it runs. It speaks to Woodpecker CI.
//
// The user adds a Woodpecker server with a personal access token in Settings. The token lives
// in the OS keychain, is sent only to the server it was saved for and never reaches the
// frontend. Which server builds a project is found by asking each saved server for the
// project's origin repository.
package ci

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"

	"scarp/internal/fsutil"
	"scarp/internal/keyringerr"
)

const keyringService = "Scarp CI Servers"

// Server is a saved Woodpecker server. It never carries the token.
type Server struct {
	URL      string `json:"url"`   // https://ci.example.org
	Login    string `json:"login"` // the token's user, as the server reported it
	HasToken bool   `json:"hasToken"`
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

type serverStore struct {
	mu      sync.Mutex
	path    string
	servers []Server
	secrets secrets
	tokens  map[string]string // keychain reads cached: each read may prompt on an ad-hoc build
}

func newServerStore(path string, sec secrets) *serverStore {
	s := &serverStore{path: path, secrets: sec, tokens: map[string]string{}}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			var f struct {
				Servers []Server `json:"servers"`
			}
			if json.Unmarshal(data, &f) == nil {
				s.servers = f.Servers
			}
		}
	}
	return s
}

func (s *serverStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(struct {
		Servers []Server `json:"servers"`
	}{s.servers}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.path, data, 0o600)
}

func (s *serverStore) list() []Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]Server(nil), s.servers...)
	sort.Slice(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	return out
}

func (s *serverStore) upsert(srv Server, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.secrets.Set(srv.URL, token); err != nil {
		return keyringerr.Wrap(err)
	}
	s.tokens[srv.URL] = token
	srv.HasToken = true
	for i := range s.servers {
		if s.servers[i].URL == srv.URL {
			s.servers[i] = srv
			return s.saveLocked()
		}
	}
	s.servers = append(s.servers, srv)
	return s.saveLocked()
}

func (s *serverStore) remove(serverURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.secrets.Delete(serverURL); err != nil {
		return err
	}
	delete(s.tokens, serverURL)
	kept := s.servers[:0]
	for _, srv := range s.servers {
		if srv.URL != serverURL {
			kept = append(kept, srv)
		}
	}
	s.servers = kept
	return s.saveLocked()
}

func (s *serverStore) token(serverURL string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.tokens[serverURL]; ok {
		return t
	}
	t, err := s.secrets.Get(serverURL)
	if err != nil {
		return ""
	}
	s.tokens[serverURL] = t
	return t
}

// normalizeServerURL turns what the user typed (a server address, or any page of its web UI)
// into scheme://host[:port]. Plain http is allowed only for this machine: a token must not
// travel unencrypted over a network.
func normalizeServerURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("enter the server address, e.g. https://ci.example.org")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", errors.New("not a server address: " + raw)
	}
	if u.User != nil {
		return "", errors.New("the address must not contain a user name or password")
	}
	switch u.Scheme {
	case "https":
	case "http":
		h := u.Hostname()
		if h != "localhost" && h != "127.0.0.1" && h != "::1" {
			return "", errors.New("use https: the token would be sent unencrypted over http")
		}
	default:
		return "", errors.New("the address must start with https://")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}
