//go:build !windows

package terminal

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"scarp/internal/trust"
)

func TestTerminalSessionRoundTrip(t *testing.T) {
	isolateShell(t)
	svc := NewService()
	defer svc.CloseAll()

	outCh := make(chan string, 64)
	svc.setEmitters(func(ev DataEvent) {
		outCh <- ev.Data
	}, func(_ ExitEvent) {})

	info, err := svc.CreateSession(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	if err := svc.Resize(info.ID, 100, 30); err != nil {
		t.Fatalf("Resize failed: %v", err)
	}

	if err := svc.Write(info.ID, "echo SCARP_PTY_OK\n"); err != nil {
		t.Fatalf("Write failed: %v", err)
	}

	deadline := time.After(4 * time.Second)
	var acc strings.Builder
	for {
		select {
		case chunk := <-outCh:
			acc.WriteString(chunk)
			if strings.Contains(acc.String(), "SCARP_PTY_OK") {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for PTY echo; received: %q", acc.String())
		}
	}
}

func TestCreateRunSessionRequiresTrust(t *testing.T) {
	trust.UseInMemoryForTests(t)
	s := NewService()
	if _, err := s.CreateRunSession(t.TempDir(), "echo hi", nil, 80, 24); err == nil {
		t.Fatal("running a command in an untrusted folder must be refused")
	}
}

func TestCompleteUTF8Prefix(t *testing.T) {
	s := []byte("ok Привет")
	full := len(s)
	if got := completeUTF8Prefix(s); got != full {
		t.Fatalf("complete string: got %d want %d", got, full)
	}
	// cut in the middle of the last 2-byte Cyrillic letter
	if got := completeUTF8Prefix(s[:full-1]); got != full-2 {
		t.Fatalf("split rune: got %d want %d", got, full-2)
	}
	emoji := []byte("a🚀")
	if got := completeUTF8Prefix(emoji[:3]); got != 1 {
		t.Fatalf("split emoji: got %d want 1", got)
	}
}

func TestCloseSessionStopsChildProcesses(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep not available")
	}
	isolateShell(t)
	s := NewService()
	s.setEmitters(func(DataEvent) {}, func(ExitEvent) {})
	info, err := s.CreateSession(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	// A foreground job, a background job and one that ignores SIGHUP/SIGTERM.
	_ = s.Write(info.ID, "sleep 300 & (trap '' HUP TERM; sleep 301) & sleep 302\n")

	var pids []int
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		act := s.GetSessionActivity([]string{info.ID})
		if len(act) == 1 && act[0].Busy {
			procs, _ := listProcesses()
			s.mu.Lock()
			root := s.sessions[info.ID].cmd.Process.Pid
			s.mu.Unlock()
			pids = nil
			for _, p := range descendants(procs, root) {
				if strings.Contains(p.comm, "sleep") {
					pids = append(pids, p.pid)
				}
			}
			if len(pids) >= 3 {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(pids) < 3 {
		t.Fatalf("expected 3 sleep processes, found %v", pids)
	}
	if busy := s.BusySessions(); len(busy) != 1 || busy[0].Processes[0] == "" {
		t.Fatalf("busy = %+v", busy)
	}

	s.CloseSessions([]string{info.ID})
	time.Sleep(200 * time.Millisecond)
	for _, pid := range pids {
		if alive(pid) && !isZombie(pid) {
			t.Fatalf("process %d survived closing the terminal", pid)
		}
	}
	if len(s.GetSessionActivity(nil)) != 0 {
		t.Fatal("session should be gone")
	}
}

func isZombie(pid int) bool {
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err != nil || strings.HasPrefix(strings.TrimSpace(string(out)), "Z") || strings.TrimSpace(string(out)) == ""
}

func TestIdleShellIsNotBusy(t *testing.T) {
	isolateShell(t)
	s := NewService()
	s.setEmitters(func(DataEvent) {}, func(ExitEvent) {})
	info, err := s.CreateSession(t.TempDir(), 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseAll()
	// Login profiles may briefly run helpers (path_helper etc.), so wait for the
	// shell to settle instead of sampling once.
	var act []SessionActivity
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		act = s.GetSessionActivity([]string{info.ID})
		if len(act) == 1 && !act[0].Busy {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("idle shell reported busy: %+v", act)
}

// isolateShell makes CreateSession start a plain /bin/sh with an empty home, so the
// developer's own rc files (.zshrc, prompt plugins, version managers) cannot spawn
// helper processes that make the tests flaky.
func isolateShell(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	t.Setenv("ENV", "")
	t.Setenv("BASH_ENV", "")
}
