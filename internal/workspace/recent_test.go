package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func recentRoots(snap *WorkspacesSnapshot) []string {
	out := make([]string, 0, len(snap.Recent))
	for _, r := range snap.Recent {
		out = append(out, r.Root)
	}
	return out
}

// openAndClose puts dirs on the Recent list (last one opened first) with no tab left open.
func openAndClose(t *testing.T, svc *Service, dirs ...string) []string {
	t.Helper()
	roots := make([]string, 0, len(dirs))
	for _, d := range dirs {
		ws, err := svc.OpenFolder(d)
		if err != nil {
			t.Fatalf("OpenFolder(%s): %v", d, err)
		}
		roots = append(roots, ws.Root)
	}
	for _, r := range roots {
		if _, err := svc.CloseWorkspace(r); err != nil {
			t.Fatalf("CloseWorkspace(%s): %v", r, err)
		}
	}
	return roots
}

func TestRemoveRecentKeepsFolderAndSurvivesRestart(t *testing.T) {
	base := t.TempDir()
	state := filepath.Join(t.TempDir(), "projects.json")
	a, b, c := filepath.Join(base, "a"), filepath.Join(base, "b"), filepath.Join(base, "c")
	for _, d := range []string{a, b, c} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(b, "keep.txt")
	if err := os.WriteFile(marker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := newServiceWithStatePath(state)
	roots := openAndClose(t, svc, a, b, c)

	snap, err := svc.RemoveRecent(roots[1])
	if err != nil {
		t.Fatalf("RemoveRecent: %v", err)
	}
	if got := recentRoots(snap); len(got) != 2 || got[0] != roots[2] || got[1] != roots[0] {
		t.Fatalf("recent after remove = %v, want [%s %s]", got, roots[2], roots[0])
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("removing from Recent touched the folder on disk: %v", err)
	}
	svc.Close()

	svc2 := newServiceWithStatePath(state)
	defer svc2.Close()
	if got := recentRoots(svc2.GetWorkspaces()); len(got) != 2 || got[0] != roots[2] || got[1] != roots[0] {
		t.Fatalf("recent after restart = %v, removed entry came back", got)
	}
}

// A folder deleted while Scarp runs is hidden from the list but still stored; removing it by the
// path the list showed must work even though the path can no longer be resolved.
func TestRemoveRecentWorksForDeletedFolder(t *testing.T) {
	base := t.TempDir()
	state := filepath.Join(t.TempDir(), "projects.json")
	a, gone := filepath.Join(base, "a"), filepath.Join(base, "gone")
	for _, d := range []string{a, gone} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc := newServiceWithStatePath(state)
	defer svc.Close()
	roots := openAndClose(t, svc, a, gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.RemoveRecent(roots[1]); err != nil {
		t.Fatalf("RemoveRecent of a deleted folder: %v", err)
	}
	svc.mu.RLock()
	stored := append([]string(nil), svc.recentRoots...)
	svc.mu.RUnlock()
	if len(stored) != 1 || stored[0] != roots[0] {
		t.Fatalf("stored recent = %v, want only %s", stored, roots[0])
	}
	// Recreating the folder must not bring the removed entry back.
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := recentRoots(svc.GetWorkspaces()); len(got) != 1 || got[0] != roots[0] {
		t.Fatalf("recent = %v, removed entry reappeared", got)
	}
}

func TestRemoveRecentLeavesOpenTabOpen(t *testing.T) {
	dir := t.TempDir()
	svc := newServiceWithStatePath(filepath.Join(t.TempDir(), "projects.json"))
	defer svc.Close()
	ws, err := svc.OpenFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := svc.RemoveRecent(ws.Root)
	if err != nil {
		t.Fatalf("RemoveRecent: %v", err)
	}
	if len(snap.Workspaces) != 1 || snap.ActiveRoot != ws.Root {
		t.Fatalf("open tab was affected: %+v", snap)
	}
	if _, err := svc.CloseWorkspace(ws.Root); err != nil {
		t.Fatal(err)
	}
	if got := recentRoots(svc.GetWorkspaces()); len(got) != 0 {
		t.Fatalf("recent after closing = %v, removed entry came back", got)
	}
}
