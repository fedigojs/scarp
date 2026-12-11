package lifecycle

import (
	"sync/atomic"
	"testing"
	"time"

	"scarp/internal/terminal"
)

func TestAllowQuitAsksWhileTerminalsRunSomething(t *testing.T) {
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
	for len(term.BusySessions()) == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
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
