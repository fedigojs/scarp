package terminal

import (
	"testing"
	"time"
)

// The marks arrive in reads of any size: a split in the middle of an OSC must not lose it.
func TestActivityFollowsMarksSplitAcrossReads(t *testing.T) {
	out := "prompt$ \x1b]133;C;cmdline_url=npm%20install%3B%20echo\x07added 12 packages\r\n" +
		"\x1b]9;4;1;40\x1b\\more\x1b]133;D;3\x07\x1b]133;A\x07"
	for split := 0; split <= len(out); split++ {
		var a activityScanner
		t0 := time.UnixMilli(1_000)
		a.feed([]byte(out[:split]), t0)
		a.feed([]byte(out[split:]), t0.Add(5*time.Second))
		st := a.snapshot()
		if st.Running || st.LastCommand != "npm install; echo" || st.LastExitCode != 3 {
			t.Fatalf("split at %d: %+v", split, st)
		}
		if st.ProgressState != 0 {
			t.Fatalf("split at %d: progress kept after the command ended: %+v", split, st)
		}
	}
}

func TestActivityRunningCommandAndProgress(t *testing.T) {
	var a activityScanner
	now := time.UnixMilli(10_000)
	if !a.feed([]byte("\x1b]133;C;cmdline_url=cargo build\x07"), now) {
		t.Fatal("command start not reported")
	}
	st := a.snapshot()
	if !st.Running || st.Command != "cargo build" || st.StartedAt != 10_000 {
		t.Fatalf("running: %+v", st)
	}
	a.feed([]byte("\x1b]9;4;1;250\x07"), now)
	if st := a.snapshot(); st.ProgressState != 1 || st.Progress != 100 {
		t.Fatalf("progress is clamped to 100: %+v", st)
	}
	if a.feed([]byte("\x1b]9;4;1;100\x07"), now) {
		t.Error("the same progress again is not a change")
	}
	a.feed([]byte("\x1b]9;4;0\x07"), now)
	if st := a.snapshot(); st.ProgressState != 0 {
		t.Fatalf("progress removed: %+v", st)
	}
}

// zsh and bash print D only after a command, but other prompts (or a second shell inside
// the terminal) can print D at an empty prompt: it must not invent a finished command.
func TestActivityEndWithoutStartChangesNothing(t *testing.T) {
	var a activityScanner
	if a.feed([]byte("\x1b]133;D;0\x07\x1b]133;A\x07"), time.Now()) {
		t.Fatal("end without a start reported a change")
	}
	if st := a.snapshot(); st.LastEndedAt != 0 {
		t.Fatalf("finished command invented: %+v", st)
	}
}

func TestActivityDropsOverlongUnterminatedOSC(t *testing.T) {
	var a activityScanner
	big := make([]byte, maxPendingOSC+10)
	for i := range big {
		big[i] = 'x'
	}
	a.feed(append([]byte("\x1b]0;"), big...), time.Now())
	if len(a.pending) != 0 {
		t.Fatalf("kept %d bytes of a title that never ends", len(a.pending))
	}
	a.feed([]byte("\x1b]133;C;cmdline_url=ls\x07"), time.Now())
	if !a.snapshot().Running {
		t.Fatal("marks after a dropped OSC are still read")
	}
}
