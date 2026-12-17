package main

import "sync"

// menuBarTray is the part of a system tray icon the menu bar switch needs.
type menuBarTray interface {
	Destroy()
}

// menuBarIconSwitch creates the menu bar icon when it should be shown and removes it when it
// should not. The status item is removed rather than hidden: a hidden one still has its
// per-display copies recomputed by macOS on every display or Spaces change.
type menuBarIconSwitch struct {
	mu      sync.Mutex
	factory func() menuBarTray
	shown   bool
	want    bool
	tray    menuBarTray
}

var menuBarIcon = &menuBarIconSwitch{}

// setFactory sets how the icon is made, and makes it if it was asked for before.
func (m *menuBarIconSwitch) setFactory(f func() menuBarTray) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.factory = f
	m.syncLocked()
}

// apply shows or removes the icon. Calls that change nothing do nothing.
func (m *menuBarIconSwitch) apply(show bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.want = show
	m.syncLocked()
}

func (m *menuBarIconSwitch) syncLocked() {
	if m.want == m.shown || m.factory == nil {
		return
	}
	if m.want {
		m.tray = m.factory()
		m.shown = true
		return
	}
	if m.tray != nil {
		m.tray.Destroy()
		m.tray = nil
	}
	m.shown = false
}
