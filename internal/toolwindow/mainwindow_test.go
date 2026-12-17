package toolwindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Igor's setup: the MacBook screen is primary, a larger monitor sits above it (negative Y in
// screen coordinates).
var (
	macbook  = Frame{X: 0, Y: 25, W: 1512, H: 920}
	external = Frame{X: -300, Y: -1440, W: 2560, H: 1415}
)

func TestMainWindowReopensOnTheMonitorItWasOn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mainwindow.json")
	p := NewMainPlace(path)
	p.Start()
	onExternal := Frame{X: 100, Y: -1300, W: 1800, H: 1100}
	p.Close(MainSnapshot{Frame: onExternal})

	st, ok := NewMainPlace(path).Saved()
	if !ok {
		t.Fatal("place not remembered")
	}
	got := RestoreMainFrame(st, []Frame{macbook, external}, 920, 580)
	if got != onExternal {
		t.Fatalf("frame = %+v, want %+v (on the external monitor)", got, onExternal)
	}
}

func TestMainWindowFromUnpluggedMonitorOpensOnPrimaryScreen(t *testing.T) {
	st := MainState{Frame: Frame{X: 100, Y: -1300, W: 1800, H: 1100}}
	got := RestoreMainFrame(st, []Frame{macbook}, 920, 580)
	if !inside(got, macbook) {
		t.Fatalf("frame %+v is not on the MacBook screen %+v", got, macbook)
	}
	if got.W != 1512 || got.H != 920 {
		t.Fatalf("size = %dx%d, want it shrunk to the screen 1512x920", got.W, got.H)
	}
}

func TestMainWindowHalfOffScreenIsPulledIn(t *testing.T) {
	st := MainState{Frame: Frame{X: 1200, Y: 500, W: 1000, H: 700}}
	got := RestoreMainFrame(st, []Frame{macbook}, 920, 580)
	if !inside(got, macbook) || got.W != 1000 || got.H != 700 {
		t.Fatalf("frame = %+v, want the same size inside %+v", got, macbook)
	}
}

func TestMainWindowKeepsMinimumSizeUnlessScreenIsSmaller(t *testing.T) {
	got := RestoreMainFrame(MainState{Frame: Frame{X: 10, Y: 40, W: 300, H: 200}}, []Frame{macbook}, 920, 580)
	if got.W != 920 || got.H != 580 {
		t.Fatalf("size = %dx%d, want the minimum 920x580", got.W, got.H)
	}
	tiny := Frame{X: 0, Y: 0, W: 800, H: 500}
	got = RestoreMainFrame(MainState{Frame: Frame{X: 0, Y: 0, W: 1400, H: 880}}, []Frame{tiny}, 920, 580)
	if !inside(got, tiny) {
		t.Fatalf("frame %+v is larger than the screen %+v", got, tiny)
	}
}

func TestFullScreenAndZoomKeepTheNormalFrame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mainwindow.json")
	p := NewMainPlace(path)
	p.Start()
	normal := Frame{X: 100, Y: -1300, W: 1800, H: 1100}
	p.Observe(MainSnapshot{Frame: normal})
	// Full screen reports the whole monitor as the frame.
	p.Close(MainSnapshot{Frame: Frame{X: -300, Y: -1440, W: 2560, H: 1440}, Fullscreen: true})

	st, _ := NewMainPlace(path).Saved()
	if !st.Fullscreen || st.Frame != normal {
		t.Fatalf("saved %+v, want full screen with the normal frame %+v", st, normal)
	}

	p = NewMainPlace(path)
	p.Start()
	p.Close(MainSnapshot{Frame: Frame{X: -300, Y: -1415, W: 2560, H: 1415}, Maximised: true})
	st, _ = NewMainPlace(path).Saved()
	if !st.Maximised || st.Fullscreen || st.Frame != normal {
		t.Fatalf("saved %+v, want zoomed with the normal frame %+v", st, normal)
	}
}

func TestMovesWhileOpeningOrMinimisedAreNotRemembered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mainwindow.json")
	p := NewMainPlace(path)
	p.Start()
	want := Frame{X: 100, Y: -1300, W: 1800, H: 1100}
	p.Close(MainSnapshot{Frame: want})

	p = NewMainPlace(path)
	// The hidden window is created where the system puts it before it is moved into place.
	p.Observe(MainSnapshot{Frame: Frame{X: 56, Y: 45, W: 1800, H: 1100}})
	p.Flush()
	p.Start()
	p.Close(MainSnapshot{Frame: Frame{X: 700, Y: 900, W: 64, H: 64}, Minimised: true})

	if st, _ := NewMainPlace(path).Saved(); st.Frame != want {
		t.Fatalf("frame = %+v, want %+v kept", st.Frame, want)
	}
}

func TestBrokenPlaceFileMeansNoRememberedPlace(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"garbage": "{not json",
		"empty":   "",
		"zero":    `{"frame":{"x":10,"y":10,"w":0,"h":0}}`,
	} {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		// No remembered place: the window is created visible, never left hidden.
		if _, ok := NewMainPlace(path).Saved(); ok {
			t.Errorf("%s: a broken file gave a remembered place", name)
		}
	}
	if _, ok := NewMainPlace(filepath.Join(dir, "missing.json")).Saved(); ok {
		t.Error("a missing file gave a remembered place")
	}
}

func TestMainPlaceIsSavedSoonAfterMovingWithoutQuit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mainwindow.json")
	p := NewMainPlace(path)
	p.delay = 20 * time.Millisecond
	p.Start()
	want := Frame{X: 100, Y: -1300, W: 1800, H: 1100}
	p.Observe(MainSnapshot{Frame: Frame{X: 90, Y: -1290, W: 1800, H: 1100}})
	p.Observe(MainSnapshot{Frame: want})

	// Scarp killed without quitting: what was saved after the move is all there is.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if st, ok := NewMainPlace(path).Saved(); ok && st.Frame == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("place not saved after the window stopped moving")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temporary file left behind: %v", err)
	}
}

func inside(f, sc Frame) bool {
	return f.X >= sc.X && f.Y >= sc.Y && f.X+f.W <= sc.X+sc.W && f.Y+f.H <= sc.Y+sc.H
}
