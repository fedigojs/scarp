package main

import (
	"net/url"

	"scarp/internal/toolwindow"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// wailsToolWindows opens tool windows (internal/toolwindow) as native Wails windows.
type wailsToolWindows struct {
	app  *application.App
	main *application.WebviewWindow
}

type wailsToolWindow struct{ w *application.WebviewWindow }

func (w wailsToolWindow) Show()  { w.w.Show() }
func (w wailsToolWindow) Focus() { w.w.Focus() }
func (w wailsToolWindow) Close() { w.w.Close() }
func (w wailsToolWindow) Frame() toolwindow.Frame {
	b := w.w.Bounds()
	return toolwindow.Frame{X: b.X, Y: b.Y, W: b.Width, H: b.Height}
}

// toolWindowOptions are the native options of a tool window showing tool (or the shared Tools
// Window) at frame.
func toolWindowOptions(tool string, f toolwindow.Frame) application.WebviewWindowOptions {
	return application.WebviewWindowOptions{
		Name:      "toolwindow-" + tool,
		Title:     "Scarp",
		Width:     f.W,
		Height:    f.H,
		MinWidth:  360,
		MinHeight: 200,
		// Placed with SetBounds below: the frame was read with Bounds, in the same coordinates.
		Hidden: true,
		// A plain window, also over a full-screen main window.
		Mac:              toolwindow.MacOptions(),
		BackgroundColour: application.NewRGB(14, 15, 18),
		URL:              "/?toolwindow=" + url.QueryEscape(tool),
	}
}

func (p *wailsToolWindows) NewWindow(tool string, f toolwindow.Frame, onClosing func() bool) toolwindow.Window {
	win := p.app.Window.NewWithOptions(toolWindowOptions(tool, f))
	win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !onClosing() {
			e.Cancel()
		}
	})
	win.SetBounds(application.Rect{X: f.X, Y: f.Y, Width: f.W, Height: f.H})
	return wailsToolWindow{w: win}
}

func (p *wailsToolWindows) WorkAreas() []toolwindow.Frame {
	var out []toolwindow.Frame
	for _, sc := range p.app.Screen.GetAll() {
		if sc == nil {
			continue
		}
		f := toolwindow.Frame{X: sc.WorkArea.X, Y: sc.WorkArea.Y, W: sc.WorkArea.Width, H: sc.WorkArea.Height}
		if sc.IsPrimary {
			out = append([]toolwindow.Frame{f}, out...)
		} else {
			out = append(out, f)
		}
	}
	return out
}

func (p *wailsToolWindows) MainFrame() (toolwindow.Frame, bool) {
	if p.main == nil || p.main.IsMinimised() {
		return toolwindow.Frame{}, false
	}
	b := p.main.Bounds()
	return toolwindow.Frame{X: b.X, Y: b.Y, W: b.Width, H: b.Height}, b.Width > 0 && b.Height > 0
}

func (p *wailsToolWindows) Emit(name string, data any) { p.app.Event.Emit(name, data) }

func (p *wailsToolWindows) FocusMain() {
	if p.main == nil {
		return
	}
	if p.main.IsMinimised() {
		p.main.UnMinimise()
	}
	p.main.Show()
	p.main.Focus()
}
