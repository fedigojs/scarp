//go:build !windows

package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The shutdown can take longer than any fixed delay (stopping terminals, language servers), so
// the new version must wait for the old process itself.
func TestRelaunchWaitsForTheOldProcessToExit(t *testing.T) {
	old := exec.Command("sleep", "60")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = old.Process.Kill() })

	marker := filepath.Join(t.TempDir(), `new "$HOME" version`)
	cmd := runAfterExit(old.Process.Pid, "touch", marker)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	time.Sleep(1500 * time.Millisecond)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("new version started while the old process was alive")
	}
	_ = old.Process.Kill()
	_ = old.Wait()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("new version did not start after the old one exited: %v", err)
	}
}
