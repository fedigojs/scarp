package main

import (
	"sync"
	"time"

	"scarp/internal/toolwindow"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Main window size limits (also its WebviewWindowOptions).
const (
	mainMinWidth  = 920
	mainMinHeight = 580
)

// observeDelay: how long the main window must stay still before its place is taken.
const observeDelay = 250 * time.Millisecond

// mainWindowSize is the size the main window is created with: the remembered one, so placing
// it later doesn't resize it (a macOS resize keeps the bottom edge and would move the top).
func mainWindowSize(place *toolwindow.MainPlace) (w, h int, hidden bool) {
	st, ok := place.Saved()
	if !ok {
		return 1400, 880, false
	}
	return max(st.Frame.W, mainMinWidth), max(st.Frame.H, mainMinHeight), true
}

// placeMainWindow puts a main window created hidden (a remembered place exists) where it was
// last time, then shows it, and from then on remembers where the user moves it. The screens
// are known only once the app has started.
func placeMainWindow(app *application.App, win *application.WebviewWindow, place *toolwindow.MainPlace, hidden bool) {
	snapshot := func() toolwindow.MainSnapshot {
		b := win.Bounds()
		return toolwindow.MainSnapshot{
			Frame:      toolwindow.Frame{X: b.X, Y: b.Y, W: b.Width, H: b.Height},
			Minimised:  win.IsMinimised(),
			Maximised:  win.IsMaximised(),
			Fullscreen: win.IsFullscreen(),
		}
	}
	// Dragging or resizing the window sends these events many times a second, and a snapshot
	// asks the UI thread four times: take one when the window has been still for a moment.
	var mu sync.Mutex
	var pending *time.Timer
	observeLater := func() {
		mu.Lock()
		defer mu.Unlock()
		if pending != nil {
			pending.Stop()
		}
		pending = time.AfterFunc(observeDelay, func() { place.Observe(snapshot()) })
	}
	for _, ev := range []events.WindowEventType{
		events.Common.WindowDidMove, events.Common.WindowDidResize,
		events.Common.WindowMaximise, events.Common.WindowUnMaximise,
		events.Common.WindowFullscreen, events.Common.WindowUnFullscreen,
	} {
		win.OnWindowEvent(ev, func(_ *application.WindowEvent) { observeLater() })
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(_ *application.ApplicationEvent) {
		go func() {
			defer place.Start()
			if !hidden {
				return
			}
			// Whatever goes wrong below, the window must not stay hidden.
			defer win.Show()
			st, _ := place.Saved()
			screens := waitForScreens(app)
			if len(screens) == 0 {
				return // can't tell whether the remembered place is on a screen: system default
			}
			f := toolwindow.RestoreMainFrame(st, screens, mainMinWidth, mainMinHeight)
			win.SetSize(f.W, f.H)
			win.SetPosition(f.X, f.Y)
			win.Show()
			switch {
			case st.Fullscreen:
				win.Fullscreen()
			case st.Maximised:
				win.Maximise()
			}
		}()
	})
}

// waitForScreens lists the screens' work areas, the primary first. The list is filled when the
// app finishes launching, possibly just after ApplicationStarted listeners run.
func waitForScreens(app *application.App) []toolwindow.Frame {
	p := &wailsToolWindows{app: app}
	for range 20 {
		if areas := p.WorkAreas(); len(areas) > 0 {
			return areas
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}
