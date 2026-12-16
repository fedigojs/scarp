package toolwindow

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeWindow struct {
	frame     Frame
	onClosing func() bool
	mu        sync.Mutex
	closed    bool
	// uiThread runs inside Frame: a native window reads its frame on the UI thread.
	uiThread func()
}

func (w *fakeWindow) Show()  {}
func (w *fakeWindow) Focus() {}
func (w *fakeWindow) Frame() Frame {
	if w.uiThread != nil {
		w.uiThread()
	}
	return w.frame
}

// Close behaves like a native window: the close hook can keep it open.
func (w *fakeWindow) Close() {
	if w.onClosing() {
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
	}
}

func (w *fakeWindow) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

type emitted struct {
	name string
	data any
}

type fakePlatform struct {
	mu      sync.Mutex
	screens []Frame
	wins    []*fakeWindow
	events  []emitted
}

func (p *fakePlatform) NewWindow(_ string, f Frame, onClosing func() bool) Window {
	time.Sleep(5 * time.Millisecond) // a native window takes a moment to create
	w := &fakeWindow{frame: f, onClosing: onClosing}
	p.mu.Lock()
	p.wins = append(p.wins, w)
	p.mu.Unlock()
	return w
}
func (p *fakePlatform) WorkAreas() []Frame { return p.screens }
func (p *fakePlatform) FocusMain()         {}
func (p *fakePlatform) Emit(name string, data any) {
	p.mu.Lock()
	p.events = append(p.events, emitted{name, data})
	p.mu.Unlock()
}

func (p *fakePlatform) count(name string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, e := range p.events {
		if e.name == name {
			n++
		}
	}
	return n
}

func newTestService(t *testing.T) (*Service, *fakePlatform) {
	t.Helper()
	s := NewService(filepath.Join(t.TempDir(), "toolwindows.json"))
	p := &fakePlatform{screens: []Frame{{0, 25, 1440, 875}}}
	SetPlatform(s, p)
	return s, p
}

// Closing the tool window with its close button must not lose the terminals: the window is
// first asked to hand its layout over, and the main window gets the tool back after that.
func TestUserCloseHandsStateBackBeforeClosing(t *testing.T) {
	s, p := newTestService(t)
	if err := s.Open("terminal"); err != nil {
		t.Fatal(err)
	}
	w := p.wins[0]
	w.Close() // the red button
	if w.isClosed() {
		t.Fatal("window closed before it handed its state over")
	}
	if p.count(EventCloseRequest) != 1 || p.count(EventClosed) != 0 {
		t.Fatalf("events: %+v", p.events)
	}

	s.SetState("terminal", `{"tabs":1}`)
	s.DockBack("terminal", "")
	if !w.isClosed() || s.IsOpen("terminal") {
		t.Fatal("DockBack did not close the window")
	}
	if p.count(EventClosed) != 1 {
		t.Fatalf("main window not told: %+v", p.events)
	}
	if got := s.TakeState("terminal"); got != `{"tabs":1}` {
		t.Fatalf("state %q", got)
	}
	if s.TakeState("terminal") != "" {
		t.Fatal("state taken twice")
	}
}

// A tool window whose page hangs still closes, and the main window still gets the tool back
// with the last layout the window reported.
func TestHungToolWindowClosesAfterGrace(t *testing.T) {
	s, p := newTestService(t)
	s.grace = 20 * time.Millisecond
	_ = s.Open("terminal")
	s.SetState("terminal", `{"last":true}`)
	w := p.wins[0]
	w.Close()
	deadline := time.Now().Add(2 * time.Second)
	for !w.isClosed() {
		if time.Now().After(deadline) {
			t.Fatal("hung window never closed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if p.count(EventClosed) != 1 || s.GetState("terminal") != `{"last":true}` {
		t.Fatalf("events %+v state %q", p.events, s.GetState("terminal"))
	}
}

// Quitting closes tool windows at once and does not try to dock tools back.
func TestQuitClosesToolWindowsWithoutHandBack(t *testing.T) {
	s, p := newTestService(t)
	_ = s.Open("terminal")
	CloseAllForQuit(s)
	if !p.wins[0].isClosed() {
		t.Fatal("tool window left open on quit")
	}
	if p.count(EventCloseRequest) != 0 || p.count(EventClosed) != 0 {
		t.Fatalf("events on quit: %+v", p.events)
	}
	if err := s.Open("terminal"); err == nil {
		t.Fatal("window opened while quitting")
	}
}

// The window comes back where it was, also after a restart.
func TestFrameRememberedAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "toolwindows.json")
	screens := []Frame{{0, 25, 1440, 875}, {1440, 0, 2560, 1440}}

	s := NewService(path)
	p := &fakePlatform{screens: screens}
	SetPlatform(s, p)
	_ = s.Open("terminal")
	p.wins[0].frame = Frame{X: 1600, Y: 100, W: 1000, H: 600} // moved to the second monitor
	s.DockBack("terminal", "bottom")

	s2 := NewService(path)
	p2 := &fakePlatform{screens: screens}
	SetPlatform(s2, p2)
	_ = s2.Open("terminal")
	if got := p2.wins[0].frame; got != (Frame{X: 1600, Y: 100, W: 1000, H: 600}) {
		t.Fatalf("frame after restart: %+v", got)
	}
	if err := s2.Open("nosuchtool"); err == nil {
		t.Fatal("unsupported tool opened")
	}
}

