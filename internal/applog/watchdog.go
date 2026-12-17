package applog

import (
	"context"
	"time"
)

// maxReportedStall: a longer wait is the computer sleeping, not the app stuck.
const maxReportedStall = 2 * time.Minute

// WatchMainThread pings the native UI thread every `every` through invoke (which must run fn on
// that thread) and calls report when a ping waited longer than threshold. The web view only sees
// its own stalls; this catches the app's main thread being stuck (menus, dialogs, window work
// done there). Only one ping is in flight at a time, so a stuck thread doesn't pile them up.
//
// active (nil = always) tells whether the app is in front. Behind other apps macOS slows an
// idle app down on purpose (App Nap), so a late ping then says nothing about Scarp being stuck:
// only pings that started and ended while the app was active are reported.
func WatchMainThread(ctx context.Context, invoke func(func()), every, threshold time.Duration, active func() bool, report func(time.Duration)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		wasActive := active == nil || active()
		start := time.Now()
		done := make(chan struct{})
		invoke(func() { close(done) })
		select {
		case <-ctx.Done():
			return
		case <-done:
		}
		waited := time.Since(start)
		if waited < threshold || waited > maxReportedStall {
			continue
		}
		if wasActive && (active == nil || active()) {
			report(waited)
		}
	}
}
