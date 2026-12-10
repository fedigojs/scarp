package git

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// GutterHunk represents a single added, modified, or deleted line range in the editor gutter (like PyCharm VCS markers).
type GutterHunk struct {
	Kind      string   `json:"kind"`      // "added" | "modified" | "deleted"
	StartLine int      `json:"startLine"` // 1-based inclusive
	EndLine   int      `json:"endLine"`   // 1-based inclusive
	OldLines  []string `json:"oldLines"`  // previous lines from HEAD
	Patch     string   `json:"patch"`     // unified=0 patch for single-hunk revert
}

// GetFileGutter computes PyCharm-style VCS gutter hunks comparing HEAD to the working tree file.
func (s *Service) GetFileGutter(repoRoot string, relPath string) ([]GutterHunk, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []GutterHunk{}, nil
	}

	// Check if file is tracked in HEAD.
	_, _, headErr := runGit(root, "", "cat-file", "-e", "HEAD:"+relPath)
	if headErr != nil {
		// Untracked or newly added file: mark all lines as added.
		abs := filepath.Join(root, filepath.FromSlash(relPath))
		raw, err := os.ReadFile(abs)
		if err != nil || len(raw) == 0 || hasNullByte(raw) {
			return []GutterHunk{}, nil
		}
		lineCount := strings.Count(string(raw), "\n")
		if !strings.HasSuffix(string(raw), "\n") {
			lineCount++
		}
		if lineCount <= 0 {
			return []GutterHunk{}, nil
		}
		return []GutterHunk{
			{
				Kind:      "added",
				StartLine: 1,
				EndLine:   lineCount,
				OldLines:  []string{},
			},
		}, nil
	}

	diffOut, _, err := runGit(root, "", "diff", "--no-color", "--unified=0", "HEAD", "--", relPath)
	if err != nil || strings.TrimSpace(diffOut) == "" {
		return []GutterHunk{}, nil
	}

	return parseGutterHunks(diffOut), nil
}

// RevertGutterHunk reverts a single unified=0 hunk in the working tree.
func (s *Service) RevertGutterHunk(repoRoot string, patch string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if strings.TrimSpace(patch) == "" {
		return errors.New("empty hunk patch")
	}
	_, errOut, err := runGit(root, patch, "apply", "--reverse", "--unidiff-zero", "--whitespace=nowarn")
	if err != nil {
		return errors.New(strings.TrimSpace(errOut))
	}
	return nil
}

func parseGutterHunks(diffText string) []GutterHunk {
	lines := strings.Split(diffText, "\n")
	var headerLines []string
	var result []GutterHunk

	var cur *GutterHunk
	var curPatchLines []string

	flush := func() {
		if cur == nil {
			return
		}
		var sb strings.Builder
		for _, hl := range headerLines {
			sb.WriteString(hl)
			sb.WriteByte('\n')
		}
		for _, pl := range curPatchLines {
			sb.WriteString(pl)
			sb.WriteByte('\n')
		}
		cur.Patch = sb.String()
		result = append(result, *cur)
		cur = nil
		curPatchLines = nil
	}

	inHeader := true
	for i, line := range lines {
		if i == len(lines)-1 && line == "" {
			break
		}
		if strings.HasPrefix(line, "@@ ") {
			inHeader = false
			flush()
			m := hunkHeaderRe.FindStringSubmatch(line)
			if len(m) < 5 {
				continue
			}
			oldCount := 1
			if m[2] != "" {
				oldCount, _ = strconv.Atoi(m[2])
			}
			newStart, _ := strconv.Atoi(m[3])
			newCount := 1
			if m[4] != "" {
				newCount, _ = strconv.Atoi(m[4])
			}

			kind := "modified"
			startLine := newStart
			endLine := newStart + newCount - 1
			if oldCount == 0 && newCount > 0 {
				kind = "added"
			} else if oldCount > 0 && newCount == 0 {
				kind = "deleted"
				if startLine < 1 {
					startLine = 1
				}
				endLine = startLine
			}
			if startLine < 1 {
				startLine = 1
			}
			if endLine < startLine {
				endLine = startLine
			}

			cur = &GutterHunk{
				Kind:      kind,
				StartLine: startLine,
				EndLine:   endLine,
				OldLines:  []string{},
			}
			curPatchLines = []string{line}
			continue
		}

		if inHeader {
			if strings.HasPrefix(line, "diff --git ") ||
				strings.HasPrefix(line, "--- ") ||
				strings.HasPrefix(line, "+++ ") {
				headerLines = append(headerLines, line)
			}
			continue
		}

		if cur != nil {
			curPatchLines = append(curPatchLines, line)
			if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "--- ") {
				cur.OldLines = append(cur.OldLines, line[1:])
			}
		}
	}
	flush()

	if result == nil {
		return []GutterHunk{}
	}
	return result
}
