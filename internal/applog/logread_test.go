package applog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func appendFile(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// The view polls: each read must return exactly the new complete lines, never a half-written
// one, never a line twice.
func TestReadLogFollowsAppends(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "git.log")
	appendFile(t, path, "one\ntwo\n")

	c, err := ReadLogFile(dir, "git.log", "", -1)
	if err != nil || !c.Reset || c.Text != "one\ntwo\n" {
		t.Fatalf("first read = %+v, %v", c, err)
	}
	appendFile(t, path, "three\nfour (half")
	c2, _ := ReadLogFile(dir, "git.log", c.Ident, c.Offset)
	if c2.Reset || c2.Text != "three\n" {
		t.Fatalf("second read = %+v, want only the complete new line", c2)
	}
	appendFile(t, path, " done)\n")
	c3, _ := ReadLogFile(dir, "git.log", c2.Ident, c2.Offset)
	if c3.Reset || c3.Text != "four (half done)\n" {
		t.Fatalf("third read = %+v", c3)
	}
	c4, _ := ReadLogFile(dir, "git.log", c3.Ident, c3.Offset)
	if c4.Text != "" {
		t.Fatalf("nothing new, got %q", c4.Text)
	}
}

// After rotation the offset belongs to the old file: the view must start over, even when the
// new file is already longer than the old offset.
func TestReadLogSeesRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	appendFile(t, path, "old 1\nold 2\n")
	c, _ := ReadLogFile(dir, FileName, "", -1)

	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	appendFile(t, path, strings.Repeat("new line after rotation\n", 3))
	c2, _ := ReadLogFile(dir, FileName, c.Ident, c.Offset)
	if !c2.Reset || !strings.HasPrefix(c2.Text, "new line") || strings.Count(c2.Text, "\n") != 3 {
		t.Fatalf("after rotation = %+v", c2)
	}
}

func TestReadLogTailOfBigFileStartsAtLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	line := strings.Repeat("x", 99) + "\n"
	appendFile(t, path, strings.Repeat(line, (readCap/100)+500)+"last\n")
	c, err := ReadLogFile(dir, FileName, "", -1)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Text) > readCap {
		t.Fatalf("read %d bytes, cap is %d", len(c.Text), readCap)
	}
	if !strings.HasPrefix(c.Text, line) || !strings.HasSuffix(c.Text, "last\n") {
		t.Fatalf("tail does not start at a line boundary or misses the end: %q … %q", c.Text[:20], c.Text[len(c.Text)-10:])
	}
}

func TestReadLogOnlyLogFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"../settings.json", "settings.json", "/etc/passwd", "scarp.log.1", ""} {
		if _, err := ReadLogFile(dir, name, "", -1); err == nil {
			t.Errorf("ReadLogFile(%q) allowed", name)
		}
	}
	c, err := ReadLogFile(dir, CrashFileName, "", -1)
	if err != nil || !c.Missing {
		t.Errorf("missing crash.log = %+v, %v", c, err)
	}
}

// Clearing must not leave the logger writing into the deleted file: the next lines have to
// show up in a new scarp.log.
func TestClearLogsThenKeepLogging(t *testing.T) {
	dir := t.TempDir()
	l := New(dir, Options{})
	s := NewService(l, nil)
	l.Log(LevelInfo, "test", "before clear")
	l.Flush()
	appendFile(t, filepath.Join(dir, "git.log"), "git line\n")
	appendFile(t, filepath.Join(dir, FileName+".1"), "rotated\n")
	keep := filepath.Join(dir, "notes.txt")
	appendFile(t, keep, "mine\n")

	if err := s.ClearLogs(); err != nil {
		t.Fatal(err)
	}
	l.Log(LevelInfo, "test", "after clear")
	l.Flush()

	for _, gone := range []string{"git.log", FileName + ".1"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s still exists", gone)
		}
	}
	got := readLog(t, filepath.Join(dir, FileName))
	if strings.Contains(got, "before clear") || !strings.Contains(got, "after clear") {
		t.Errorf("scarp.log after clear = %q", got)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("a file that is not a log was deleted")
	}
}
