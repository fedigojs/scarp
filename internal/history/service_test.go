package history

import (
	"encoding/json"
	"fmt"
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

func TestPruneBucketRetention(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := now.Add(-60 * 24 * time.Hour).UnixMilli()
	var metas []snapshotMeta
	for i := 0; i < 15; i++ {
		ts := now.UnixMilli() - int64(i)
		label := "Saved"
		if i >= 5 {
			ts = old - int64(i)
		}
		if i == 14 {
			label = "★ keep me"
		}
		m := snapshotMeta{ID: fmt.Sprintf("s%02d", i), Timestamp: ts, Label: label}
		metas = append(metas, m)
		_ = os.WriteFile(filepath.Join(dir, m.ID+".blob"), []byte("x"), 0o644)
		raw, _ := json.Marshal(m)
		_ = os.WriteFile(filepath.Join(dir, m.ID+".json"), raw, 0o644)
	}
	removed := pruneBucket(dir, metas, now)
	// 15 total: first 10 kept unconditionally, 11..14 are old -> 4 removed except the labelled one.
	if removed != 4 {
		t.Fatalf("removed %d, want 4", removed)
	}
	if _, err := os.Stat(filepath.Join(dir, "s14.json")); err != nil {
		t.Fatal("labelled checkpoint must be kept")
	}
}

// "Revert to Local History" promises the current content is saved first. When that copy
// can't be written (disk full, permissions), the file must not be overwritten: the restore
// used to go ahead and the content that was not in history yet was gone.
func TestRestoreSnapshotRefusesWithoutSafetyCopy(t *testing.T) {
	ws := t.TempDir()
	svc := newServiceWithDir(t.TempDir())
	target := filepath.Join(ws, "main.go")
	if err := svc.RecordSnapshot(ws, "main.go", "v1\n", "Saved"); err != nil {
		t.Fatal(err)
	}
	snaps, err := svc.ListSnapshots(ws, "main.go")
	if err != nil || len(snaps) != 1 {
		t.Fatalf("snapshots: %v %v", snaps, err)
	}
	if err := os.WriteFile(target, []byte("work not in history\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	orig := writeSnapshotFile
	writeSnapshotFile = func(string, []byte, os.FileMode) error { return fmt.Errorf("disk full") }
	defer func() { writeSnapshotFile = orig }()

	if _, err := svc.RestoreSnapshot(ws, "main.go", snaps[0].ID); err == nil {
		t.Fatal("restore went ahead without saving the current content")
	}
	if disk, _ := os.ReadFile(target); string(disk) != "work not in history\n" {
		t.Fatalf("file overwritten: %q", disk)
	}
}
