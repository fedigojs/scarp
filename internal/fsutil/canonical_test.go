package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCanonicalResolvesLinkedParentOfMissingFile(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if got, want := Canonical(filepath.Join(link, "src", "lib.rs")), filepath.Join(real, "src", "lib.rs"); got != want {
		t.Fatalf("Canonical = %q, want %q", got, want)
	}
	if !SamePath(filepath.Join(link, "a.ts"), filepath.Join(real, "a.ts")) {
		t.Fatal("linked and real spelling of one file must be the same path")
	}
	if SamePath(filepath.Join(link, "a.ts"), filepath.Join(real, "b.ts")) {
		t.Fatal("different files are not the same path")
	}
}
