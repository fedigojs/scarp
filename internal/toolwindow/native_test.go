package toolwindow

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// With the main window in full screen on macOS, a tool window opened as a full-screen Space of
// its own: it must open as a plain window over the main one.
func TestToolWindowsDoNotOpenFullScreen(t *testing.T) {
	b := MacOptions().CollectionBehavior
	if b&application.MacWindowCollectionBehaviorFullScreenAuxiliary == 0 {
		t.Errorf("collection behavior %d lacks FullScreenAuxiliary", b)
	}
	if b == application.MacWindowCollectionBehaviorDefault ||
		b&application.MacWindowCollectionBehaviorFullScreenPrimary != 0 {
		t.Errorf("collection behavior %d makes it a full-screen window", b)
	}
}
