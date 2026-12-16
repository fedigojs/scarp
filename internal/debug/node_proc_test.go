//go:build !windows

package debug

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"scarp/internal/tools"
)

// running reports whether pid is a live process (an exited one waiting to be reaped is not).
func running(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

// Stop must stop everything the debugged program started (a dev server, a test runner's
// workers), not only node itself: those used to keep running in the background.
func TestStopDebugKillsProcessesTheProgramStarted(t *testing.T) {
	if tools.FindBinary("node") == "" {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "spawner.js")
	src := `const { spawn } = require("node:child_process");
const fs = require("node:fs");
const child = spawn(process.execPath, ["-e", "setInterval(() => {}, 1000)"], { stdio: "ignore" });
fs.writeFileSync(__dirname + "/child.pid", String(child.pid));
console.log("spawned");
`
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan DebugEvent, 4)
	svc := NewService()
	svc.emitEvt = func(ev DebugEvent) {
		if ev.Type == "stopped" {
			stopped <- ev
		}
	}
	defer svc.StopDebug()
	if _, err := svc.StartDebug(DebugLaunchRequest{
		WorkspaceRoot: dir,
		FilePath:      script,
		Language:      "javascript",
		Mode:          "debug",
		Breakpoints:   map[string][]int{script: {5}},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("never stopped at the breakpoint")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if !running(pid) {
		t.Fatalf("child %d is not running before Stop", pid)
	}

	svc.StopDebug()
	deadline := time.Now().Add(5 * time.Second)
	for running(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("child process %d is still running after Stop", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
