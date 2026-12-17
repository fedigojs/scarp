package toolwindow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// MainState is where the main window was when Scarp last ran, so it opens on the same monitor.
type MainState struct {
	// Frame is the window's normal frame: the one it goes back to from full screen or zoom.
	Frame      Frame `json:"frame"`
	Maximised  bool  `json:"maximised,omitempty"`
	Fullscreen bool  `json:"fullscreen,omitempty"`
}

// MainSnapshot is what the main window looks like now.
type MainSnapshot struct {
	Frame      Frame
	Minimised  bool
	Maximised  bool
	Fullscreen bool
}

// mainSaveDelay is how long the main window must stay still before its place is written down:
// dragging it fires a move event per pixel. Saving soon (and not only at quit) keeps the place
// when Scarp is killed or crashes.
const mainSaveDelay = time.Second

// MainPlace remembers the main window's place between launches.
type MainPlace struct {
	mu      sync.Mutex
	path    string
	state   MainState
	known   bool // state.Frame is a real frame (read from disk or seen)
	started bool // the window has been put in place: what it reports now is the user's doing
	dirty   bool
	timer   *time.Timer
	delay   time.Duration
}

// DefaultMainPlacePath is mainwindow.json next to the other Scarp state files.
func DefaultMainPlacePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "scarp", "mainwindow.json")
}

// NewMainPlace loads the remembered place from path ("" = remember nothing). A missing or
// broken file means no remembered place: the window opens where the system puts it.
func NewMainPlace(path string) *MainPlace {
	p := &MainPlace{path: path, delay: mainSaveDelay}
	if path == "" {
		return p
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	var st MainState
	if json.Unmarshal(data, &st) == nil && st.Frame.W > 0 && st.Frame.H > 0 {
		p.state, p.known = st, true
	}
	return p
}

// Saved is the remembered place; false when there is none.
func (p *MainPlace) Saved() (MainState, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state, p.known
}

// Start marks the window as put in place. Moves and resizes before it are the window being
// created and positioned, not the user, and must not overwrite the remembered place.
func (p *MainPlace) Start() {
	p.mu.Lock()
	p.started = true
	p.mu.Unlock()
}

// Observe records what the window looks like after a move, resize, zoom or full-screen change
// and saves it a moment later.
func (p *MainPlace) Observe(s MainSnapshot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.record(s) {
		return
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(p.delay, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.saveLocked()
	})
}

// Close records the window's last look and saves at once (the app is about to quit).
func (p *MainPlace) Close(s MainSnapshot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.record(s)
	p.flushLocked()
}

// Flush saves a pending change now (quit without closing the window: tray menu, Cmd+Q).
func (p *MainPlace) Flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.flushLocked()
}

func (p *MainPlace) flushLocked() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.saveLocked()
}

// record takes s into the state; false when nothing changed.
func (p *MainPlace) record(s MainSnapshot) bool {
	if !p.started || s.Minimised {
		// A minimised window reports a frame in the Dock, not where it will come back.
		return false
	}
	next := p.state
	next.Maximised, next.Fullscreen = s.Maximised, s.Fullscreen
	known := p.known
	if !s.Maximised && !s.Fullscreen && s.Frame.W > 0 && s.Frame.H > 0 {
		// A zoomed or full-screen window covers the screen: keep the frame it goes back to.
		next.Frame, known = s.Frame, true
	}
	if !known || (next == p.state && known == p.known) {
		return false
	}
	p.state, p.known, p.dirty = next, known, true
	return true
}

func (p *MainPlace) saveLocked() {
	if !p.dirty || p.path == "" {
		return
	}
	data, err := json.MarshalIndent(p.state, "", "  ")
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(p.path), 0o755) != nil {
		return
	}
	// Write and rename: a kill halfway through must not leave a broken file behind.
	tmp := p.path + ".tmp"
	if os.WriteFile(tmp, data, 0o644) != nil {
		_ = os.Remove(tmp)
		return
	}
	if os.Rename(tmp, p.path) == nil {
		p.dirty = false
	}
}

// RestoreMainFrame is where the main window opens: its remembered frame when a screen still
// shows its title bar, else the middle of the primary screen (the monitor it was on has been
// unplugged). Never larger than the screen, never smaller than minWidth x minHeight.
func RestoreMainFrame(st MainState, screens []Frame, minWidth, minHeight int) Frame {
	return clampFrame(st.Frame, screens, minWidth, minHeight)
}
