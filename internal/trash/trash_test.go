package trash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Two files of one name (and a leftover without a record) all stay in the trash.
func TestXDGTrashNeverReplacesWhatIsAlreadyThere(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "Trash")
	write(t, filepath.Join(dir, "files", "a b.txt"), "leftover")
	for i, content := range []string{"one", "two"} {
		p := filepath.Join(base, "work", "a b.txt")
		write(t, p, content)
		if err := moveToXDGTrash(dir, p); err != nil {
			t.Fatalf("move %d: %v", i, err)
		}
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatalf("move %d left the original: %v", i, err)
		}
	}
	for name, want := range map[string]string{"a b.txt": "leftover", "a b.txt.2": "one", "a b.txt.3": "two"} {
		if got := read(t, filepath.Join(dir, "files", name)); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if rec := read(t, filepath.Join(dir, "info", "a b.txt.2.trashinfo")); !strings.Contains(rec, "/work/a%20b.txt\n") {
		t.Errorf("record does not say where the file was: %q", rec)
	}
}

// A trash that can't take the file must leave it in place, with no record of a deletion.
func TestXDGTrashFailureKeepsTheFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	base := t.TempDir()
	dir := filepath.Join(base, "Trash")
	p := filepath.Join(base, "keep.txt")
	write(t, p, "keep")
	files := filepath.Join(dir, "files")
	if err := os.MkdirAll(files, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(files, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(files, 0o700) })

	if err := moveToXDGTrash(dir, p); err == nil {
		t.Fatal("expected an error")
	}
	if read(t, p) != "keep" {
		t.Fatal("the file changed")
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "info")); len(left) != 0 {
		t.Fatalf("a record was left behind: %v", left)
	}
}

func TestMoveRefusesRelativeAndMissingPaths(t *testing.T) {
	if err := Move("relative.txt"); err == nil {
		t.Error("a relative path was accepted")
	}
	if err := Move(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing file was reported as moved")
	}
}