func TestClampFrame(t *testing.T) {
	laptop := Frame{0, 25, 1440, 875}
	monitor := Frame{1440, 0, 2560, 1440}
	cases := []struct {
		name    string
		f       Frame
		screens []Frame
		want    Frame
	}{
		{"stays on the second monitor", Frame{1600, 100, 1000, 600}, []Frame{laptop, monitor}, Frame{1600, 100, 1000, 600}},
		{"monitor unplugged: centred on the laptop", Frame{1600, 100, 1000, 600}, []Frame{laptop}, Frame{220, 162, 1000, 600}},
		{"larger than the screen: shrunk", Frame{10, 30, 3000, 2000}, []Frame{laptop}, Frame{0, 25, 1440, 875}},
		{"no frame yet: default size, centred", Frame{}, []Frame{laptop}, Frame{270, 252, 900, 420}},
		{"title bar above the screen: centred", Frame{100, -500, 800, 400}, []Frame{laptop}, Frame{320, 262, 800, 400}},
		{"partly off the right edge: pulled in", Frame{1300, 100, 800, 400}, []Frame{laptop}, Frame{640, 100, 800, 400}},
	}
	for _, c := range cases {
		if got := ClampFrame(c.f, c.screens); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// Opening the tool's window twice at once (the tool is shown and moved in one go) must make
// one window: a second one would keep showing the same terminals after the first is closed.
func TestConcurrentOpenMakesOneWindow(t *testing.T) {
	s, p := newTestService(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.Open("terminal")
		}()
	}
	wg.Wait()
	p.mu.Lock()
	n := len(p.wins)
	p.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d windows for one tool", n)
	}
}

// Every tool window without a remembered place opened centred on the primary screen, so the
// second one (Docker) covered the first (Terminal) exactly and the Terminal looked closed.
func TestNewWindowsDoNotOpenOnTopOfEachOther(t *testing.T) {
	s, p := newTestService(t)
	var wg sync.WaitGroup
	for _, tool := range []string{"terminal", "docker", "run", "ports"} {
		wg.Add(1)
		go func() { // at startup the windows of the last session reopen at the same time
			defer wg.Done()
			if err := s.Open(tool); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	seen := map[[2]int]bool{}
	for _, w := range p.wins {
		at := [2]int{w.frame.X, w.frame.Y}
		if seen[at] {
			t.Fatalf("two tool windows at %v", at)
		}
		seen[at] = true
	}
}

func TestCascadeStaysOnTheScreen(t *testing.T) {
	screen := Frame{X: 0, Y: 25, W: 1440, H: 875}
	f := Frame{X: 500, Y: 400, W: 900, H: 420}
	var others []Frame
	for range 40 {
		f2 := Cascade(f, others, []Frame{screen})
		if f2.X < screen.X || f2.Y < screen.Y || f2.X+f2.W > screen.X+screen.W ||
			f2.Y+f2.H > screen.Y+screen.H {
			t.Fatalf("window left the screen: %+v", f2)
		}
		others = append(others, f2)
	}
	// A window with its own remembered place where nothing else is stays there.
	if got := Cascade(Frame{X: 10, Y: 30, W: 900, H: 420}, others[:1], []Frame{screen}); got.X != 10 || got.Y != 30 {
		t.Fatalf("moved a window that was not in the way: %+v", got)
	}
}

// A window's frame comes from the UI thread. When the app quits, the UI thread calls
// MarkQuitting (it takes the service lock) while tool windows close: reading the frame with the
// lock held hung the app on quit.
func TestWindowFrameIsNotReadUnderTheLock(t *testing.T) {
	s, p := newTestService(t)
	if err := s.Open("terminal"); err != nil {
		t.Fatal(err)
	}
	w := p.wins[0]
	w.uiThread = func() {
		busy := make(chan struct{})
		go func() { // the UI thread is busy quitting: Frame waits for it
			MarkQuitting(s)
			close(busy)
		}()
		<-busy
	}
	finishes := func(name string, f func()) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			f()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s hung: the window frame was read with the lock held", name)
		}
	}
	finishes("opening another window", func() {
		if err := s.Open("ports"); err != nil {
			t.Error(err)
		}
	})
	finishes("closing the window", func() { s.DockBack("terminal", "") })
	if s.IsOpen("terminal") || !w.isClosed() {
		t.Fatal("window not closed")
	}
}
