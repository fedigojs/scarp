package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Each open project keeps its own tool panels (which tool the bottom panel shows, whether it is
// open...). The frontend owns the format; panels.json keeps it per project root so a restart
// shows every project as it was left.

const (
	// maxProjectPanels bounds panels.json: the projects used longest ago are dropped first.
	maxProjectPanels = 200
	// maxPanelBytes refuses anything that is clearly not a panel state.
	maxPanelBytes = 16 << 10
)

type projectPanelEntry struct {
	Panel   json.RawMessage `json:"panel"`
	Updated int64           `json:"updated"` // unix milliseconds
}

func (s *Service) panelsPath() string {
	if s.statePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.statePath), "panels.json")
}

func (s *Service) readPanelsLocked() map[string]projectPanelEntry {
	res := make(map[string]projectPanelEntry)
	p := s.panelsPath()
	if p == "" {
		return res
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return res
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return make(map[string]projectPanelEntry)
	}
	return res
}

// GetProjectPanels returns the saved panel state of every project, by project root.
func (s *Service) GetProjectPanels() (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string)
	for root, e := range s.readPanelsLocked() {
		if root != "" && len(e.Panel) > 0 && json.Valid(e.Panel) {
			out[root] = string(e.Panel)
		}
	}
	return out, nil
}

// SaveProjectPanel stores the panel state (JSON) of the project at root. The root is kept as the
// frontend names the project, so remote projects (ssh://host/path) keep their key.
func (s *Service) SaveProjectPanel(root string, panel string) error {
	if root == "" || len(panel) > maxPanelBytes || !json.Valid([]byte(panel)) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.panelsPath()
	if p == "" {
		return nil
	}
	all := s.readPanelsLocked()
	updated := time.Now().UnixMilli()
	for _, e := range all {
		if e.Updated >= updated {
			updated = e.Updated + 1 // keep the order of saves made within one millisecond
		}
	}
	all[root] = projectPanelEntry{Panel: json.RawMessage(panel), Updated: updated}
	pruneProjectPanels(all, maxProjectPanels)
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	// Write and rename: a crash mid-write must not lose every project's panels.
	tmp, err := os.CreateTemp(filepath.Dir(p), "panels-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// pruneProjectPanels drops the entries saved longest ago until at most max remain.
func pruneProjectPanels(all map[string]projectPanelEntry, max int) {
	if len(all) <= max {
		return
	}
	roots := make([]string, 0, len(all))
	for r := range all {
		roots = append(roots, r)
	}
	sort.Slice(roots, func(i, j int) bool { return all[roots[i]].Updated < all[roots[j]].Updated })
	for _, r := range roots[:len(roots)-max] {
		delete(all, r)
	}
}
