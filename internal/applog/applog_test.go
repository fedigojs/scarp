package applog

import (
	"archive/zip"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// The log must stay within its size budget however long the app runs: a few files of MaxBytes,
// the newest lines in scarp.log.
func TestRotationKeepsSizeBounded(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, Options{MaxBytes: 400, Keep: 3})
	for i := range 200 {
		l.Log(LevelInfo, "test", fmt.Sprintf("line %03d", i))
	}
	l.Flush()

	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		st, _ := os.Stat(filepath.Join(dir, e.Name()))
		if st.Size() > 400 {
			t.Errorf("%s is %d bytes, over the 400 byte limit", e.Name(), st.Size())
		}
	}
	sort.Strings(names)
	if want := []string{"scarp.log", "scarp.log.1", "scarp.log.2"}; strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("files = %v, want %v", names, want)
	}
	if !strings.Contains(readLog(t, filepath.Join(dir, "scarp.log")), "line 199") {
		t.Error("newest line is not in scarp.log")
	}
	if strings.Contains(readLog(t, filepath.Join(dir, "scarp.log.2")), "line 000") {
		t.Error("oldest lines were never dropped")
	}
}

// A restart must continue the existing file and still respect the limit.
func TestRotationAfterRestart(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(strings.Repeat("x", 390)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := New(dir, Options{MaxBytes: 400, Keep: 2})
	l.Log(LevelInfo, "test", "after restart")
	l.Flush()
	if got := readLog(t, filepath.Join(dir, FileName)); !strings.Contains(got, "after restart") || strings.Contains(got, "xxx") {
		t.Errorf("scarp.log after restart = %q, want only the new line", got)
	}
	if got := readLog(t, filepath.Join(dir, FileName+".1")); !strings.HasPrefix(got, "xxx") {
		t.Errorf("old content was not rotated to .1")
	}
}

func TestDisabledWritesNothing(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, Options{})
	l.SetEnabled(false)
	l.Log(LevelError, "test", "should not be written")
	l.Flush()
	if _, err := os.Stat(filepath.Join(dir, FileName)); !os.IsNotExist(err) {
		t.Fatalf("log file exists while logging is off (err=%v)", err)
	}
	l.SetEnabled(true)
	l.Log(LevelError, "test", "written")
	l.Flush()
	if got := readLog(t, filepath.Join(dir, FileName)); strings.Contains(got, "should not") || !strings.Contains(got, "written") {
		t.Errorf("log = %q", got)
	}
}

// Logging is called from the UI's own calls: a slow or stuck disk must never make them wait.
func TestSlowDiskNeverBlocksCallers(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	var lines []string
	l := New(t.TempDir(), Options{sink: func(b []byte) {
		<-release
		mu.Lock()
		lines = append(lines, string(b))
		mu.Unlock()
	}})

	start := time.Now()
	for i := range queueSize * 3 {
		l.Log(LevelInfo, "test", fmt.Sprintf("line %d", i))
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("logging %d lines with a stuck disk took %s", queueSize*3, took)
	}
	close(release)
	l.Flush()
	l.Log(LevelInfo, "test", "after the disk recovered")
	l.Flush()

	mu.Lock()
	defer mu.Unlock()
	all := strings.Join(lines, "")
	if !strings.Contains(all, "log lines dropped") {
		t.Error("dropped lines were not reported")
	}
	if !strings.Contains(all, "after the disk recovered") {
		t.Error("logging did not resume")
	}
}

// One entry must stay one line: a message or component with newlines must not forge lines.
func TestFrontendEntriesCannotForgeLines(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, Options{})
	s := NewService(l, nil)
	s.WriteFrontend([]FrontendEntry{{
		Level:     "warn",
		Component: "ui\n2026-01-01",
		Message:   "freeze\n2026-01-01 00:00:00.000 ERROR app forged",
		Fields:    []FrontendField{{Key: "stack", Value: "at a\nat b"}},
	}})
	l.Flush()
	got := readLog(t, filepath.Join(dir, FileName))
	for _, ln := range strings.Split(strings.TrimRight(got, "\n"), "\n") {
		if strings.HasPrefix(ln, "2026-01-01") {
			t.Fatalf("forged line in log:\n%s", got)
		}
	}
	if !strings.Contains(got, "      at b") {
		t.Errorf("multi-line field not indented under its line:\n%s", got)
	}
}

