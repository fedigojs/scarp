// Package trust implements Workspace Trust: a project opened in Scarp starts in Restricted Mode
// until the user explicitly trusts it. In Restricted Mode Scarp never executes binaries that ship
// inside the project (node_modules/.bin, .venv/bin, ...) — a cloned repository could otherwise
// run arbitrary code just by being opened, because language servers and formatters start
// automatically. Explicit actions (Run, Test, Debug, Profile) ask the user first.
package trust

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"scarp/internal/fsutil"
)

// Service persists the set of trusted project roots. Trust is inherited: trusting
// ~/dev also trusts every project below it.
type Service struct {
	mu    sync.RWMutex
	path  string
	roots map[string]bool
}

var (
	sharedOnce sync.Once
	shared     atomic.Pointer[Service]
)

// Shared returns the process-wide trust store (also registered as a Wails service).
func Shared() *Service {
	sharedOnce.Do(func() {
		dir, err := os.UserConfigDir()
		if err != nil || dir == "" {
			dir = os.TempDir()
		}
		shared.Store(NewWithPath(filepath.Join(dir, "scarp", "trusted-projects.json")))
	})
	return shared.Load()
}

// UseInMemoryForTests makes Shared() return an empty in-memory store until the test ends, so
// tests of other packages can trust or distrust folders without touching the user's file.
func UseInMemoryForTests(t interface{ Cleanup(func()) }) *Service {
	Shared()
	s := NewWithPath("")
	old := shared.Swap(s)
	t.Cleanup(func() { shared.Store(old) })
	return s
}

// NewWithPath creates a store backed by the given JSON file (an empty path keeps it in memory).
func NewWithPath(path string) *Service {
	s := &Service{path: path, roots: map[string]bool{}}
	s.load()
	return s
}

type fileFormat struct {
	Trusted []string `json:"trusted"`
}

func (s *Service) load() {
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
	for _, r := range f.Trusted {
		if k := normalize(r); k != "" {
			s.roots[k] = true
		}
	}
}

func (s *Service) saveLocked() error {
	if s.path == "" {
		return nil
	}
	f := fileFormat{Trusted: s.listLocked()}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(s.path, data, 0o600)
}

func (s *Service) listLocked() []string {
	out := make([]string, 0, len(s.roots))
	for r := range s.roots {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// normalize turns a root into its canonical key: remote roots (ssh://host/path) are kept as
// written without a trailing slash; local roots are made absolute with symlinks resolved.
func normalize(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return ""
	}
	if strings.Contains(root, "://") {
		return strings.TrimRight(root, "/")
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

func isWithin(child string, parent string) bool {
	if child == parent {
		return true
	}
	sep := "/"
	if !strings.Contains(parent, "://") {
		sep = string(filepath.Separator)
	}
	return strings.HasPrefix(child, strings.TrimRight(parent, sep)+sep)
}

// IsTrusted reports whether root (or one of its parent folders) has been trusted.
func (s *Service) IsTrusted(root string) bool {
	key := normalize(root)
	if key == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for r := range s.roots {
		if isWithin(key, r) {
			return true
		}
	}
	return false
}

// SetTrusted trusts (or stops trusting) a project root.
func (s *Service) SetTrusted(root string, trusted bool) error {
	key := normalize(root)
	if key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if trusted {
		s.roots[key] = true
	} else {
		delete(s.roots, key)
	}
	return s.saveLocked()
}

// ListTrusted returns all trusted roots, sorted.
func (s *Service) ListTrusted() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listLocked()
}
