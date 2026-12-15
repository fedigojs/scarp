package cpupool

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Several searches/index builds running at once must never process more than Size files
// at the same moment in total.
func TestDoLimitsConcurrencyAcrossCallers(t *testing.T) {
	var running, peak atomic.Int64
	var wg sync.WaitGroup
	for caller := 0; caller < 4; caller++ {
		for w := 0; w < Size; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 5; i++ {
					_ = Do(context.Background(), func() {
						n := running.Add(1)
						for {
							p := peak.Load()
							if n <= p || peak.CompareAndSwap(p, n) {
								break
							}
						}
						time.Sleep(time.Millisecond)
						running.Add(-1)
					})
				}
			}()
		}
	}
	wg.Wait()
	if got := peak.Load(); got > int64(Size) {
		t.Fatalf("peak concurrency %d exceeds pool size %d", got, Size)
	}
}

// A cancelled caller waiting for a slot gives up instead of queueing work nobody wants.
func TestDoReturnsWhenContextEndsWhileWaiting(t *testing.T) {
	release := make(chan struct{})
	var held sync.WaitGroup
	for i := 0; i < Size; i++ {
		held.Add(1)
		go func() { _ = Do(context.Background(), func() { held.Done(); <-release }) }()
	}
	held.Wait()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	ran := false
	err := Do(ctx, func() { ran = true })
	if err == nil || ran {
		t.Fatalf("Do ran fn on a cancelled context (err=%v)", err)
	}
}

func TestSizeLeavesCPUForTheUI(t *testing.T) {
	for _, tc := range []struct{ cpus, want int }{
		{1, 1}, {2, 1}, {4, 3}, {8, 6}, {12, 8}, {64, 8},
	} {
		if got := sizeFor(tc.cpus); got != tc.want {
			t.Errorf("sizeFor(%d) = %d, want %d", tc.cpus, got, tc.want)
		}
	}
}
