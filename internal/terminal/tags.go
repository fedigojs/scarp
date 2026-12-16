package terminal

import "sort"

// SessionTag says which project a session belongs to. Terminals can be shown in the main
// window or in a separate tool window, so the project of each session is kept here, where
// closing a project or quitting can find every session wherever it is shown.
type SessionTag struct {
	ID         string `json:"id"`
	ProjectKey string `json:"projectKey"`
	Label      string `json:"label"`
}

// Tag records the project of a running session. Tags go away with the session.
func (s *Service) Tag(sessionID, projectKey, label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[sessionID]; !ok {
		return
	}
	if s.tags == nil {
		s.tags = map[string]SessionTag{}
	}
	s.tags[sessionID] = SessionTag{ID: sessionID, ProjectKey: projectKey, Label: label}
}

// TaggedSessions lists the running sessions of a project ("" = of every project).
func (s *Service) TaggedSessions(projectKey string) []SessionTag {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []SessionTag{}
	for id, t := range s.tags {
		if _, ok := s.sessions[id]; !ok {
			continue
		}
		if projectKey == "" || t.ProjectKey == projectKey {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
