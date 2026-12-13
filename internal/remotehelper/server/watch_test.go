package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"scarp/internal/remotehelper/protocol"
)

// A file created right after the workspace opened in polling mode must be reported.
// The polling baseline used to be taken inside the polling goroutine, so when that
// goroutine started late the new file was already part of the baseline and no
// watch/changes event was ever sent (flaky TestWatchPollingFallback on macOS).
func TestPollingReportsChangesMadeRightAfterStart(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Hold the polling goroutine back until the client has changed the workspace,
	// which is the order a slow scheduler produces.
	release := make(chan struct{})
	testHookPollLoopStart = func() { <-release }
	t.Cleanup(func() { testHookPollLoopStart = nil })

	events := make(chan protocol.WatchChangeEvent, 16)
	ws := newWorkspaceIndex("ws-test", root, true)
	w := newWorkspaceWatcher(ws, 1, 20*time.Millisecond, func(n protocol.WatchChangesNotification) {
		for _, ev := range n.Events {
			events <- ev
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); w.stop() })

	w.startPolling(ctx, "test")
	if err := os.WriteFile(filepath.Join(root, "sub", "created.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	close(release)

	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.RelPath == "sub/created.txt" && ev.Kind == "created" {
				return
			}
		case <-deadline:
			t.Fatal("file created right after polling started was never reported")
		}
	}
}
