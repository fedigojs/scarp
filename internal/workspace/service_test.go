package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func evalTempDir(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(tmp); err == nil {
		return resolved
	}
	return tmp
}

func TestMultiWorkspaceLifecycleAndCRUD(t *testing.T) {
	projA := evalTempDir(t)
	projB := evalTempDir(t)
	stateFile := filepath.Join(evalTempDir(t), "projects.json")

	svc := newServiceWithStatePath(stateFile)
	defer svc.Close()

	// Seed project A
	if err := os.Mkdir(filepath.Join(projA, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(projA, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(projA, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projA, "node_modules", "ignored.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projA, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projA, "bin.dat"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}

	// Seed project B
	if err := os.WriteFile(filepath.Join(projB, "app.py"), []byte("print('hi')\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	infoA, err := svc.OpenFolder(projA)
	if err != nil {
		t.Fatalf("OpenFolder A failed: %v", err)
	}
	if infoA.Root != projA || !infoA.IsGitRepo {
		t.Fatalf("unexpected infoA: %+v", infoA)
	}

	infoB, err := svc.OpenFolder(projB)
	if err != nil {
		t.Fatalf("OpenFolder B failed: %v", err)
	}
	if infoB.Root != projB || infoB.IsGitRepo {
		t.Fatalf("unexpected infoB: %+v", infoB)
	}

	snap := svc.GetWorkspaces()
	if len(snap.Workspaces) != 2 || snap.ActiveRoot != projB {
		t.Fatalf("expected 2 open workspaces with active B, got %+v", snap)
	}

	// Read from inactive project A explicitly while B is active.
	fcA, err := svc.ReadFile(projA, "main.go")
	if err != nil {
		t.Fatalf("ReadFile A failed: %v", err)
	}
	if fcA.Language != "go" || fcA.Content != "package main\n" {
		t.Fatalf("unexpected fcA: %+v", fcA)
	}

	// Cross-workspace path traversal must be rejected.
	if _, err := svc.ReadFile(projB, filepath.Join(projA, "main.go")); err == nil {
		t.Fatalf("expected error reading projA file under projB root")
	}

	// Switch active back to A.
	if _, err := svc.SwitchWorkspace(projA); err != nil {
		t.Fatalf("SwitchWorkspace A failed: %v", err)
	}

	entries, err := svc.ListDir(projA, "", true)
	if err != nil {
		t.Fatalf("ListDir failed: %v", err)
	}
	if len(entries) != 4 || !entries[0].IsDir || entries[0].Name != "node_modules" {
		t.Fatalf("unexpected entries: %+v", entries)
	}

	binFC, err := svc.ReadFile(projA, "bin.dat")
	if err != nil || !binFC.IsBinary {
		t.Fatalf("expected binary file detection, got %+v err=%v", binFC, err)
	}

	created, err := svc.CreateFile(projA, "src", "app.ts")
	if err != nil || created.RelPath != "src/app.ts" {
		t.Fatalf("CreateFile failed: %+v err=%v", created, err)
	}

	written, err := svc.WriteFile(projA, created.Path, "export const x = 1;\n")
	if err != nil || written.Language != "typescript" {
		t.Fatalf("WriteFile failed: %+v err=%v", written, err)
	}

	renamed, err := svc.RenamePath(projA, created.Path, "index.ts")
	if err != nil || renamed.RelPath != "src/index.ts" {
		t.Fatalf("RenamePath failed: %+v err=%v", renamed, err)
	}

	all, err := svc.ListAllFiles(projA, 100)
	if err != nil {
		t.Fatalf("ListAllFiles failed: %v", err)
	}
	for _, item := range all {
		if item.Name == "ignored.js" {
			t.Fatalf("ListAllFiles should have skipped node_modules")
		}
	}

	if err := svc.DeletePath(projA, renamed.Path); err != nil {
		t.Fatalf("DeletePath failed: %v", err)
	}
	if err := svc.DeletePath(projA, projA); err == nil {
		t.Fatalf("expected error when deleting workspace root")
	}

	// Close project A -> active switches to B, and A moves to Recent.
	afterClose, err := svc.CloseWorkspace(projA)
	if err != nil {
		t.Fatalf("CloseWorkspace A failed: %v", err)
	}
	if len(afterClose.Workspaces) != 1 || afterClose.ActiveRoot != projB {
		t.Fatalf("unexpected snapshot after close: %+v", afterClose)
	}
	if len(afterClose.Recent) != 1 || afterClose.Recent[0].Root != projA {
		t.Fatalf("expected projA in recent list, got %+v", afterClose.Recent)
	}

	// Reload from persisted state file in a new Service instance.
	svc2 := newServiceWithStatePath(stateFile)
	defer svc2.Close()
	snap2 := svc2.GetWorkspaces()
	if len(snap2.Workspaces) != 1 || snap2.ActiveRoot != projB {
		t.Fatalf("expected persisted state restored, got %+v", snap2)
	}
}

func TestExternalFileWatchEventIncludesWorkspaceRoot(t *testing.T) {
	tmp := evalTempDir(t)
	svc := newServiceWithStatePath("")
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
		if ev.WorkspaceRoot != tmp || ev.RelPath != "watched.go" {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for fsnotify event")
	}
}

// A folder collapsed in the tree stops being watched (its events stop), except the folder of
// an open file, whose external changes the editor still needs.
func TestUnwatchDirStopsEventsOfCollapsedFolder(t *testing.T) {
	tmp := evalTempDir(t)
	big := filepath.Join(tmp, "node_modules")
	src := filepath.Join(tmp, "src")
	for _, d := range []string{big, src} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(src, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := newServiceWithStatePath("")
	defer svc.Close()
	evCh := make(chan FileChangeEvent, 64)
	svc.setEmitter(func(ev FileChangeEvent) { evCh <- ev })
	if _, err := svc.OpenFolder(tmp); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"node_modules", "src"} {
		if _, err := svc.ListDir(tmp, d, true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.ReadFile(tmp, filepath.Join(src, "a.go")); err != nil {
		t.Fatal(err)
	}

	svc.UnwatchDir(tmp, big)
	svc.UnwatchDir(tmp, src) // holds an open file: stays watched
	svc.UnwatchDir(tmp, tmp) // the project root: stays watched

	if err := os.WriteFile(filepath.Join(big, "pkg.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.go"), []byte("package b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "root.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	deadline := time.After(1500 * time.Millisecond)
	for done := false; !done; {
		select {
		case ev := <-evCh:
			seen[ev.RelPath] = true
		case <-deadline:
			done = true
		}
	}
	if seen[filepath.Join("node_modules", "pkg.js")] {
		t.Errorf("collapsed folder still sends events: %v", seen)
	}
	if !seen[filepath.Join("src", "a.go")] {
		t.Errorf("open file's folder stopped sending events: %v", seen)
	}
	if !seen["root.txt"] {
		t.Errorf("project root stopped sending events: %v", seen)
	}
}
