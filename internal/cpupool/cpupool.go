// Package cpupool limits how much CPU-heavy file work (project search, symbol indexing) runs at
// the same time across the whole app. Each search or index build still starts its own workers,
// but a worker takes a slot before it processes a file, so several projects indexing and
// searching at once share the same few cores instead of each taking all of them.
package cpupool

import (
	"context"
	"runtime"
)

// Size is the number of files processed at once across the app.
var Size = defaultSize()

func defaultSize() int {
	n := runtime.NumCPU()
	if n < 2 {
		n = 2
	}
	if n > 8 {
		n = 8
	}
	return n
}

var slots = make(chan struct{}, Size)

// Do runs fn while holding a slot. It returns ctx.Err() without running fn when ctx ends
// before a slot frees up.
func Do(ctx context.Context, fn func()) error {
	select {
	case slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-slots }()
	if err := ctx.Err(); err != nil {
		return err
	}
	fn()
	return nil
}
