// Package toolwindow opens bottom tool windows (Terminal for now) in their own native window,
// which can be moved to another monitor. Each window has its own webview, so whatever the tool
// shows must survive the move through Go: the panel's layout is handed over here as JSON
// (SetState / TakeState) and terminal sessions keep running in the terminal service.
package toolwindow

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Events sent to the windows.
const (
	// EventClosed tells the main window that a tool window has closed: take the tool's state
	// back (TakeState) and show the tool in Mode ("" = where it was docked before).
	EventClosed = "toolwindow:closed"
	// EventCloseRequest asks a tool window to hand its state over (SetState) and call DockBack.
	EventCloseRequest = "toolwindow:close-request"
	// EventMainState carries the main window's projects to the tool windows.
	EventMainState = "toolwindow:main-state"
	// EventCommand passes a command from the main window to a tool window (open an SSH
	// terminal, run something).
	EventCommand = "toolwindow:command"
	// EventShowInMain asks the main window to do something only it can (open a file, run an
	// action of a tool that the main window owns).
	EventShowInMain = "toolwindow:show-in-main"
	// EventMirror carries the main window's state of a tool to that tool's window.
	EventMirror = "toolwindow:mirror"
)

// ClosedEvent is the payload of EventClosed.
type ClosedEvent struct {
	Tool string `json:"tool"`
	Mode string `json:"mode"`
}

// ToolEvent is the payload of EventCloseRequest and EventCommand.
type ToolEvent struct {
	Tool    string `json:"tool"`
	Payload string `json:"payload,omitempty"`
}

// Frame is a window's position and size in screen points.
type Frame struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Window is the part of a native window the service uses (a seam for tests).
type Window interface {
	Show()
	Focus()
	Close()
	Frame() Frame
}

// Platform creates windows and reports screens (a seam for tests; Wails in the app).
type Platform interface {
	// NewWindow opens a window for tool at frame. onClosing runs when the window is about to
	// close; returning false keeps it open.
	NewWindow(tool string, frame Frame, onClosing func() bool) Window
	// WorkAreas lists the usable area of every screen, the primary screen first.
	WorkAreas() []Frame
	Emit(name string, data any)
	FocusMain()
}

// closeGrace is how long a tool window may take to hand its state over before it is closed
// anyway (a hung webview must not keep the window open).
const closeGrace = 3 * time.Second

var toolRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,31}$`)

// Supported lists the tools that can open in their own window.
var Supported = map[string]bool{
	"terminal": true, "problems": true, "ports": true, "ci": true, "activity": true,
	"docker": true, "run": true,
}

// Service is bound to the frontend as ToolWindowService.
type Service struct {
	mu         sync.Mutex
	platform   Platform
	wins       map[string]Window
	opening    map[string]bool   // window being created (Open runs NewWindow without the lock)
	openingAt  map[string]Frame  // where those windows go (new ones cascade away from them)
	closing    map[string]string // tool -> mode to dock into, for windows being closed on purpose
	state      map[string]string
	mainState  string
	mirrors    map[string]string
	frames     map[string]Frame
	framesPath string
	quitting   bool
	grace      time.Duration
}

// NewService creates the service. framesPath is where window frames are remembered ("" = not).
func NewService(framesPath string) *Service {
	s := &Service{
		wins:       map[string]Window{},
		opening:    map[string]bool{},
		openingAt:  map[string]Frame{},
		closing:    map[string]string{},
		state:      map[string]string{},
		mirrors:    map[string]string{},
		frames:     map[string]Frame{},
		framesPath: framesPath,
		grace:      closeGrace,
	}
	s.loadFrames()
	return s
}

// DefaultFramesPath is toolwindows.json next to the other Scarp state files.
func DefaultFramesPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "scarp", "toolwindows.json")
}

// SetPlatform wires the native side (main.go). A package function so it is not bound.
func SetPlatform(s *Service, p Platform) {
	s.mu.Lock()
	s.platform = p
	s.mu.Unlock()
}

// Open shows tool in its own window, or brings its window to the front.
func (s *Service) Open(tool string) error {
	if !Supported[tool] {
		return errors.New("this tool cannot open in a separate window")
	}
	s.mu.Lock()
	p := s.platform
	if w := s.wins[tool]; w != nil {
		s.mu.Unlock()
		w.Show()
		w.Focus()
		return nil
	}
	if s.opening[tool] {
		// Another call is creating it right now: one window per tool.
		s.mu.Unlock()
		return nil
	}
	if p == nil || s.quitting {
		s.mu.Unlock()
		return errors.New("windows are not available")
	}
	s.opening[tool] = true
	saved := s.frames[tool]
	open := make([]Window, 0, len(s.wins))
	for _, w := range s.wins {
		open = append(open, w)
	}
	s.mu.Unlock()

	// Window calls go to the UI thread, which may be waiting for s.mu (quitting): never make them
	// with the lock held.
	others := make([]Frame, 0, len(open))
	for _, w := range open {
		others = append(others, w.Frame())
	}
	areas := p.WorkAreas()
	frame := ClampFrame(saved, areas)
	s.mu.Lock()
	// Windows that other calls are opening right now are not in others yet.
	for _, f := range s.openingAt {
		others = append(others, f)
	}
	frame = Cascade(frame, others, areas)
	s.openingAt[tool] = frame
	s.mu.Unlock()

	// Created without the lock: a platform may run window events synchronously.
	w := p.NewWindow(tool, frame, func() bool { return s.onClosing(tool) })
	s.mu.Lock()
	s.wins[tool] = w
	delete(s.opening, tool)
	delete(s.openingAt, tool)
	s.mu.Unlock()
	w.Show()
	w.Focus()
	return nil
}

// IsOpen reports whether tool has its own window now.
func (s *Service) IsOpen(tool string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wins[tool] != nil
}

// DockBack closes tool's window after it handed its state over; the main window shows the
// tool again in mode ("" = where it was docked before).
func (s *Service) DockBack(tool, mode string) {
	s.mu.Lock()
	w := s.wins[tool]
	if w != nil {
		s.closing[tool] = mode
	}
	s.mu.Unlock()
	if w != nil {
		w.Close()
	}
}

// onClosing decides whether a window may close now. A close by the user (the window's close
// button, Cmd+W) is held back once: the window is asked to hand its state over and call
// DockBack, and is closed anyway after closeGrace.
func (s *Service) onClosing(tool string) bool {
	s.mu.Lock()
	w := s.wins[tool]
	mode, onPurpose := s.closing[tool]
	if s.quitting || onPurpose || w == nil {
		s.mu.Unlock()
		// Read without the lock: the frame comes from the UI thread, which may be waiting for
		// s.mu right now (the app quitting), and the app would hang.
		var f Frame
		if w != nil {
			f = w.Frame()
		}
		s.mu.Lock()
		s.forgetLocked(tool, w, f)
		quitting, p := s.quitting, s.platform
		s.mu.Unlock()
		if !quitting && p != nil && w != nil {
			p.Emit(EventClosed, ClosedEvent{Tool: tool, Mode: mode})
		}
		return true
	}
	p := s.platform
	grace := s.grace
	s.mu.Unlock()
	if p != nil {
		p.Emit(EventCloseRequest, ToolEvent{Tool: tool})
	}
	time.AfterFunc(grace, func() {
		s.mu.Lock()
		still := s.wins[tool] == w
		if still {
			if _, ok := s.closing[tool]; !ok {
				s.closing[tool] = ""
			}
		}
		s.mu.Unlock()
		if still {
			w.Close()
		}
	})
	return false
}

// forgetLocked drops a closing window and remembers where it was (f, read before the lock).
func (s *Service) forgetLocked(tool string, w Window, f Frame) {
	delete(s.closing, tool)
	if w == nil || s.wins[tool] != w {
		return
	}
	delete(s.wins, tool)
	if f.W > 0 && f.H > 0 {
		s.frames[tool] = f
		s.saveFramesLocked()
	}
}

// MarkQuitting stops tool windows from holding their close back (the app is shutting down).
func MarkQuitting(s *Service) {
	s.mu.Lock()
	s.quitting = true
	s.mu.Unlock()
}

// CloseAllForQuit closes every tool window without handing state back (the app is quitting).
// Not bound: main.go calls it.
func CloseAllForQuit(s *Service) {
	s.mu.Lock()
	s.quitting = true
	wins := make([]Window, 0, len(s.wins))
	for _, w := range s.wins {
		wins = append(wins, w)
	}
	s.mu.Unlock()
	for _, w := range wins {
		w.Close()
	}
}

// SetState stores the layout of tool's panel (JSON written by the window that shows it). The
// window that shows the tool keeps it current, so it survives even a window that hangs.
func (s *Service) SetState(tool, state string) {
	if !toolRe.MatchString(tool) {
		return
	}
	s.mu.Lock()
	s.state[tool] = state
	s.mu.Unlock()
}

// GetState returns the stored layout of tool's panel ("" = none).
func (s *Service) GetState(tool string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state[tool]
}

// TakeState returns the stored layout and forgets it (the main window takes the tool back).
func (s *Service) TakeState(tool string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state[tool]
	delete(s.state, tool)
	return st
}

// SetMainState stores the main window's projects (JSON) and passes them to tool windows.
func (s *Service) SetMainState(state string) {
	s.mu.Lock()
	changed := s.mainState != state
	s.mainState = state
	p := s.platform
	s.mu.Unlock()
	if changed && p != nil {
		p.Emit(EventMainState, state)
	}
}

// GetMainState returns the last projects JSON from the main window.
func (s *Service) GetMainState() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mainState
}

// Send passes a command (JSON) from the main window to tool's window and brings it forward.
func (s *Service) Send(tool, payload string) error {
	if err := s.Open(tool); err != nil {
		return err
	}
	s.mu.Lock()
	p := s.platform
	s.mu.Unlock()
	if p != nil {
		p.Emit(EventCommand, ToolEvent{Tool: tool, Payload: payload})
	}
	return nil
}

// ShowInMain asks the main window to do something (JSON) and brings it forward.
func (s *Service) ShowInMain(payload string) {
	s.CallInMain(payload)
	s.FocusMain()
}

// CallInMain asks the main window to do something (JSON) without bringing it forward: an
// action started in a tool window whose result shows in the tool window.
func (s *Service) CallInMain(payload string) {
	s.mu.Lock()
	p := s.platform
	s.mu.Unlock()
	if p != nil {
		p.Emit(EventShowInMain, payload)
	}
}

// FocusMain brings the main window forward (a dialog opened there).
func (s *Service) FocusMain() {
	s.mu.Lock()
	p := s.platform
	s.mu.Unlock()
	if p != nil {
		p.FocusMain()
	}
}

// SetMirror stores the main window's state of tool (JSON) and passes it to the tool's window.
func (s *Service) SetMirror(tool, state string) {
	if !toolRe.MatchString(tool) {
		return
	}
	s.mu.Lock()
	changed := s.mirrors[tool] != state
	s.mirrors[tool] = state
	p := s.platform
	s.mu.Unlock()
	if changed && p != nil {
		p.Emit(EventMirror, ToolEvent{Tool: tool, Payload: state})
	}
}

// GetMirror returns the last state of tool from the main window ("" = none yet).
func (s *Service) GetMirror(tool string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mirrors[tool]
}

func (s *Service) loadFrames() {
	if s.framesPath == "" {
		return
	}
	data, err := os.ReadFile(s.framesPath)
	if err != nil {
		return
	}
	var saved struct {
		Frames map[string]Frame `json:"frames"`
	}
	if json.Unmarshal(data, &saved) == nil {
		for k, f := range saved.Frames {
			if toolRe.MatchString(k) {
				s.frames[k] = f
			}
		}
	}
}

func (s *Service) saveFramesLocked() {
	if s.framesPath == "" {
		return
	}
	data, err := json.MarshalIndent(map[string]any{"frames": s.frames}, "", "  ")
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(s.framesPath), 0o755) == nil {
		_ = os.WriteFile(s.framesPath, data, 0o644)
	}
}

// Window size limits and the default size of a new tool window.
const (
	minW, minH         = 360, 200
	defaultW, defaultH = 900, 420
	// visibleTitle is how much of the title bar must be on a screen for the window to stay
	// where it was: enough to grab and move it.
	visibleTitle = 80
)

// ClampFrame puts a remembered frame where it can be seen: on a screen that still shows
// enough of its title bar (a monitor may have been unplugged since), no larger than that
// screen. A frame that is on no screen moves to the middle of the primary screen.
func ClampFrame(f Frame, screens []Frame) Frame {
	if f.W <= 0 || f.H <= 0 {
		f.W, f.H = defaultW, defaultH
		f.X, f.Y = -1<<20, -1<<20 // no remembered place: centre on the primary screen
	}
	f.W, f.H = max(f.W, minW), max(f.H, minH)
	if len(screens) == 0 {
		return f
	}
	target := -1
	for i, sc := range screens {
		if overlap(f.X, f.X+f.W, sc.X, sc.X+sc.W) >= visibleTitle &&
			f.Y >= sc.Y-10 && f.Y < sc.Y+sc.H-20 {
			target = i
			break
		}
	}
	centre := target < 0
	if centre {
		target = 0
	}
	sc := screens[target]
	f.W, f.H = min(f.W, sc.W), min(f.H, sc.H)
	if centre {
		f.X = sc.X + (sc.W-f.W)/2
		f.Y = sc.Y + (sc.H-f.H)/2
		return f
	}
	f.X = min(max(f.X, sc.X), sc.X+sc.W-f.W)
	f.Y = min(max(f.Y, sc.Y), sc.Y+sc.H-f.H)
	return f
}

// cascadeStep is how far a new tool window moves from one already at the same place.
const cascadeStep = 32

// Cascade moves frame down and right, in steps, until no other tool window sits at the same
// place: without it every new window opened exactly on top of the last one and hid it. A
// step that would leave the frame's screen starts again at the screen's top left corner.
func Cascade(f Frame, others []Frame, screens []Frame) Frame {
	sc := Frame{X: f.X, Y: f.Y, W: f.W, H: f.H}
	for _, s := range screens {
		if f.X >= s.X && f.X < s.X+s.W && f.Y >= s.Y && f.Y < s.Y+s.H {
			sc = s
			break
		}
	}
	taken := func(x, y int) bool {
		for _, o := range others {
			if abs(o.X-x) < cascadeStep/2 && abs(o.Y-y) < cascadeStep/2 {
				return true
			}
		}
		return false
	}
	for i := 0; i < 64 && taken(f.X, f.Y); i++ {
		f.X += cascadeStep
		f.Y += cascadeStep
		if f.X+f.W > sc.X+sc.W || f.Y+f.H > sc.Y+sc.H {
			f.X = sc.X + (i%8)*cascadeStep/2
			f.Y = sc.Y
		}
	}
	return f
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func overlap(a1, a2, b1, b2 int) int {
	return max(0, min(a2, b2)-max(a1, b1))
}
