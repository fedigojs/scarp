package remote

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"scarp/internal/fsutil"
)

const maxRecentRemoteFoldersPerHost = 10

// SavedRemoteProject remembers an open SSH project tab across Scarp restarts.
type SavedRemoteProject struct {
	Host string `json:"host"`
	Root string `json:"root"`
	Name string `json:"name"`
}

// RemoteState persists remembered remote folders, per-host helper choices and open remote project tabs.
type RemoteState struct {
	RecentByHost       map[string][]string  `json:"recentByHost"`
	OpenProjects       []SavedRemoteProject `json:"openProjects"`
	HelperPolicyByHost map[string]string    `json:"helperPolicyByHost"` // "ask" | "auto" | "never"
	// AuthByHost holds hosts that sign in with a password (no entry = key). Passwords
	// themselves live in the OS keychain.
	AuthByHost map[string]HostAuthConfig `json:"authByHost,omitempty"`
}

func (s *Service) remoteStatePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "scarp", "remote-projects.json")
}

func (s *Service) loadRemoteStateLocked() *RemoteState {
	st := &RemoteState{
		RecentByHost:       make(map[string][]string),
		OpenProjects:       []SavedRemoteProject{},
		HelperPolicyByHost: make(map[string]string),
		AuthByHost:         make(map[string]HostAuthConfig),
	}
	data, err := os.ReadFile(s.remoteStatePath())
	if err != nil {
		return st
	}
	if err := json.Unmarshal(data, st); err != nil {
		return &RemoteState{
			RecentByHost:       make(map[string][]string),
			OpenProjects:       []SavedRemoteProject{},
			HelperPolicyByHost: make(map[string]string),
			AuthByHost:         make(map[string]HostAuthConfig),
		}
	}
	if st.RecentByHost == nil {
		st.RecentByHost = make(map[string][]string)
	}
	if st.OpenProjects == nil {
		st.OpenProjects = []SavedRemoteProject{}
	}
	if st.HelperPolicyByHost == nil {
		st.HelperPolicyByHost = make(map[string]string)
	}
	if st.AuthByHost == nil {
		st.AuthByHost = make(map[string]HostAuthConfig)
	}
	return st
}

func (s *Service) saveRemoteStateLocked(st *RemoteState) error {
	p := s.remoteStatePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(p, raw, 0o600)
}

// GetRemoteState loads remembered remote project folders and saved open remote tabs.
func (s *Service) GetRemoteState() (*RemoteState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadRemoteStateLocked(), nil
}

// RememberRemoteFolder records remotePath as the most-recently-used folder for SSH alias.
func (s *Service) RememberRemoteFolder(alias string, remotePath string) (*RemoteState, error) {
	alias = strings.TrimSpace(alias)
	remotePath = strings.TrimSpace(remotePath)
	if alias == "" || remotePath == "" {
		return s.GetRemoteState()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadRemoteStateLocked()
	prev := st.RecentByHost[alias]
	next := make([]string, 0, len(prev)+1)
	next = append(next, remotePath)
	for _, p := range prev {
		if p != remotePath {
			next = append(next, p)
		}
		if len(next) >= maxRecentRemoteFoldersPerHost {
			break
		}
	}
	st.RecentByHost[alias] = next
	if err := s.saveRemoteStateLocked(st); err != nil {
		return nil, err
	}
	return st, nil
}

// RemoveRememberedRemoteFolder forgets a saved folder from an SSH host's recent list.
func (s *Service) RemoveRememberedRemoteFolder(alias string, remotePath string) (*RemoteState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadRemoteStateLocked()
	prev := st.RecentByHost[alias]
	next := make([]string, 0, len(prev))
	for _, p := range prev {
		if p != remotePath {
			next = append(next, p)
		}
	}
	if len(next) == 0 {
		delete(st.RecentByHost, alias)
	} else {
		st.RecentByHost[alias] = next
	}
	if err := s.saveRemoteStateLocked(st); err != nil {
		return nil, err
	}
	return st, nil
}

// SaveOpenRemoteProjects persists the currently open remote SSH project tabs.
func (s *Service) SaveOpenRemoteProjects(projects []SavedRemoteProject) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.loadRemoteStateLocked()
	if projects == nil {
		projects = []SavedRemoteProject{}
	}
	st.OpenProjects = projects
	return s.saveRemoteStateLocked(st)
}
