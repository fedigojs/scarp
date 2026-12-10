package git

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGetFileGutterAndRevertSingleHunk(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()

	target := filepath.Join(repo, "code.go")
	orig := "line1\nline2\nline3\nline4\nline5\n"
	if err := os.WriteFile(target, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageAll(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Commit(repo, "init code.go", false); err != nil {
		t.Fatal(err)
	}

	// Modify line2 and add line6
	edited := "line1\nline2-edited\nline3\nline4\nline5\nline6-added\n"
	if err := os.WriteFile(target, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	hunks, err := svc.GetFileGutter(repo, "code.go")
	if err != nil {
		t.Fatalf("GetFileGutter failed: %v", err)
	}
	if len(hunks) != 2 {
		t.Fatalf("expected 2 gutter hunks, got %+v", hunks)
	}
	if hunks[0].Kind != "modified" || hunks[0].StartLine != 2 || hunks[0].EndLine != 2 {
		t.Fatalf("unexpected first hunk: %+v", hunks[0])
	}
	if hunks[1].Kind != "added" || hunks[1].StartLine != 6 {
		t.Fatalf("unexpected second hunk: %+v", hunks[1])
	}

	// Revert ONLY the first hunk (line2-edited -> line2) while keeping line6-added!
	if err := svc.RevertGutterHunk(repo, hunks[0].Patch); err != nil {
		t.Fatalf("RevertGutterHunk failed: %v", err)
	}
	after, _ := os.ReadFile(target)
	want := "line1\nline2\nline3\nline4\nline5\nline6-added\n"
	if string(after) != want {
		t.Fatalf("after single hunk revert: want %q got %q", want, string(after))
	}
}
