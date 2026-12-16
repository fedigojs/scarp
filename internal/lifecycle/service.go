// Package lifecycle guards quitting Scarp while terminals still run something or editor tabs
// hold unsaved changes: the quit is held back and the UI is asked to confirm (it saves what it
// can, lists what is left and what is running) before anything is lost.
package lifecycle

import (
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/terminal"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// EventConfirmQuit asks the frontend to confirm quitting while processes are running.
const EventConfirmQuit = "app:confirm-quit"

// Service is exposed to the frontend as LifecycleService.
type Service struct {
	term      *terminal.Service
	confirmed atomic.Bool
	quit      func()
	emit      func()
	// cancelled runs when the user cancels the quit (an update's restart is dropped then).
	cancelled func()
	// focusMain brings the main window forward: the quit dialog shows there.
	focusMain func()
	// unsaved is the number of editor tabs with unsaved changes, reported by the UI.
	unsaved atomic.Int32

	// busy tells whether a terminal runs something; it lists processes, which can take a while.
	busy func() bool

	mu        sync.Mutex
	lastAsked time.Time
}

// NewService creates the quit guard.
func NewService(term *terminal.Service) *Service {
	return &Service{term: term, busy: func() bool { return len(term.BusySessions()) > 0 }}
}

// SetHooks wires the app's Quit and the event emitter (main.go; not exposed to the UI).
func SetHooks(s *Service, quit func(), emit func()) {
	s.quit, s.emit = quit, emit
}

// SetFocusMain wires what brings the main window forward (main.go; not exposed to the UI). The
// quit can be asked for from a tool window (Cmd+Q there) while the main window is on another
// desktop: without it the confirmation is never seen and the quit looks ignored.
func SetFocusMain(s *Service, focus func()) {
	s.focusMain = focus
}

// SetOnCancel wires what happens when the user cancels a quit (main.go; not exposed to the UI).
func SetOnCancel(s *Service, cancelled func()) {
	s.cancelled = cancelled
}

// AllowQuit reports whether the app may quit/close now. When something is still running it
// asks the UI to confirm instead and returns false. Not meant to be called from the UI.
func AllowQuit(s *Service) bool {
	// The time of the request, taken before the process listing: a slow listing must not stretch
	// two back-to-back requests past the debounce below.
	at := time.Now()
	if s.confirmed.Load() || (s.unsaved.Load() == 0 && !s.busy()) {
		return true
	}
	s.mu.Lock()
	// The window close and the app terminate request can arrive back to back: ask once.
	ask := at.Sub(s.lastAsked) > time.Second
	if ask {
		s.lastAsked = time.Now()
	}
	s.mu.Unlock()
	if ask && s.focusMain != nil {
		s.focusMain()
	}
	if ask && s.emit != nil {
		s.emit()
	}
	return false
}

// SetUnsavedFiles tells the quit guard how many editor tabs have unsaved changes. While any
// do, quitting (Cmd+Q, closing the window) is held and the UI asks first.
func (s *Service) SetUnsavedFiles(n int) {
	if n < 0 {
		n = 0
	}
	s.unsaved.Store(int32(min(n, 1<<20)))
}

// ConfirmQuit stops every terminal process and quits (called after the user confirmed).
func (s *Service) ConfirmQuit() {
	s.confirmed.Store(true)
	s.term.CloseAll()
	if s.quit != nil {
		go s.quit()
	}
}

// CancelQuit tells that the user chose not to quit after being asked.
func (s *Service) CancelQuit() {
	if s.cancelled != nil {
		s.cancelled()
	}
}

// RequestQuit is the "Quit" action from the UI: it quits right away when nothing is running,
// otherwise it triggers the confirmation.
func (s *Service) RequestQuit() {
	if AllowQuit(s) && s.quit != nil {
		go s.quit()
	}
}

// Emitter returns an emit function bound to the running app.
func Emitter() func() {
	return func() {
		if app := application.Get(); app != nil {
			app.Event.Emit(EventConfirmQuit, nil)
		}
	}
}
