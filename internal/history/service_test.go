package history

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLocalHistoryRecordDiffAndRestore(t *testing.T) {
	ws := t.TempDir()
	histDir := t.TempDir()
	svc := newServiceWithDir(histDir)

	target := filepath.Join(ws, "main.go")
	if err := os.WriteFile(target, []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordSnapshot(ws, "main.go", "v1\n", "Saved"); err != nil {
		t.Fatal(err)
	}
	// Duplicate content should be skipped.
	if err := svc.RecordSnapshot(ws, "main.go", "v1\n", "Saved"); err != nil {
		t.Fatal(err)
	}

	time.Sleep(5 * time.Millisecond)
	if err := os.WriteFile(target, []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordSnapshot(ws, "main.go", "v2\n", "Saved"); err != nil {
		t.Fatal(err)
	}

	snaps, err := svc.ListSnapshots(ws, "main.go")
	if err != nil || len(snaps) != 2 {
		t.Fatalf("expected 2 deduplicated snapshots, got %+v err=%v", snaps, err)
	}

	// Oldest snapshot (v1) diff against current (v2).
	v1Snap := snaps[1]
	diff, err := svc.GetSnapshotDiff(ws, "main.go", v1Snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if diff.SnapshotContent != "v1\n" || diff.CurrentContent != "v2\n" {
		t.Fatalf("unexpected diff: %+v", diff)
	}

	// Restore v1 -> disk should revert to "v1\n".
	restored, err := svc.RestoreSnapshot(ws, "main.go", v1Snap.ID)
	if err != nil || restored != "v1\n" {
		t.Fatalf("RestoreSnapshot failed: %q err=%v", restored, err)
	}
	disk, _ := os.ReadFile(target)
	if string(disk) != "v1\n" {
		t.Fatalf("expected disk content 'v1\\n', got %q", string(disk))
	}
}
