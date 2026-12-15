package applog

import (
	"context"
	"time"
)

// WatchMainThread pings the native UI thread every `every` through invoke (which must run fn on
// that thread) and calls report when a ping waited longer than threshold. The web view only sees
// its own stalls; this catches the app's main thread being stuck (menus, dialogs, window work
// done there). Only one ping is in flight at a time, so a stuck thread doesn't pile them up.
func WatchMainThread(ctx context.Context, invoke func(func()), every, threshold time.Duration, report func(time.Duration)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		start := time.Now()
		done := make(chan struct{})
		invoke(func() { close(done) })
		select {
		case <-ctx.Done():
			return
		case <-done:
		}
		if waited := time.Since(start); waited >= threshold {
			report(waited)
		}
	}
}
