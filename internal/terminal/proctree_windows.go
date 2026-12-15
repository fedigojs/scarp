//go:build windows

package terminal

import (
	"sync"
	"time"
)

// processTree is a session's program together with its job object.
type processTree struct{ p *conPTY }

// terminateTrees gives each program grace to exit after its console was closed, then ends its
// whole job: the program and everything it started.
func terminateTrees(trees []processTree, grace time.Duration) {
	var wg sync.WaitGroup
	for _, t := range trees {
		if t.p == nil {
			continue
		}
		wg.Add(1)
		go func(p *conPTY) {
			defer wg.Done()
			p.waitExited(grace)
			p.killJob()
		}(t.p)
	}
	wg.Wait()
}

// runningChildren returns the names of the programs running under the shell with this pid.
func runningChildren(pid int) []string {
	names, _ := childProcessNames(pid)
	return names
}
