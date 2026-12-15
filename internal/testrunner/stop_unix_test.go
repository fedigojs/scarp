//go:build !windows

package testrunner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Stop must kill the runner's whole process tree: test runners start workers that would keep
// running (and holding ports/DBs) after only the parent is killed.
func TestStopKillsRunnerChildren(t *testing.T) {
	root := t.TempDir()
	pidFile := filepath.Join(root, "child.pid")
	svc, evs := quietService()
	if err := svc.SaveTestCommands(root, []TestCommand{{Name: "slow", Command: "sleep 60 & echo $! > child.pid; wait"}}); err != nil {
		t.Fatal(err)
	}
	done := make(chan *TestRunSummary, 1)
	go func() {
		sum, _ := svc.RunSelected(RunSelectedRequest{WorkspaceRoot: root, Targets: []TestTarget{{ProjectID: "custom:cmd-1"}}})
		done <- sum
	}()
	var pid int
	for i := 0; i < 100 && pid == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		if b, err := os.ReadFile(pidFile); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
	}
	if pid == 0 {
		t.Fatalf("child never started: %+v", *evs)
	}
	svc.StopTestRun()
	select {
	case sum := <-done:
		if sum.Status != "stopped" {
			t.Fatalf("status %q", sum.Status)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run did not stop")
	}
	alive := true
	for i := 0; i < 40 && alive; i++ {
		alive = processRunning(pid)
		if alive {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if alive {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatal("runner's child process survived Stop")
	}
}

// processRunning reports whether pid exists and is not a zombie (a killed orphan stays a zombie
// until its new parent reaps it, and kill -0 still succeeds on it).
func processRunning(pid int) bool {
	if syscall.Kill(pid, 0) != nil {
		return false
	}
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return false
	}
	st := strings.TrimSpace(string(out))
	return st != "" && !strings.HasPrefix(st, "Z")
}
