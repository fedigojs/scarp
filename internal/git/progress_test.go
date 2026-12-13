package git

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"scarp/internal/trust"
)

func TestParseProgressLine(t *testing.T) {
	cases := []struct {
		line    string
		phase   string
		remote  bool
		percent int
		ok      bool
	}{
		{"Enumerating objects: 5, done.", PhaseEnumerating, false, 100, true},
		{"Counting objects:  40% (2/5)", PhaseCounting, false, 40, true},
		{"Compressing objects: 100% (3/3), done.", PhaseCompressing, false, 100, true},
		{"Writing objects:   7% (1/14), 1.20 MiB | 2.00 MiB/s", PhaseWriting, false, 7, true},
		{"remote: Resolving deltas:  50% (1/2)", PhaseResolving, true, 50, true},
		{"remote: Counting objects: 100% (9/9), done.", PhaseCounting, true, 100, true},
		{"Receiving objects:  88% (88/100)", PhaseReceiving, false, 88, true},
		{"remote: Create a pull request for 'x' on GitHub by visiting:", "", false, 0, false},
		{"To github.com:me/repo.git", "", false, 0, false},
		{"ok  \tscarp/internal/git\t3.1s", "", false, 0, false},
	}
	for _, c := range cases {
		ev, ok := parseProgressLine(c.line)
		if ok != c.ok {
			t.Fatalf("%q: ok=%v, want %v", c.line, ok, c.ok)
		}
		if !ok {
			continue
		}
		if ev.Phase != c.phase || ev.Remote != c.remote || ev.Percent != c.percent {
			t.Fatalf("%q: got %+v, want phase=%s remote=%v percent=%d", c.line, ev, c.phase, c.remote, c.percent)
		}
	}
}

func TestStripProgressKeepsTheRealMessages(t *testing.T) {
	in := "Enumerating objects: 5, done.\n" +
		"Counting objects:  20% (1/5)\rCounting objects: 100% (5/5), done.\n" +
		"Writing objects: 100% (3/3), 280 bytes | 280.00 KiB/s, done.\n" +
		"remote: Resolving deltas: 100% (1/1), done.\n" +
		"To /tmp/remote.git\n" +
		" ! [rejected]        main -> main (fetch first)\n"
	want := "To /tmp/remote.git\n ! [rejected]        main -> main (fetch first)\n"
	if got := stripProgress(in); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestWithProgressFlag(t *testing.T) {
	got := withProgressFlag([]string{"-c", "a=b", "push", "-u", "origin", "main"})
	want := []string{"-c", "a=b", "push", "--progress", "-u", "origin", "main"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

type progressRecorder struct {
	mu     sync.Mutex
	events []ProgressEvent
}

func (r *progressRecorder) add(ev ProgressEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
}

func (r *progressRecorder) list() []ProgressEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ProgressEvent(nil), r.events...)
}

func TestProgressWriterHookThenTransfer(t *testing.T) {
	rec := &progressRecorder{}
	w := newProgressWriter(rec.add, "/repo", "push", true)
	_, _ = w.Write([]byte("\x1b[32mlint ok\x1b[0m\nrunning tests"))
	_, _ = w.Write([]byte("...\nWriting objects:  50% (1/2)\rWriting objects: 100% (2/2), done.\n"))
	_, _ = w.Write([]byte("hook-like line after transfer\n"))

	evs := rec.list()
	var got []string
	for _, ev := range evs {
		if ev.Root != "/repo" || ev.Op != "push" {
			t.Fatalf("event without root/op: %+v", ev)
		}
		got = append(got, ev.Phase+":"+ev.Detail)
	}
	want := []string{"hook:", "hook:lint ok", "writing:", "writing:"}
	// The hook's second line may be throttled away; everything else must be there in order.
	if len(got) == 5 {
		want = []string{"hook:", "hook:lint ok", "hook:running tests...", "writing:", "writing:"}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if last := evs[len(evs)-1]; last.Percent != 100 {
		t.Fatalf("last event should be 100%%, got %+v", last)
	}
}

func writeHook(t *testing.T, dir, script string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pre-push"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A push reports the pre-push hook first and then git's own progress; its result and the Git
// console read the same as without progress.
func TestPushReportsHookAndTransferProgress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	trusted := trust.UseInMemoryForTests(t)
	repo, _, _ := pushedPair(t)
	if err := trusted.SetTrusted(repo, true); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "config", "core.hooksPath", ".hooks")
	writeHook(t, filepath.Join(repo, ".hooks"), `echo "checking before push" >&2`)
	if !hasPrePushHook(t.Context(), repo) {
		t.Fatal("pre-push hook in core.hooksPath not found")
	}
	commitFile(t, repo, "next.txt", "next\n", "next")

	rec := &progressRecorder{}
	SetProgressEmitter(rec.add)
	t.Cleanup(func() { SetProgressEmitter(nil) })

	out, err := NewService().PushBranch(repo, "main", "origin", "main", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Writing objects") || strings.Contains(out, "\r") {
		t.Fatalf("progress leaked into the result: %q", out)
	}
	evs := rec.list()
	if len(evs) < 2 || evs[0].Phase != PhaseHook || evs[0].Op != "push" {
		t.Fatalf("first event should be the hook: %+v", evs)
	}
	sawHookLine, sawTransfer := false, false
	for _, ev := range evs {
		if ev.Phase == PhaseHook && ev.Detail == "checking before push" {
			sawHookLine = true
		}
		if ev.Phase == PhaseWriting || ev.Phase == PhaseEnumerating {
			sawTransfer = true
		}
	}
	if !sawHookLine || !sawTransfer {
		t.Fatalf("want the hook's output and transfer progress, got %+v", evs)
	}
	for _, e := range NewService().GetConsoleLog() {
		if strings.Contains(e.Command, "--progress") || strings.Contains(e.Stderr, "Writing objects") {
			t.Fatalf("progress leaked into the Git console: %+v", e)
		}
	}
}

// Untrusted repositories run with hooks switched off: no hook phase then.
func TestNoHookPhaseInUntrustedRepo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	trusted := trust.UseInMemoryForTests(t)
	repo, _, _ := pushedPair(t)
	writeHook(t, filepath.Join(repo, ".git", "hooks"), "exit 0")
	if hasPrePushHook(t.Context(), repo) {
		t.Fatal("an untrusted repository's hook must not count")
	}
	if err := trusted.SetTrusted(repo, true); err != nil {
		t.Fatal(err)
	}
	if !hasPrePushHook(t.Context(), repo) {
		t.Fatal("the hook of a trusted repository must count")
	}
}
