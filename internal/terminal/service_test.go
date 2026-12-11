package terminal

import (
	"strings"
	"testing"
	"time"
)

func TestTerminalSessionRoundTrip(t *testing.T) {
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
