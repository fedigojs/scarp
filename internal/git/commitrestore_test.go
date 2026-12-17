package git

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Restoring blocks of an old commit writes into the user's working files, which may have
// moved on since that commit. These tests pin down that a block lands where it belongs or
// nothing is written at all.

func lines(n int, prefix string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString(prefix)
		b.WriteString(strings.Repeat("x", i%3))
		b.WriteString(string(rune('a' + (i-1)%26)))
		b.WriteString("\n")
	}
	return b.String()
}

func TestRestoreCommitChunkAfterFileMoved(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "f.txt", "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n", "base")
	// The commit changes l3 and drops l6.
	c := commitFile(t, repo, "f.txt", "l1\nl2\nL3\nl4\nl5\nl7\nl8\n", "change")
	// Later the file grows above, and has an uncommitted edit below.
	commitFile(t, repo, "f.txt", "top1\ntop2\nl1\nl2\nL3\nl4\nl5\nl7\nl8\n", "later")
	writeFile(t, repo, "f.txt", "top1\ntop2\nl1\nl2\nL3\nl4\nl5\nl7\nl8\nmine\n")

	// Pure deletion in the commit: no lines on the new side, the block sits before l7 (line 6).
	if err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 6, OldLines: 1, NewStart: 6, NewLines: 0}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "top1\ntop2\nl1\nl2\nL3\nl4\nl5\nl6\nl7\nl8\nmine\n")

	if err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 3, OldLines: 1, NewStart: 3, NewLines: 1}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "top1\ntop2\nl1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nmine\n")

	// Only the working file changed: nothing staged, history untouched.
	if staged := gitT(t, repo, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("restore must not stage, staged %q", staged)
	}
}

// Without context a restored deletion would be inserted by line number alone, into
// whatever sits there now.
func TestRestoreCommitChunkRefusesWhenSurroundingsChanged(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "f.txt", "a\nb\nc\nd\ne\nf\n", "base")
	c := commitFile(t, repo, "f.txt", "a\nb\nc\ne\nf\n", "drop d")
	// The lines where d used to be were rewritten afterwards.
	current := "a\nB\nC\nE\nf\n"
	writeFile(t, repo, "f.txt", current)

	err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 4, OldLines: 1, NewStart: 4, NewLines: 0})
	if !errors.Is(err, ErrChunkMoved) {
		t.Fatalf("want ErrChunkMoved, got %v", err)
	}
	assertFile(t, repo, "f.txt", current)

	// The block's own lines changed later: refused as well.
	commitFile(t, repo, "g.txt", "1\n2\n3\n", "g")
	c3 := commitFile(t, repo, "g.txt", "1\nTWO\n3\n", "g2")
	writeFile(t, repo, "g.txt", "1\nzwei\n3\n")
	err = svc.RestoreCommitChunk(repo, c3, "g.txt", CommitChunk{OldStart: 2, OldLines: 1, NewStart: 2, NewLines: 1})
	if !errors.Is(err, ErrChunkMoved) {
		t.Fatalf("want ErrChunkMoved, got %v", err)
	}
	assertFile(t, repo, "g.txt", "1\nzwei\n3\n")
}

// A neighbouring block of the same commit sits inside this block's context: restoring one
// must leave the other as committed.
func TestRestoreCommitChunkKeepsNeighbourBlock(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "f.txt", "a\nb\nc\nd\ne\n", "base")
	c := commitFile(t, repo, "f.txt", "a\nB\nc\nD\ne\n", "two blocks")

	if err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 4, OldLines: 1, NewStart: 4, NewLines: 1}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "a\nB\nc\nd\ne\n")
}

func TestRestoreCommitChunkAtEdgesOfFile(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	body := lines(10, "")
	commitFile(t, repo, "f.txt", "head\n"+body+"tail", "base")
	// First line and the last line (no newline at end) change.
	c := commitFile(t, repo, "f.txt", "HEAD\n"+body+"TAIL", "edges")

	if err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 12, OldLines: 1, NewStart: 12, NewLines: 1}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "HEAD\n"+body+"tail")
	if err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "head\n"+body+"tail")
}

func TestRestoreCommitChunkFileGone(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "f.txt", "a\nb\n", "base")
	c := commitFile(t, repo, "f.txt", "a\nB\n", "change")
	if err := os.Remove(filepath.Join(repo, "f.txt")); err != nil {
		t.Fatal(err)
	}
	err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 2, OldLines: 1, NewStart: 2, NewLines: 1})
	if err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("want 'no longer exists', got %v", err)
	}
	assertNoFile(t, repo, "f.txt")

	// A range outside the commit's file (stale diff) is refused before git runs.
	writeFile(t, repo, "f.txt", "a\nB\n")
	if err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 5, OldLines: 1, NewStart: 5, NewLines: 1}); err == nil {
		t.Fatal("out-of-range chunk must be refused")
	}
	assertFile(t, repo, "f.txt", "a\nB\n")
}

