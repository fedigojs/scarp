// Package toolwindow opens bottom tools in native windows of their own, or several as tabs of
// the shared Tools Window, which can be moved to another monitor. Each window has its own
// webview, so whatever the tool shows must survive the move through Go: the panel's layout is
// handed over here as JSON (SetState / TakeState) and terminal sessions keep running in the
// terminal service.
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
	// MainFrame is where the main window is; false when it can't be told (minimised).
	MainFrame() (Frame, bool)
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
	"docker": true, "run": true, "gitLog": true,
}

// Service is bound to the frontend as ToolWindowService.
type Service struct {
	mu         sync.Mutex
	platform   Platform
	wins       map[string]Window
	groups     map[string][]string // window key -> tools it shows (one, or several when shared)
	opening    map[string]bool     // window being created (Open runs NewWindow without the lock)
	openingAt  map[string]Frame    // where those windows go (new ones cascade away from them)
	closing    map[string]string   // window key -> mode to dock into, for windows closed on purpose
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
		groups:     map[string][]string{},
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

// SharedWindow is the key of the one window that holds several tools as tabs ("Tools Window").
// Every other window holds one tool and is keyed by it.
const SharedWindow = "tools"

// EventAdd tells the shared window to show a tool (a new tab, or bring its tab forward).
const EventAdd = "toolwindow:add"

// Open shows tool in its own window, or brings its window to the front. A new window opens over
// the main window, where the user looks, whatever screen it was on last time: the user moves it
// to another monitor from there.
func (s *Service) Open(tool string) error { return s.openIn(tool, tool, false) }

// OpenShared shows tool as a tab of the shared Tools Window (creating the window when needed).
func (s *Service) OpenShared(tool string) error { return s.openIn(tool, SharedWindow, false) }

// Restore reopens, at startup, a window that was open when Scarp quit, where it was then.
func (s *Service) Restore(tool string, shared bool) error {
	key := tool
	if shared {
		key = SharedWindow
	}
	return s.openIn(tool, key, true)
}

// Hosted lists the tools that window key shows, in the order they were added.
func (s *Service) Hosted(key string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.groups[key]...)
}

// hostOfLocked returns the key of the window that shows tool ("" = none).
func (s *Service) hostOfLocked(tool string) string {
	for key, tools := range s.groups {
		for _, t := range tools {
			if t == tool {
				return key
			}
		}
	}
	return ""
}

