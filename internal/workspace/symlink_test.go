package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A monorepo links packages into apps (apps/web/shared -> packages/shared). Deleting or
// renaming the link in the file tree must act on the link only: it used to resolve the link
// first and wipe the whole packages/shared folder.
func TestDeleteAndRenameSymlinkTouchOnlyTheLink(t *testing.T) {
	root := evalTempDir(t)
	svc := newServiceWithStatePath(filepath.Join(evalTempDir(t), "projects.json"))
	defer svc.Close()

	shared := filepath.Join(root, "packages", "shared")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shared, "index.ts"), []byte("export {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(root, "apps", "web")
	if err := os.MkdirAll(web, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(web, "shared")
	if err := os.Symlink("../../packages/shared", link); err != nil {
		t.Fatal(err)
	}
	outside := evalTempDir(t)
	outLink := filepath.Join(root, "outside")
	if err := os.Symlink(outside, outLink); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenFolder(root); err != nil {
		t.Fatal(err)
	}

	entry, err := svc.RenamePath(root, link, "shared-lib")
	if err != nil {
		t.Fatalf("rename link: %v", err)
	}
	if fi, err := os.Lstat(entry.Path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("renamed entry %s is not the link: %v", entry.Path, err)
	}
	if _, err := os.Stat(filepath.Join(shared, "index.ts")); err != nil {
		t.Fatalf("rename moved the link target: %v", err)
	}

	if err := svc.DeletePath(root, entry.Path); err != nil {
		t.Fatalf("delete link: %v", err)
	}
	if _, err := os.Lstat(entry.Path); !os.IsNotExist(err) {
		t.Fatalf("link still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(shared, "index.ts")); err != nil {
		t.Fatalf("deleting the link deleted its target: %v", err)
	}

	// A link to a folder outside the project can be removed too; the folder stays.
	if err := svc.DeletePath(root, outLink); err != nil {
		t.Fatalf("delete link to outside folder: %v", err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside folder removed: %v", err)
	}

	// Paths that leave the project through ".." are still refused.
	if err := svc.DeletePath(root, filepath.Join(root, "..", filepath.Base(outside))); err == nil ||
		!strings.Contains(err.Error(), "outside") {
		t.Fatalf("expected outside-workspace error, got %v", err)
	}
}

// On a case-insensitive disk (macOS default) renaming readme.md to README.md found "README.md"
// already existing (the file itself) and refused.
func TestRenameChangesOnlyLetterCase(t *testing.T) {
	root := evalTempDir(t)
	svc := newServiceWithStatePath(filepath.Join(evalTempDir(t), "projects.json"))
	defer svc.Close()
	p := filepath.Join(root, "readme.md")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenFolder(root); err != nil {
		t.Fatal(err)
	}
	entry, err := svc.RenamePath(root, p, "README.md")
	if err != nil {
		t.Fatalf("case-only rename refused: %v", err)
	}
	names, _ := os.ReadDir(root)
	if len(names) != 1 || names[0].Name() != "README.md" || entry.Name != "README.md" {
		t.Fatalf("unexpected result: %v", names)
	}
	// A different existing file is still protected.
	if err := os.WriteFile(filepath.Join(root, "other.md"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RenamePath(root, filepath.Join(root, "README.md"), "other.md"); err == nil {
		t.Fatal("rename over another file was allowed")
	}
}
