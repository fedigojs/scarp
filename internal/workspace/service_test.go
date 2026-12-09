package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceLifecycleAndCRUD(t *testing.T) {
	tmp := t.TempDir()
	// Resolve macOS /var -> /private/var symlink for strict comparisons.
	if resolved, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = resolved
	}

	svc := NewService()
	defer svc.Close()

	// Seed files and folders.
	if err := os.Mkdir(filepath.Join(tmp, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(tmp, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(tmp, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "node_modules", "ignored.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "bin.dat"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := svc.OpenFolder(tmp)
	if err != nil {
		t.Fatalf("OpenFolder failed: %v", err)
	}
	if info.Root != tmp {
		t.Fatalf("expected root %q, got %q", tmp, info.Root)
	}
	if !info.IsGitRepo {
		t.Fatalf("expected IsGitRepo=true")
	}

	// ListDir should sort dirs first and omit .git.
	entries, err := svc.ListDir("", true)
	if err != nil {
		t.Fatalf("ListDir failed: %v", err)
	}
	if len(entries) != 4 {
		t.Fatalf("expected 4 entries (node_modules, src, bin.dat, main.go), got %d: %+v", len(entries), entries)
	}
	if !entries[0].IsDir || entries[0].Name != "node_modules" {
		t.Fatalf("expected first entry dir node_modules, got %+v", entries[0])
	}
	if !entries[1].IsDir || entries[1].Name != "src" {
		t.Fatalf("expected second entry dir src, got %+v", entries[1])
	}

	// Read Go file.
	fc, err := svc.ReadFile("main.go")
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if fc.Language != "go" || fc.IsBinary || fc.Content != "package main\n" {
		t.Fatalf("unexpected FileContent: %+v", fc)
	}

	// Binary detection.
	binFC, err := svc.ReadFile("bin.dat")
	if err != nil {
		t.Fatalf("ReadFile binary failed: %v", err)
	}
	if !binFC.IsBinary || binFC.Content != "" {
		t.Fatalf("expected binary file detection, got %+v", binFC)
	}

	// Path traversal must be rejected.
	if _, err := svc.ReadFile("../outside.txt"); err == nil {
		t.Fatalf("expected error for path outside workspace")
	}

	// Create, Write, Rename, Delete.
	created, err := svc.CreateFile("src", "app.ts")
	if err != nil {
		t.Fatalf("CreateFile failed: %v", err)
	}
	if created.RelPath != "src/app.ts" {
		t.Fatalf("unexpected relPath: %s", created.RelPath)
	}

	written, err := svc.WriteFile(created.Path, "export const x = 1;\n")
	if err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if written.Language != "typescript" || written.Content != "export const x = 1;\n" {
		t.Fatalf("unexpected written FileContent: %+v", written)
	}

	renamed, err := svc.RenamePath(created.Path, "index.ts")
	if err != nil {
		t.Fatalf("RenamePath failed: %v", err)
	}
	if renamed.RelPath != "src/index.ts" {
		t.Fatalf("unexpected renamed relPath: %s", renamed.RelPath)
	}

	// ListAllFiles must skip node_modules and .git.
	all, err := svc.ListAllFiles(100)
	if err != nil {
		t.Fatalf("ListAllFiles failed: %v", err)
	}
	for _, item := range all {
		if item.Name == "ignored.js" {
			t.Fatalf("ListAllFiles should have skipped node_modules")
		}
	}

	// Delete file & reject deleting root.
	if err := svc.DeletePath(renamed.Path); err != nil {
		t.Fatalf("DeletePath failed: %v", err)
	}
	if err := svc.DeletePath(tmp); err == nil {
		t.Fatalf("expected error when deleting workspace root")
	}
}

func TestExternalFileWatchEvent(t *testing.T) {
	tmp := t.TempDir()
	svc := NewService()
	defer svc.Close()

	evCh := make(chan FileChangeEvent, 10)
	svc.setEmitter(func(ev FileChangeEvent) {
		evCh <- ev
	})

	if _, err := svc.OpenFolder(tmp); err != nil {
		t.Fatalf("OpenFolder failed: %v", err)
	}

	target := filepath.Join(tmp, "watched.go")
	if err := os.WriteFile(target, []byte("package demo\n"), 0o644); err != nil {
		t.Fatalf("external write failed: %v", err)
	}

	select {
	case ev := <-evCh:
		if ev.RelPath != "watched.go" {
			t.Fatalf("unexpected event relPath: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for fsnotify event")
	}
}
