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