func TestFrontendFloodIsCut(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, Options{})
	s := NewService(l, nil)
	entries := make([]FrontendEntry, 1000)
	for i := range entries {
		entries[i] = FrontendEntry{Level: "info", Component: "ui", Message: "spam"}
	}
	s.WriteFrontend(entries)
	l.Flush()
	got := readLog(t, filepath.Join(dir, FileName))
	if n := strings.Count(got, "spam"); n != maxFrontendBatch {
		t.Errorf("%d entries written, want %d", n, maxFrontendBatch)
	}
	if !strings.Contains(got, "dropped=800") {
		t.Errorf("cut not reported:\n%s", got[len(got)-200:])
	}
}

func TestRedact(t *testing.T) {
	masked := []struct{ in, secret string }{
		{"fetch https://igor:s3cretPass@github.com/x/y.git failed", "s3cretPass"},
		{"push https://ghp_abcdefghijklmnopqrstuvwxyz0123@github.com/x", "ghp_abcdefghijklmnopqrstuvwxyz0123"},
		{"dial postgres://app:pa55w0rd@db.local:5432/main", "pa55w0rd"},
		{"connect app:hunter22@tcp(127.0.0.1:3306)/db", "hunter22"},
		{"token ghp_0123456789abcdefghijABCDEFGHIJ in env", "ghp_0123456789abcdefghijABCDEFGHIJ"},
		{"github_pat_11ABCDEFG0123456789_abcdefghijklmnop", "github_pat_11ABCDEFG0123456789_abcdefghijklmnop"},
		{"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig", "eyJhbGciOiJIUzI1NiJ9"},
		{"Authorization: Basic aWdvcjpzZWNyZXQ=", "aWdvcjpzZWNyZXQ="},
		{"password=hunter2 host=db", "hunter2"},
		{`{"password":"hunter2","user":"x"}`, "hunter2"},
		{"sslpassword: topsecret", "topsecret"},
		{"PGPASSWORD=abc123 psql", "abc123"},
		{"API_KEY=k-12345 run", "k-12345"},
		{"key -----BEGIN OPENSSH PRIVATE KEY-----\nAAAAB3Nza\n-----END OPENSSH PRIVATE KEY-----", "AAAAB3Nza"},
		{"aws AKIAABCDEFGHIJKLMNOP used", "AKIAABCDEFGHIJKLMNOP"},
	}
	for _, c := range masked {
		if got := Redact(c.in); strings.Contains(got, c.secret) {
			t.Errorf("Redact(%q) = %q still contains %q", c.in, got, c.secret)
		}
	}
	kept := []string{
		"author=Igor Fedianin",
		"open basic settings",
		"token processed in 12ms",
		"git status took 2.3s in /Users/x/_dev/scarp",
		"pyright exited: exit status 1",
	}
	for _, in := range kept {
		if got := Redact(in); got != in {
			t.Errorf("Redact(%q) = %q, want unchanged", in, got)
		}
	}
}

// The framework's debug records carry each call's arguments (passwords in DB calls): they must
// never reach the file. Its errors must, redacted.
func TestSlogHandlerSkipsDebugAndRedacts(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, Options{})
	prev := Default()
	Init(l)
	t.Cleanup(func() { Init(prev) })

	log := slog.New(SlogHandler(nil))
	log.Debug("Binding call complete:", "args", `["prod","password=hunter2"]`)
	log.Error("Bound method returned an error: dial postgres://app:pa55w0rd@db/main: refused")
	l.Flush()

	got := readLog(t, filepath.Join(dir, FileName))
	if strings.Contains(got, "Binding call complete") {
		t.Errorf("debug record written:\n%s", got)
	}
	if !strings.Contains(got, "ERROR app") || !strings.Contains(got, "refused") {
		t.Errorf("error record missing:\n%s", got)
	}
	if strings.Contains(got, "pa55w0rd") {
		t.Errorf("password written:\n%s", got)
	}
	if !slog.New(SlogHandler(nil)).Enabled(context.Background(), slog.LevelInfo) {
		t.Error("info must be enabled")
	}
}

func TestExportTakesOnlyLogFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"scarp.log", "scarp.log.1", "git.log", "git.log.1", "crash.log", "notes.txt", "scarp.log.bak"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("content of "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "scarp.log.2"), 0o700); err != nil { // not a regular file
		t.Fatal(err)
	}
	outDir := t.TempDir()
	path, err := Export(dir, filepath.Join(outDir, "scarp-logs"), "scarp: 1.5.4\n")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(path) != ".zip" {
		t.Errorf("path = %s, want .zip added", path)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	sort.Strings(names)
	want := "crash.log,git.log,git.log.1,scarp.log,scarp.log.1,system.txt"
	if strings.Join(names, ",") != want {
		t.Errorf("zip has %v, want %s", names, want)
	}
	leftovers, _ := os.ReadDir(outDir)
	if len(leftovers) != 1 {
		t.Errorf("export left extra files: %v", leftovers)
	}
}

func TestExportFailureLeavesNoPartialZip(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "scarp.log"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	// The destination is an existing folder: the final rename fails.
	dest := filepath.Join(outDir, "taken.zip")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "keep"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Export(dir, dest, ""); err == nil {
		t.Fatal("export into a folder succeeded")
	}
	entries, _ := os.ReadDir(outDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".scarp-logs-") {
			t.Errorf("temporary zip left behind: %s", e.Name())
		}
	}
}

// A stuck main thread must be reported with how long it was stuck, and pings must not pile up
// while it is stuck.
func TestWatchMainThreadReportsStall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	inFlight, maxInFlight, calls := 0, 0, 0
	invoke := func(fn func()) {
		mu.Lock()
		calls++
		n := calls
		inFlight++
		if inFlight > maxInFlight {
			maxInFlight = inFlight
		}
		mu.Unlock()
		go func() {
			if n == 2 {
				time.Sleep(150 * time.Millisecond) // the stall
			}
			mu.Lock()
			inFlight--
			mu.Unlock()
			fn()
		}()
	}
	reports := make(chan time.Duration, 10)
	go WatchMainThread(ctx, invoke, 5*time.Millisecond, 100*time.Millisecond, nil, func(d time.Duration) { reports <- d })

	select {
	case d := <-reports:
		if d < 140*time.Millisecond {
			t.Errorf("reported %s, want about 150ms", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stall not reported")
	}
	time.Sleep(30 * time.Millisecond)
	cancel()
	mu.Lock()
	defer mu.Unlock()
	if maxInFlight > 1 {
		t.Errorf("%d pings in flight at once", maxInFlight)
	}
	select {
	case d := <-reports:
		t.Errorf("unexpected extra report %s", d)
	default:
	}
}

// Behind other apps macOS slows Scarp down on purpose (App Nap): a late ping then is not a
// stuck app and must not be reported; the same stall while Scarp is in front is.
func TestWatchMainThreadIgnoresStallsWhileInBackground(t *testing.T) {
	var active atomic.Bool
	var calls atomic.Int32
	invoke := func(fn func()) {
		n := calls.Add(1)
		go func() {
			if n <= 3 {
				time.Sleep(120 * time.Millisecond) // napping while in the background
			}
			if n == 3 {
				active.Store(true) // back in front: this ping began in the background
			}
			if n == 5 {
				time.Sleep(120 * time.Millisecond) // a real stall, in front
			}
			fn()
		}()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reports := make(chan int32, 10)
	go WatchMainThread(ctx, invoke, 5*time.Millisecond, 100*time.Millisecond, active.Load,
		func(time.Duration) { reports <- calls.Load() })

	select {
	case n := <-reports:
		if n < 5 {
			t.Errorf("a stall while in the background was reported (ping %d)", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stall in front not reported")
	}
}
