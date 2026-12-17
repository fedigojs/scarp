// Package openwith takes files the system asks Scarp to open (a double click in Finder, "Open
// With", a file dropped on the Dock icon, `scarp file.json`) and hands them to the UI.
//
// On a cold start macOS delivers the file before the UI has loaded, so nobody is listening to
// events yet: those files wait in a queue the UI takes once it is ready. After that every file
// goes out as an event right away.
package openwith

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// EventOpenFiles carries files to open ([]string) once the UI is ready.
const EventOpenFiles = "app:open-files"

// Service is exposed to the frontend as OpenWithService.
type Service struct {
	mu      sync.Mutex
	ready   bool
	pending []string
	emit    func(paths []string)
	// focus brings the main window forward when a file arrives while Scarp runs.
	focus func()
}

// NewService creates the queue.
func NewService() *Service {
	return &Service{}
}

// SetHooks wires the event emitter and what brings the main window forward (main.go; not
// exposed to the UI).
func SetHooks(s *Service, emit func(paths []string), focus func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emit, s.focus = emit, focus
}

// Push hands files over: to the UI if it is ready, else into the queue (main.go; not exposed to
// the UI).
func Push(s *Service, paths ...string) {
	clean := make([]string, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		clean = append(clean, p)
	}
	if len(clean) == 0 {
		return
	}
	s.mu.Lock()
	if !s.ready || s.emit == nil {
		for _, p := range clean {
			s.pending = appendNew(s.pending, p)
		}
		s.mu.Unlock()
		return
	}
	// Emitted under the lock: a file pushed while TakePending runs is either in its result or
	// emitted after it, never lost between the two.
	s.emit(clean)
	focus := s.focus
	s.mu.Unlock()
	if focus != nil {
		focus()
	}
}

// TakePending returns the files that arrived before the UI was ready and marks it ready: later
// files come as EventOpenFiles. The UI subscribes to the event first, then calls this.
func (s *Service) TakePending() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready = true
	out := s.pending
	s.pending = nil
	if out == nil {
		out = []string{}
	}
	return out
}

func appendNew(list []string, p string) []string {
	for _, q := range list {
		if q == p {
			return list
		}
	}
	return append(list, p)
}

// Emitter sends files to the UI as EventOpenFiles.
func Emitter() func(paths []string) {
	return func(paths []string) {
		if app := application.Get(); app != nil {
			app.Event.Emit(EventOpenFiles, paths)
		}
	}
}

// LaunchPaths picks the files and folders out of another launch's command line (argv with the
// program first), as Windows hands them over when Scarp already runs. Relative paths belong to
// that launch's working folder, not to the running Scarp's.
func LaunchPaths(args []string, workDir string) []string {
	var out []string
	for i, a := range args {
		if i == 0 || a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if !filepath.IsAbs(a) && workDir != "" {
			a = filepath.Join(workDir, a)
		}
		out = append(out, a)
	}
	return out
}
