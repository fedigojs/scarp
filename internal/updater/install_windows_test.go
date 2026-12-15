//go:build windows

package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The Windows update relies on renaming the exe while it runs (overwriting or deleting it is
// refused). Check that with a real running program.
func TestReplaceRunningExeWhileItRuns(t *testing.T) {
	src := filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE")
	dir := t.TempDir()
	exe := filepath.Join(dir, "scarp.exe")
	if err := copyFile(src, exe); err != nil {
		t.Skipf("no ping to run: %v", err)
	}
	cmd := exec.Command(exe, "-n", "30", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	newExe := filepath.Join(t.TempDir(), "new.exe")
	if err := os.WriteFile(newExe, []byte("new build"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replaceRunningExe(exe, newExe); err != nil {
		t.Fatalf("replace while running: %v", err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "new build" {
		t.Fatalf("exe = %q", got)
	}
	// The moved-aside exe is still running, so it can't be deleted yet; that must not fail.
	removeReplacedExe(exe)
}