func (s *Service) openIn(tool, key string, restore bool) error {
	if !Supported[tool] {
		return errors.New("this tool cannot open in a separate window")
	}
	s.mu.Lock()
	p := s.platform
	if host := s.hostOfLocked(tool); host != "" && host != key {
		s.mu.Unlock()
		return errors.New("this tool is already in another window")
	}
	if w := s.wins[key]; w != nil {
		added := !contains(s.groups[key], tool)
		if added {
			s.groups[key] = append(s.groups[key], tool)
		}
		s.mu.Unlock()
		if key == SharedWindow && p != nil {
			// A new tab, or the tool's tab brought forward.
			p.Emit(EventAdd, ToolEvent{Tool: tool})
		}
		w.Show()
		w.Focus()
		return nil
	}
	if s.opening[key] {
		// Another call is creating it right now: one window per key. The shared window lists
		// its tools when it loads, so a tool added now is shown too.
		if !contains(s.groups[key], tool) {
			s.groups[key] = append(s.groups[key], tool)
		}
		s.mu.Unlock()
		return nil
	}
	if p == nil || s.quitting {
		s.mu.Unlock()
		return errors.New("windows are not available")
	}
	s.opening[key] = true
	s.groups[key] = append(s.groups[key], tool)
	saved := s.frames[key]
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
	var frame Frame
	if main, ok := p.MainFrame(); ok && !restore {
		frame = OverMain(saved, main, areas)
	} else {
		frame = ClampFrame(saved, areas)
	}
	s.mu.Lock()
	// Windows that other calls are opening right now are not in others yet.
	for _, f := range s.openingAt {
		others = append(others, f)
	}
	frame = Cascade(frame, others, areas)
	s.openingAt[key] = frame
	s.mu.Unlock()

	// Created without the lock: a platform may run window events synchronously.
	w := p.NewWindow(key, frame, func() bool { return s.onClosing(key) })
	s.mu.Lock()
	s.wins[key] = w
	delete(s.opening, key)
	delete(s.openingAt, key)
	s.mu.Unlock()
	w.Show()
	w.Focus()
	return nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// IsOpen reports whether tool is shown in a window of its own or in the shared one.
func (s *Service) IsOpen(tool string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.hostOfLocked(tool)
	return key != "" && s.wins[key] != nil
}

// DockBack takes tool out of its window after it handed its state over; the main window shows
// the tool again in mode ("" = where it was docked before). A window closes with its last tool.
func (s *Service) DockBack(tool, mode string) {
	s.mu.Lock()
	key := s.hostOfLocked(tool)
	w := s.wins[key]
	if w != nil && len(s.groups[key]) > 1 {
		// The shared window keeps its other tools.
		s.groups[key] = remove(s.groups[key], tool)
		p := s.platform
		s.mu.Unlock()
		if p != nil {
			p.Emit(EventClosed, ClosedEvent{Tool: tool, Mode: mode})
		}
		return
	}
	if w != nil {
		s.closing[key] = mode
	}
	s.mu.Unlock()
	if w != nil {
		w.Close()
	}
}

func remove(list []string, v string) []string {
	out := make([]string, 0, len(list))
	for _, x := range list {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

// onClosing decides whether window key may close now. A close by the user (the window's close
// button, Cmd+W) is held back once: the window is asked to hand its tools over and call
// DockBack for each, and is closed anyway after closeGrace.
func (s *Service) onClosing(key string) bool {
	s.mu.Lock()
	w := s.wins[key]
	mode, onPurpose := s.closing[key]
	if s.quitting || onPurpose || w == nil {
		s.mu.Unlock()
		// Read without the lock: the frame comes from the UI thread, which may be waiting for
		// s.mu right now (the app quitting), and the app would hang.
		var f Frame
		if w != nil {
			f = w.Frame()
		}
		s.mu.Lock()
		tools := s.forgetLocked(key, w, f)
		quitting, p := s.quitting, s.platform
		s.mu.Unlock()
		if !quitting && p != nil {
			for _, t := range tools {
				p.Emit(EventClosed, ClosedEvent{Tool: t, Mode: mode})
			}
		}
		return true
	}
	p := s.platform
	grace := s.grace
	tools := append([]string{}, s.groups[key]...)
	s.mu.Unlock()
	if p != nil {
		for _, t := range tools {
			p.Emit(EventCloseRequest, ToolEvent{Tool: t})
		}
	}
	time.AfterFunc(grace, func() {
		s.mu.Lock()
		still := s.wins[key] == w
		if still {
			if _, ok := s.closing[key]; !ok {
				s.closing[key] = ""
			}
		}
		s.mu.Unlock()
		if still {
			w.Close()
		}
	})
	return false
}

// forgetLocked drops a closing window, remembers where it was (f, read before the lock) and
// returns the tools it still showed.
func (s *Service) forgetLocked(key string, w Window, f Frame) []string {
	delete(s.closing, key)
	if w == nil || s.wins[key] != w {
		return nil
	}
	delete(s.wins, key)
	tools := s.groups[key]
	delete(s.groups, key)
	if f.W > 0 && f.H > 0 {
		s.frames[key] = f
		s.saveFramesLocked()
	}
	return tools
}

// MarkQuitting stops tool windows from holding their close back (the app is shutting down).
func MarkQuitting(s *Service) {
	s.mu.Lock()
	s.quitting = true
	s.mu.Unlock()
}

// CloseAllForQuit closes every tool window without handing state back (the app is quitting).
// Their frames are saved first: a quitting app may destroy windows without the close hook that
// remembers them, and they would reopen where they were before the user moved them.
// Not bound: main.go calls it.
func CloseAllForQuit(s *Service) {
	s.mu.Lock()
	s.quitting = true
	keys := make([]string, 0, len(s.wins))
	wins := make([]Window, 0, len(s.wins))
	for k, w := range s.wins {
		keys = append(keys, k)
		wins = append(wins, w)
	}
	s.mu.Unlock()
	// Window calls without the lock (see onClosing).
	frames := make([]Frame, len(wins))
	for i, w := range wins {
		frames[i] = w.Frame()
	}
	s.mu.Lock()
	for i, k := range keys {
		if f := frames[i]; f.W > 0 && f.H > 0 {
			s.frames[k] = f
		}
	}
	if len(keys) > 0 {
		s.saveFramesLocked()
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
	s.mu.Lock()
	key := s.hostOfLocked(tool)
	s.mu.Unlock()
	if key == "" {
		key = tool
	}
	if err := s.openIn(tool, key, false); err != nil {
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
	return clampFrame(f, screens, minW, minH)
}

// clampFrame is ClampFrame for a window that can't be smaller than minWidth x minHeight.
func clampFrame(f Frame, screens []Frame, minWidth, minHeight int) Frame {
	f.W, f.H = max(f.W, minWidth), max(f.H, minHeight)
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

// OverMain places a new window of the remembered size (or the default one) in the middle of the
// main window, on the main window's screen. Opening it on the primary screen, or where it was
// last time, put it on another monitor or Space, out of sight.
func OverMain(f Frame, main Frame, screens []Frame) Frame {
	if f.W <= 0 || f.H <= 0 {
		f.W, f.H = defaultW, defaultH
	}
	f.W, f.H = max(f.W, minW), max(f.H, minH)
	cx, cy := main.X+main.W/2, main.Y+main.H/2
	target := -1
	for i, sc := range screens {
		if cx >= sc.X && cx < sc.X+sc.W && cy >= sc.Y && cy < sc.Y+sc.H {
			target = i
			break
		}
	}
	if target < 0 {
		// The main window is on no known screen: where a remembered frame would go.
		f.X, f.Y = -1<<20, -1<<20
		return ClampFrame(f, screens)
	}
	sc := screens[target]
	f.W, f.H = min(f.W, sc.W), min(f.H, sc.H)
	f.X = main.X + (main.W-f.W)/2
	f.Y = main.Y + (main.H-f.H)/2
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
