package terminal

import (
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOutputBatcherKeepsOrderAndContent(t *testing.T) {
	var mu sync.Mutex
	var got strings.Builder
	sends := 0
	b := newOutputBatcher(func(chunk string) {
		mu.Lock()
		got.WriteString(chunk)
		sends++
		mu.Unlock()
	})
	var want strings.Builder
	for i := 0; i < 20000; i++ {
		line := strings.Repeat("x", i%7) + "ж\n"
		want.WriteString(line)
		b.write([]byte(line))
	}
	b.close()
	if got.String() != want.String() {
		t.Fatalf("output mismatch: got %d bytes, want %d", got.Len(), want.Len())
	}
	if sends > 200 {
		t.Fatalf("expected batched sends, got %d", sends)
	}
}

func TestReadLoopBatchesNoisyOutput(t *testing.T) {
	s := NewService()
	var mu sync.Mutex
	var total, events int
	done := make(chan struct{})
	s.setEmitters(func(ev DataEvent) {
		mu.Lock()
		total += len(ev.Data)
		events++
		mu.Unlock()
	}, func(ExitEvent) {
		mu.Lock()
		defer mu.Unlock()
		if total == 0 {
			t.Error("exit event arrived before output")
		}
		close(done)
	})
	cmd := exec.Command("seq", "1", "200000")
	proc, err := startPTY(cmd, 80, 24)
	if err != nil {
		t.Skipf("pty unavailable: %v", err)
	}
	started := time.Now()
	go s.readLoop(&ptySession{info: SessionInfo{ID: "t"}, proc: proc, program: cmd.Path})
	<-done
	elapsed := time.Since(started)
	// 200000 lines of `seq` output, with CRLF translation by the PTY.
	if total < 1_288_895 {
		t.Fatalf("lost output: %d bytes", total)
	}
	// Batching caps the UI at one event per flush delay (plus one per full 64 KB batch), however
	// slowly the output trickles in: a Windows pseudo console renders 200000 lines over tens of
	// seconds, a Unix PTY in about one. Unbatched, every read would be an event (~200000).
	limit := int(elapsed/outputFlushDelay) + total/outputFlushBytes + 20
	if events > limit {
		t.Fatalf("output was not batched: %d events in %v (at most %d expected)", events, elapsed, limit)
	}
}
