package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Restoring the lines a commit changed, from the commit's diff, into the working tree:
// one block at a time (RestoreCommitChunk) or the whole file (RestoreFileBeforeCommit).
// Only the working tree changes; the index and history stay as they are, so the result
// shows up in Changes like any other edit.

// commitChunkContext is how many unchanged lines around a block go into its patch. They
// let git find the block when the file moved since the commit, and refuse it when the
// lines around it are no longer the same.
const commitChunkContext = 3

// CommitChunk is one changed block of a commit's side-by-side diff. Start is the 1-based
// first line of the block on that side; for a side with no lines, the line the block sits
// before (one past the last line at the end of the file).
type CommitChunk struct {
	OldStart int `json:"oldStart"`
	OldLines int `json:"oldLines"`
	NewStart int `json:"newStart"`
	NewLines int `json:"newLines"`
}

// ErrChunkMoved is returned when a block of a commit can't be placed in the working file
// because the lines it changed, or the lines around it, are different now.
var ErrChunkMoved = errors.New(
	"this part of the file changed after the commit, so it can't be restored automatically; " +
		"open the file and restore it by hand")

// RestoreCommitChunk puts one block of commit hash back the way it was before the commit,
// in the working copy of relPath (repository-relative). Other edits in the file stay. When
// the block can't be placed safely, nothing is written and ErrChunkMoved is returned.
func (s *Service) RestoreCommitChunk(repoRoot, hash, relPath string, chunk CommitChunk) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	abs, err := workingPathOf(root, relPath)
	if err != nil {
		return err
	}
	commit, err := resolveCommit(root, hash)
	if err != nil {
		return err
	}
	if st, err := os.Lstat(abs); err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("%s no longer exists at this path", relPath)
	}
	oldContent := readGitObject(root, commit+"^:"+relPath)
	newContent := readGitObject(root, commit+":"+relPath)
	if hasNullByte(oldContent) || hasNullByte(newContent) {
		return errors.New("binary files can't be restored by block; restore the whole file")
	}
	patch, err := commitChunkPatch(relPath, string(oldContent), string(newContent), chunk)
	if err != nil {
		return err
	}
	// Reversed: the commit's lines (and the context around them) must be found in the
	// working file, and are swapped for the lines from before the commit. --unidiff-zero
	// only stops git from pinning a block near the start or end of the commit's file to the
	// start or end of the working file (lines may have been added there since); the
	// context still has to match.
	args := []string{"apply", "-R", "--unidiff-zero", "--whitespace=nowarn"}
	if _, _, err := runGit(root, patch, append(args, "-")...); err == nil {
		return nil
	}
	// A neighbouring block restored a moment ago changes this block's context. Accept
	// fewer context lines then, but only when the block has lines of its own to match:
	// a block that only puts deleted lines back is placed by its context alone.
	if chunk.NewLines > 0 {
		for _, c := range []string{"-C2", "-C1"} {
			if _, _, err := runGit(root, patch, append(args, c, "-")...); err == nil {
				return nil
			}
		}
	}
	return ErrChunkMoved
}

// RestoreFileBeforeCommit writes relPath in the working tree as it was before commit hash
// (in its first parent). When the file did not exist then, the working file is deleted.
// Returns "restored", "deleted" or "unchanged" (nothing to delete).
func (s *Service) RestoreFileBeforeCommit(repoRoot, hash, relPath string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	abs, err := workingPathOf(root, relPath)
	if err != nil {
		return "", err
	}
	commit, err := resolveCommit(root, hash)
	if err != nil {
		return "", err
	}
	parent, existed := fileBeforeCommit(root, commit, relPath)
	if existed {
		if _, errOut, err := runGit(root, "", "restore", "--source="+parent, "--worktree",
			"--", ":(literal)"+relPath); err != nil {
			return "", errors.New(strings.TrimSpace(errOut))
		}
		return "restored", nil
	}
	st, err := os.Lstat(abs)
	if os.IsNotExist(err) {
		return "unchanged", nil
	}
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s is a folder now; not deleting it", relPath)
	}
	if err := os.Remove(abs); err != nil {
		return "", err
	}
	return "deleted", nil
}