func TestRestoreFileBeforeCommit(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	root := commitFile(t, repo, "f.txt", "v1\n", "base")
	c := commitFile(t, repo, "f.txt", "v2\n", "two")
	writeFile(t, repo, "f.txt", "v3 uncommitted\n")

	got, err := svc.RestoreFileBeforeCommit(repo, c, "f.txt")
	if err != nil || got != "restored" {
		t.Fatalf("got %q, %v", got, err)
	}
	assertFile(t, repo, "f.txt", "v1\n")
	if staged := gitT(t, repo, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("restore must not stage, staged %q", staged)
	}

	// A file the commit added did not exist before it: restoring deletes it.
	added := commitFile(t, repo, "new.txt", "n\n", "add new")
	if ok, _ := svc.FileExistedBeforeCommit(repo, added, "new.txt"); ok {
		t.Fatal("new.txt did not exist before its commit")
	}
	got, err = svc.RestoreFileBeforeCommit(repo, added, "new.txt")
	if err != nil || got != "deleted" {
		t.Fatalf("got %q, %v", got, err)
	}
	assertNoFile(t, repo, "new.txt")

	// Root commit: nothing before it.
	if ok, _ := svc.FileExistedBeforeCommit(repo, root, "f.txt"); ok {
		t.Fatal("root commit has no parent")
	}

	// A file the commit deleted comes back.
	commitFile(t, repo, "gone.txt", "keep me\n", "add gone")
	gitT(t, repo, "rm", "-q", "gone.txt")
	gitT(t, repo, "commit", "-q", "-m", "rm gone")
	del := gitT(t, repo, "rev-parse", "HEAD")
	if got, err := svc.RestoreFileBeforeCommit(repo, del, "gone.txt"); err != nil || got != "restored" {
		t.Fatalf("got %q, %v", got, err)
	}
	assertFile(t, repo, "gone.txt", "keep me\n")

	// Paths that leave the repository are refused.
	if _, err := svc.RestoreFileBeforeCommit(repo, c, "../f.txt"); err == nil {
		t.Fatal("path outside the repository must be refused")
	}
}

// Monorepo: the repository is the parent of the folder git runs from; paths are
// repository-relative, and a glob-looking name restores only that file.
func TestRestoreFromSubfolderAndLiteralPath(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	if err := os.MkdirAll(filepath.Join(repo, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "api/x.txt", "x committed\n", "base")
	commitFile(t, repo, "api/[x].txt", "old\n", "glob name")
	c := commitFile(t, repo, "api/[x].txt", "new\n", "change")
	writeFile(t, repo, "api/x.txt", "x edited\n")

	if _, err := svc.RestoreFileBeforeCommit(filepath.Join(repo, "api"), c, "api/[x].txt"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "api/[x].txt", "old\n")
	assertFile(t, repo, "api/x.txt", "x edited\n")
}

// Ranges exactly as the commit diff sends them (chunkLines in chunkPatch.ts, checked in
// tests/commitChunkLines.test.ts), restored through git on an untouched working file.
func TestRestoreCommitChunkEdgeRanges(t *testing.T) {
	cases := []struct {
		name, old, new string
		chunk          CommitChunk
	}{
		{"last line without newline", "a\nb", "a\nB", CommitChunk{2, 1, 2, 1}},
		{"newline added at end", "a\nb", "a\nb\n", CommitChunk{2, 1, 2, 1}},
		{"newline dropped at end", "a\nb\n", "a\nb", CommitChunk{2, 1, 2, 1}},
		{"appended after line without newline", "a\nb", "a\nb\nc\n", CommitChunk{2, 1, 2, 2}},
		{"lines deleted by the commit", "a\nb\nc\nd\n", "a\nd\n", CommitChunk{2, 2, 2, 0}},
		{"whole content of an emptied file", "x\ny\n", "", CommitChunk{1, 2, 1, 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := initTestRepo(t)
			svc := NewService()
			commitFile(t, repo, "f.txt", tc.old, "base")
			c := commitFile(t, repo, "f.txt", tc.new, "change")
			if err := svc.RestoreCommitChunk(repo, c, "f.txt", tc.chunk); err != nil {
				t.Fatal(err)
			}
			assertFile(t, repo, "f.txt", tc.old)
		})
	}
}

// A block at the start or end of the commit's file is still found after lines were added
// above or below it since: git must not pin it to the start or end of the working file.
func TestRestoreCommitChunkNearEdgesAfterFileGrew(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "f.txt", "first\nb\nc\nd\nlast\n", "base")
	c := commitFile(t, repo, "f.txt", "b\nc\nd\n", "drop first and last")
	writeFile(t, repo, "f.txt", "added on top\nb\nc\nd\nadded below\n")

	if err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 0}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "added on top\nfirst\nb\nc\nd\nadded below\n")
	if err := svc.RestoreCommitChunk(repo, c, "f.txt", CommitChunk{OldStart: 5, OldLines: 1, NewStart: 4, NewLines: 0}); err != nil {
		t.Fatal(err)
	}
	assertFile(t, repo, "f.txt", "added on top\nfirst\nb\nc\nd\nlast\nadded below\n")
}
