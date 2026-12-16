//go:build !windows

package terminal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scarp/internal/trust"
)

// A run configuration stopped with its Stop button keeps its output for the pane that shows it
// next (the Run tool moved to another window), and its process is gone.
func TestStopSessionKillsProcessButKeepsOutput(t *testing.T) {
	isolateShell(t)
	s := NewService()
	defer s.CloseAll()
	s.setEmitters(func(DataEvent) {}, func(ExitEvent) {})

	trust.UseInMemoryForTests(t)
	dir := t.TempDir()
	if err := trust.Shared().SetTrusted(dir, true); err != nil {
		t.Fatal(err)
	}
	alive := filepath.Join(dir, "alive")
	cmd := "echo MARK-BEFORE-STOP; while true; do date +%s%N > " + alive + "; sleep 0.05; done"
	info, err := s.CreateRunSession(dir, cmd, nil, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return strings.Contains(s.Attach(info.ID).Data, "MARK-BEFORE-STOP") })

	s.StopSession(info.ID)

	att := s.Attach(info.ID)
	if !att.Found || !att.Exited || att.ExitCode != stoppedExitCode {
		t.Fatalf("stopped session: %+v", att)
	}
	if !strings.Contains(att.Data, "MARK-BEFORE-STOP") {
		t.Fatalf("output lost: %q", att.Data)
	}
	if got := s.TaggedSessions(""); len(got) != 0 {
		t.Fatalf("a stopped session is still listed as running: %+v", got)
	}

	// The loop no longer writes its file.
	time.Sleep(stopGrace + 300*time.Millisecond)
	before, _ := os.ReadFile(alive)
	time.Sleep(300 * time.Millisecond)
	after, _ := os.ReadFile(alive)
	if string(before) != string(after) {
		t.Fatal("the process still runs after StopSession")
	}

	s.CloseSession(info.ID)
	if s.Attach(info.ID).Found {
		t.Fatal("CloseSession must drop the kept output")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
