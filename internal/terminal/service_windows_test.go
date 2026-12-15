//go:build windows

package terminal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"scarp/internal/trust"
)

func cmdExe(t *testing.T) string {
	t.Helper()
	p := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	if _, err := os.Stat(p); err != nil {
		t.Skipf("cmd.exe not found: %v", err)
	}
	return p
}

// newCmdService returns a service whose terminals run cmd.exe, plus channels with the output
// and exit events.
func newCmdService(t *testing.T) (*Service, chan string, chan ExitEvent) {
	t.Helper()
	shell := cmdExe(t)
	s := NewService()
	SetShellPreference(s, func() string { return shell })
	out := make(chan string, 256)
	exits := make(chan ExitEvent, 8)
	s.setEmitters(func(ev DataEvent) { out <- ev.Data }, func(ev ExitEvent) { exits <- ev })
	t.Cleanup(s.CloseAll)
	return s, out, exits
}

func waitOutput(t *testing.T, out chan string, want string) {
	t.Helper()
	var acc strings.Builder
	deadline := time.After(10 * time.Second)
	for {
		select {
		case chunk := <-out:
			acc.WriteString(chunk)
			if strings.Contains(acc.String(), want) {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for %q; received: %q", want, acc.String())
		}
	}
}

func TestWindowsTerminalRoundTrip(t *testing.T) {
	dir := t.TempDir() // before the service: cleanups run last-first, so CloseAll runs before RemoveAll
	s, out, _ := newCmdService(t)
	info, err := s.CreateSession(dir, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := s.Resize(info.ID, 120, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if err := s.Write(info.ID, "echo SCARP_%OS%_OK\r"); err != nil {
		t.Fatal(err)
	}
	waitOutput(t, out, "SCARP_Windows_NT_OK")
}

// A pseudo console keeps its output open after the shell exits, so without closing it the
// session never ends and the tab hangs on a dead shell.
func TestWindowsShellExitEndsSession(t *testing.T) {
	dir := t.TempDir()
	s, _, exits := newCmdService(t)
	info, err := s.CreateSession(dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Write(info.ID, "exit 7\r")
	select {
	case ev := <-exits:
		if ev.SessionID != info.ID || ev.ExitCode != 7 {
			t.Fatalf("exit event = %+v, want session %s with code 7", ev, info.ID)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("session did not end after the shell exited")
	}
	if len(s.GetSessionActivity(nil)) != 0 {
		t.Fatal("session should be gone")
	}
}

func TestWindowsRunSessionKeepsQuotesAndExitCode(t *testing.T) {
	trust.UseInMemoryForTests(t)
	dir := t.TempDir()
	if err := trust.Shared().SetTrusted(dir, true); err != nil {
		t.Fatal(err)
	}
	s, out, exits := newCmdService(t)
	info, err := s.CreateRunSession(dir, `echo "quoted arg" & exit 3`, map[string]string{"SCARP_X": "1"}, 80, 24)
	if err != nil {
		t.Fatalf("CreateRunSession: %v", err)
	}
	waitOutput(t, out, `"quoted arg"`)
	select {
	case ev := <-exits:
		if ev.SessionID != info.ID || ev.ExitCode != 3 {
			t.Fatalf("exit event = %+v, want code 3", ev)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run session did not end")
	}
}

// Closing a terminal must stop what runs in it (dev servers, watchers), not only the shell.
func TestWindowsCloseSessionStopsChildProcesses(t *testing.T) {
	dir := t.TempDir()
	s, _, _ := newCmdService(t)
	info, err := s.CreateSession(dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Write(info.ID, "ping -n 300 127.0.0.1\r")

	var busy []SessionActivity
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		busy = s.BusySessions()
		if len(busy) == 1 && len(busy[0].Processes) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(busy) != 1 || !strings.EqualFold(busy[0].Processes[0], "PING") {
		t.Fatalf("busy = %+v, want ping running", busy)
	}
	s.mu.Lock()
	root := s.sessions[info.ID].proc.Pid()
	s.mu.Unlock()
	var pingPid uint32
	for _, p := range snapshotPids(t) {
		if int(p.ppid) == root && strings.EqualFold(p.name, "PING.EXE") {
			pingPid = p.pid
		}
	}
	if pingPid == 0 {
		t.Fatal("ping process not found")
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pingPid)
	if err != nil {
		t.Fatalf("open ping: %v", err)
	}
	defer func() { _ = windows.CloseHandle(h) }()

	s.CloseSessions([]string{info.ID})
	if ev, _ := windows.WaitForSingleObject(h, 0); ev != windows.WAIT_OBJECT_0 {
		t.Fatal("ping still running after CloseSessions returned")
	}
	// CloseSessions waits until the processes are gone, so the folder they ran in is free
	// (closing a project and then deleting or moving its folder must work).
	if err := os.RemoveAll(dir); err != nil {
		t.Fatalf("folder still in use after closing the terminal: %v", err)
	}
}

type pidEntry struct {
	pid, ppid uint32
	name      string
}

func snapshotPids(t *testing.T) []pidEntry {
	t.Helper()
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	var out []pidEntry
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out = append(out, pidEntry{e.ProcessID, e.ParentProcessID, windows.UTF16ToString(e.ExeFile[:])})
	}
	return out
}

// Path and PATH are one variable on Windows: a duplicate must replace, not add, or the
// program sees whichever comes first.
func TestEnvironmentBlockLaterEntryWins(t *testing.T) {
	block, err := environmentBlock([]string{"Path=C:\\old", "TERM=dumb", "PATH=C:\\new", "TERM=xterm-256color", "=C:=C:\\x"})
	if err != nil {
		t.Fatal(err)
	}
	var vars []string
	for start, i := 0, 0; i < len(block); i++ {
		if block[i] == 0 {
			if i == start {
				break
			}
			vars = append(vars, windows.UTF16ToString(block[start:i]))
			start = i + 1
		}
	}
	joined := strings.Join(vars, "|")
	for _, want := range []string{"PATH=C:\\new", "TERM=xterm-256color", "=C:=C:\\x"} {
		if !strings.Contains(joined, want) {
			t.Errorf("block %q lacks %q", joined, want)
		}
	}
	for _, gone := range []string{"C:\\old", "TERM=dumb"} {
		if strings.Contains(joined, gone) {
			t.Errorf("block %q still has %q", joined, gone)
		}
	}
}
