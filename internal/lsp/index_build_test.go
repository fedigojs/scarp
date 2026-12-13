package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Cmd+Click while the background index is still building used to start a second full build of
// the same project (twice the CPU and memory). The second caller must wait for the first build.
func TestIndexBuildJoinsRunningBuild(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 20; i++ {
		src := fmt.Sprintf("package p\n\nfunc F%d() {}\n", i)
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.go", i)), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	idx := newWorkspaceIndex(root)

	var finished atomic.Int32
	var second sync.WaitGroup
	var started sync.Once
	var secondStats IndexStats
	emit := func(ev IndexProgressEvent) {
		if ev.Finished {
			finished.Add(1)
			return
		}
		// While the first build runs, a second caller asks for the index.
		started.Do(func() {
			second.Add(1)
			go func() {
				defer second.Done()
				secondStats = idx.build(func(ev IndexProgressEvent) {
					if ev.Finished {
						finished.Add(1)
					}
				})
			}()
			time.Sleep(100 * time.Millisecond)
		})
	}
	first := idx.build(emit)
	second.Wait()

	if n := finished.Load(); n != 1 {
		t.Fatalf("index was built %d times, want 1", n)
	}
	if secondStats.Symbols != first.Symbols || first.Symbols == 0 {
		t.Fatalf("second caller got %+v, first %+v", secondStats, first)
	}
}
