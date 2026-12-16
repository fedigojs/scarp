//go:build !windows

package terminal

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// A terminal moved to another window attaches while the command is still printing. The
// history plus the events after it must be exactly the output: nothing lost, nothing twice.
func TestAttachWhileOutputStreamsHasNoGapOrDuplicate(t *testing.T) {
	isolateShell(t)
	s := NewService()
	defer s.CloseAll()

	var mu sync.Mutex
	var events []DataEvent
	var size int
	exited := make(chan struct{})
	s.setEmitters(func(ev DataEvent) {
		mu.Lock()
		events = append(events, ev)
		size += len(ev.Data)
		mu.Unlock()
	}, func(ExitEvent) { close(exited) })

	info, err := s.CreateSession(t.TempDir(), 120, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(info.ID, "i=0; while [ $i -lt 30000 ]; do echo L$i; i=$((i+1)); done; exit 0\n"); err != nil {
		t.Fatal(err)
	}

	// The new window subscribes once some output went by, then attaches.
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := size
		mu.Unlock()
		if n > 40_000 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no output: %d bytes", n)
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	subscribedAt := len(events)
	mu.Unlock()
	att := s.Attach(info.ID)
	if !att.Found || att.Exited {
		t.Fatalf("attach to a running session: %+v", att)
	}

	select {
	case <-exited:
	case <-time.After(20 * time.Second):
		t.Fatal("shell did not exit")
	}
	mu.Lock()
	defer mu.Unlock()

	var full strings.Builder
	var prev int64
	for _, ev := range events {
		if ev.Seq-int64(len(ev.Data)) != prev {
			t.Fatalf("event seq %d does not follow %d", ev.Seq, prev)
		}
		prev = ev.Seq
		full.WriteString(ev.Data)
	}
	got := att.Data
	for _, ev := range events[subscribedAt:] {
		if ev.Seq > att.Seq {
			got += ev.Data
		}
	}
	if got != full.String() {
		t.Fatalf("attached view differs from the output: %d vs %d bytes", len(got), full.Len())
	}
	if !strings.Contains(got, "L29999") || !strings.Contains(got, fmt.Sprintf("L%d\r\n", 0)) {
		t.Fatal("output incomplete")
	}
}

// A run that already ended can still be moved: its output and exit code stay until the pane
// is closed (CloseSession), then they are gone.
func TestAttachAfterExitKeepsOutputUntilClosed(t *testing.T) {
	isolateShell(t)
	s := NewService()
	defer s.CloseAll()
	exited := make(chan ExitEvent, 1)
	s.setEmitters(func(DataEvent) {}, func(ev ExitEvent) { exited <- ev })

	info, err := s.CreateSession(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Write(info.ID, "echo SCARP_BYE; exit 3\n")
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("shell did not exit")
	}
	att := s.Attach(info.ID)
	if !att.Found || !att.Exited || att.ExitCode != 3 || !strings.Contains(att.Data, "SCARP_BYE") {
		t.Fatalf("attach after exit: %+v", att)
	}
	s.CloseSession(info.ID)
	if s.Attach(info.ID).Found {
		t.Fatal("closed pane's output is still kept")
	}
}

// Closing a project stops its sessions wherever they are shown: the project of a session
// is kept in Go, not in one window's memory.
func TestTaggedSessionsFollowSessionLifetime(t *testing.T) {
	isolateShell(t)
	s := NewService()
	defer s.CloseAll()
	s.setEmitters(func(DataEvent) {}, func(ExitEvent) {})

	a, err := s.CreateSession(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateSession(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	s.Tag(a.ID, "/p/one", "")
	s.Tag(b.ID, "/p/two", "")
	s.Tag("term-404", "/p/one", "")

	if got := s.TaggedSessions("/p/one"); len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("project one: %+v", got)
	}
	if got := s.TaggedSessions(""); len(got) != 2 {
		t.Fatalf("all projects: %+v", got)
	}
	s.CloseSessions([]string{a.ID})
	if got := s.TaggedSessions("/p/one"); len(got) != 0 {
		t.Fatalf("closed session still listed: %+v", got)
	}
}
