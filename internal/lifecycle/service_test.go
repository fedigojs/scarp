package lifecycle

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"scarp/internal/terminal"
)

func TestAllowQuitAsksWhileTerminalsRunSomething(t *testing.T) {
	// A plain /bin/sh with an empty home: the developer's rc files must not start
	// helpers that briefly count as "busy" before the real command runs.
	home := t.TempDir()
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	t.Setenv("ENV", "")
	t.Setenv("BASH_ENV", "")

	term := terminal.NewService()
	defer term.CloseAll()
	s := NewService(term)
	var asked, quit atomic.Int32
	SetHooks(s, func() { quit.Add(1) }, func() { asked.Add(1) })

	if !AllowQuit(s) {
		t.Fatal("nothing running: quit should be allowed")
	}

	info, err := term.CreateSession(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	_ = term.Write(info.ID, "sleep 300\n")
	deadline := time.Now().Add(5 * time.Second)
	for !runsSleep(term) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !runsSleep(term) {
		t.Fatalf("sleep never showed up as running: %+v", term.BusySessions())
	}
	first := AllowQuit(s)
	second := AllowQuit(s) // e.g. window close followed by the app terminate request
	if first || second {
		t.Fatal("quit must be held while a command runs")
	}
	if asked.Load() != 1 {
		t.Fatalf("UI asked %d times, want 1 (debounced)", asked.Load())
	}

	s.ConfirmQuit()
	time.Sleep(100 * time.Millisecond)
	if quit.Load() != 1 || !AllowQuit(s) || len(term.BusySessions()) != 0 {
		t.Fatalf("after confirm: quit=%d busy=%v", quit.Load(), term.BusySessions())
	}
}

// runsSleep reports whether a terminal is running the test's sleep command.
func runsSleep(term *terminal.Service) bool {
	for _, a := range term.BusySessions() {
		if slices.Contains(a.Processes, "sleep") {
			return true
		}
	}
	return false
}

// Quitting with unsaved editor tabs (SSH tabs are never auto-saved) used to go through without
// a word: only running terminals held it.
func TestAllowQuitAsksWhileTabsAreUnsaved(t *testing.T) {
	term := terminal.NewService()
	defer term.CloseAll()
	s := NewService(term)
	var asked, quit atomic.Int32
	SetHooks(s, func() { quit.Add(1) }, func() { asked.Add(1) })

	var focused atomic.Int32
	SetFocusMain(s, func() { focused.Add(1) })

	s.SetUnsavedFiles(2)
	if AllowQuit(s) {
		t.Fatal("quit must be held while tabs have unsaved changes")
	}
	// Cmd+Q in a tool window: the confirmation shows in the main window, which must come
	// forward or the quit looks ignored.
	if focused.Load() != 1 {
		t.Fatalf("main window brought forward %d times, want 1", focused.Load())
	}
	if asked.Load() != 1 {
		t.Fatalf("UI asked %d times, want 1", asked.Load())
	}
	s.SetUnsavedFiles(0)
	if !AllowQuit(s) {
		t.Fatal("everything saved: quit should be allowed")
	}
	s.SetUnsavedFiles(1)
	s.ConfirmQuit()
	time.Sleep(50 * time.Millisecond)
	if quit.Load() != 1 || !AllowQuit(s) {
		t.Fatalf("after confirm: quit=%d", quit.Load())
	}
}

// The window close and the app terminate request come back to back, but each lists the
// terminals' processes first, which took over a second on a loaded machine (the release run):
// the second request then asked again. The debounce counts from when a request came in.
func TestAllowQuitAsksOnceWhenListingProcessesIsSlow(t *testing.T) {
	term := terminal.NewService()
	defer term.CloseAll()
	s := NewService(term)
	s.busy = func() bool {
		time.Sleep(1200 * time.Millisecond)
		return true
	}
	var asked atomic.Int32
	SetHooks(s, func() {}, func() { asked.Add(1) })

	if AllowQuit(s) || AllowQuit(s) {
		t.Fatal("quit must be held while a command runs")
	}
	if asked.Load() != 1 {
		t.Fatalf("UI asked %d times, want 1 (debounced)", asked.Load())
	}
}