// FileExistedBeforeCommit tells whether relPath existed in the first parent of commit hash
// (false for a file the commit added, and for any file of a root commit).
func (s *Service) FileExistedBeforeCommit(repoRoot, hash, relPath string) (bool, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return false, errors.New("not a git repository")
	}
	commit, err := resolveCommit(root, hash)
	if err != nil {
		return false, err
	}
	_, existed := fileBeforeCommit(root, commit, relPath)
	return existed, nil
}

func fileBeforeCommit(root, commit, relPath string) (parent string, existed bool) {
	out, _, err := runGit(root, "", "rev-parse", "--verify", "--quiet", commit+"^1^{commit}")
	if err != nil {
		return "", false // root commit
	}
	parent = strings.TrimSpace(out)
	if _, _, err := runGit(root, "", "cat-file", "-e", parent+":"+relPath); err != nil {
		return parent, false
	}
	return parent, true
}

// workingPathOf is the absolute path of a repository-relative path, refusing any path that
// would leave the repository.
func workingPathOf(root, relPath string) (string, error) {
	p := filepath.FromSlash(relPath)
	if relPath == "" || !filepath.IsLocal(p) {
		return "", fmt.Errorf("invalid path %q", relPath)
	}
	return filepath.Join(root, p), nil
}

// commitChunkPatch is a unified diff of one block (old lines -> new lines) with up to
// commitChunkContext lines of context, taken from the commit's version, on each side.
func commitChunkPatch(relPath, oldContent, newContent string, c CommitChunk) (string, error) {
	oldL := gitLineSlice(oldContent)
	newL := gitLineSlice(newContent)
	if c.OldStart < 1 || c.NewStart < 1 || c.OldLines < 0 || c.NewLines < 0 ||
		c.OldStart-1+c.OldLines > len(oldL) || c.NewStart-1+c.NewLines > len(newL) ||
		c.OldLines+c.NewLines == 0 {
		return "", errors.New("the diff is out of date; reopen it")
	}
	nb := c.NewStart - 1 // index of the block's first new line
	before := newL[max(0, nb-commitChunkContext):nb]
	afterEnd := min(len(newL), nb+c.NewLines+commitChunkContext)
	after := newL[nb+c.NewLines : afterEnd]

	ob := c.OldStart - 1

	oldLen := len(before) + c.OldLines + len(after)
	newLen := len(before) + c.NewLines + len(after)
	// Context comes from the commit's side: with the patch reversed, git looks for exactly
	// these lines in the working file and leaves them as they are. Old-side numbers are
	// only a hint for git there.
	oldStart := max(1, c.OldStart-len(before))
	newStart := c.NewStart - len(before)
	if oldLen == 0 {
		oldStart--
	}
	if newLen == 0 {
		newStart--
	}

	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n", relPath, relPath, relPath, relPath)
	fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldLen, newStart, newLen)
	writePatchLines(&b, " ", before)
	writePatchLines(&b, "-", oldL[ob:ob+c.OldLines])
	writePatchLines(&b, "+", newL[nb:nb+c.NewLines])
	writePatchLines(&b, " ", after)
	return b.String(), nil
}

// gitLineSlice splits content into lines that keep their own line ending ("a\nb" ->
// ["a\n", "b"]).
func gitLineSlice(content string) []string {
	if content == "" {
		return nil
	}
	lines := strings.SplitAfter(content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func writePatchLines(b *strings.Builder, prefix string, lines []string) {
	for _, l := range lines {
		b.WriteString(prefix)
		b.WriteString(l)
		if !strings.HasSuffix(l, "\n") {
			b.WriteString("\n\\ No newline at end of file\n")
		}
	}
}
