package openwith

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

// A file double-clicked in Finder on a cold start arrives before the UI loads: it must wait
// for the UI instead of going out as an event nobody hears.
func TestFilesBeforeUIReadyWaitInQueue(t *testing.T) {
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "a.json"), filepath.Join(dir, "b.txt"), filepath.Join(dir, "c.md")
	s := NewService()
	var emitted [][]string
	SetHooks(s, func(p []string) { emitted = append(emitted, p) }, nil)

	Push(s, a)
	Push(s, b, a)
	if len(emitted) != 0 {
		t.Fatalf("emitted before the UI was ready: %v", emitted)
	}
	got := s.TakePending()
	if fmt.Sprint(got) != fmt.Sprint([]string{a, b}) {
		t.Fatalf("pending = %v", got)
	}
	if again := s.TakePending(); len(again) != 0 {
		t.Fatalf("queue not emptied: %v", again)
	}

	focused := 0
	SetHooks(s, func(p []string) { emitted = append(emitted, p) }, func() { focused++ })
	Push(s, c)
	if fmt.Sprint(emitted) != fmt.Sprint([][]string{{c}}) || focused != 1 {
		t.Fatalf("after ready: emitted %v, focused %d", emitted, focused)
	}
}

// A file pushed while the UI takes the queue must end up either in the queue it took or in an
// event after it: never in neither, never in both.
func TestNoFileLostAroundTakePending(t *testing.T) {
	dir := t.TempDir()
	name := func(i int) string { return filepath.Join(dir, fmt.Sprint(i)) }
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
				Push(s, name(i))
			}(i)
		}
		taken := s.TakePending()
		wg.Wait()

		mu.Lock()
		for _, x := range taken {
			seen[x]++
		}
		for i := 0; i < n; i++ {
			if c := seen[name(i)]; c != 1 {
				t.Fatalf("round %d: file %d delivered %d times", round, i, c)
			}
		}
		mu.Unlock()
	}
}

// `scarp notes.txt` run in another folder while Scarp runs: the file is that folder's, not the
// running Scarp's working folder.
func TestLaunchPathsResolveAgainstTheLaunchFolder(t *testing.T) {
	work := filepath.Join(t.TempDir(), "proj")
	abs := filepath.Join(t.TempDir(), "a.json")
	got := LaunchPaths([]string{"scarp.exe", "-psn_0_1", "notes.txt", abs, ""}, work)
	want := []string{filepath.Join(work, "notes.txt"), abs}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("paths = %v, want %v", got, want)
	}
}
