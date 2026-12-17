package openwith

import (
	"fmt"
	"sync"
	"testing"
)

// A file double-clicked in Finder on a cold start arrives before the UI loads: it must wait
// for the UI instead of going out as an event nobody hears.
func TestFilesBeforeUIReadyWaitInQueue(t *testing.T) {
	s := NewService()
	var emitted [][]string
	SetHooks(s, func(p []string) { emitted = append(emitted, p) }, nil)

	Push(s, "/tmp/a.json")
	Push(s, "/tmp/b.txt", "/tmp/a.json")
	if len(emitted) != 0 {
		t.Fatalf("emitted before the UI was ready: %v", emitted)
	}
	got := s.TakePending()
	if fmt.Sprint(got) != "[/tmp/a.json /tmp/b.txt]" {
		t.Fatalf("pending = %v", got)
	}
	if again := s.TakePending(); len(again) != 0 {
		t.Fatalf("queue not emptied: %v", again)
	}

	focused := 0
	SetHooks(s, func(p []string) { emitted = append(emitted, p) }, func() { focused++ })
	Push(s, "/tmp/c.md")
	if fmt.Sprint(emitted) != "[[/tmp/c.md]]" || focused != 1 {
		t.Fatalf("after ready: emitted %v, focused %d", emitted, focused)
	}
}

// A file pushed while the UI takes the queue must end up either in the queue it took or in an
// event after it: never in neither, never in both.
func TestNoFileLostAroundTakePending(t *testing.T) {
	for round := 0; round < 50; round++ {
		s := NewService()
		var mu sync.Mutex
		seen := map[string]int{}
		SetHooks(s, func(p []string) {
			mu.Lock()
			for _, x := range p {
				seen[x]++
			}
			mu.Unlock()
		}, nil)

		var wg sync.WaitGroup
		const n = 40
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				Push(s, fmt.Sprintf("/f/%d", i))
			}(i)
		}
		taken := s.TakePending()
		wg.Wait()

		mu.Lock()
		for _, x := range taken {
			seen[x]++
		}
		for i := 0; i < n; i++ {
			if c := seen[fmt.Sprintf("/f/%d", i)]; c != 1 {
				t.Fatalf("round %d: /f/%d delivered %d times", round, i, c)
			}
		}
		mu.Unlock()
	}
}
