package keyringerr

import (
	"errors"
	"strings"
	"testing"
)

// What go-keyring returns on Linux when gnome-keyring runs but its login keyring was not
// unlocked at sign-in (common under a window manager without a display manager).
var errLocked = errors.New("failed to unlock correct collection '/org/freedesktop/secrets/aliases/default'")

func TestWrapExplainsALockedLinuxKeyring(t *testing.T) {
	got := wrap("linux", errLocked).Error()
	if !strings.Contains(got, "keyring is locked or not running") {
		t.Errorf("no explanation: %q", got)
	}
	if !strings.Contains(got, errLocked.Error()) {
		t.Errorf("the original error is lost: %q", got)
	}
	if wrap("linux", errors.New("The name org.freedesktop.secrets was not provided by any .service files")).Error() == "" {
		t.Error("empty")
	}
}

func TestWrapLeavesOtherErrorsAlone(t *testing.T) {
	if got := wrap("darwin", errLocked); !errors.Is(got, errLocked) {
		t.Errorf("macOS error rewritten: %v", got)
	}
	other := errors.New("disk full")
	if got := wrap("linux", other); !errors.Is(got, other) {
		t.Errorf("unrelated error rewritten: %v", got)
	}
	if wrap("linux", nil) != nil {
		t.Error("nil became an error")
	}
}
