package main

import "testing"

type fakeTray struct{ destroyed *int }

func (f fakeTray) Destroy() { *f.destroyed++ }

// Saving any setting calls apply again; the icon must not be recreated each time (a second
// status item would appear) and turning it off must really remove it.
func TestMenuBarIconSwitch(t *testing.T) {
	created, destroyed := 0, 0
	m := &menuBarIconSwitch{}
	m.apply(true) // the settings are read before the tray can be made
	if created != 0 {
		t.Fatal("made an icon before it could be built")
	}
	m.setFactory(func() menuBarTray { created++; return fakeTray{&destroyed} })
	if created != 1 {
		t.Fatalf("created %d icons on start, want 1", created)
	}
	m.apply(true)
	m.apply(true)
	if created != 1 {
		t.Fatalf("saving settings created %d icons, want 1", created)
	}
	m.apply(false)
	m.apply(false)
	if destroyed != 1 {
		t.Fatalf("turning the icon off destroyed %d icons, want 1", destroyed)
	}
	m.apply(true)
	if created != 2 {
		t.Fatalf("turning it back on created %d icons in all, want 2", created)
	}
}

func TestMenuBarIconStartsHidden(t *testing.T) {
	created := 0
	m := &menuBarIconSwitch{}
	m.apply(false)
	m.setFactory(func() menuBarTray { created++; return fakeTray{new(int)} })
	if created != 0 {
		t.Fatal("made the icon although it is turned off")
	}
}
