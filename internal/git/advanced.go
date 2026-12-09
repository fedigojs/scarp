package git

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"scarp/internal/workspace"
)

// ConflictChunk represents a single <<<<<<< / ======= / >>>>>>> block inside a conflicted file.
type ConflictChunk struct {
	Index      int    `json:"index"`
	StartLine  int    `json:"startLine"` // 1-based line number in WorkingContent
	EndLine    int    `json:"endLine"`
	OursLabel  string `json:"oursLabel"`
	TheirsLabel string `json:"theirsLabel"`
	OursText   string `json:"oursText"`
	TheirsText string `json:"theirsText"`
}

// ConflictFile holds all 3 Git stages plus parsed conflict chunks for the 3-Way Merge Tool.
type ConflictFile struct {
	Path           string          `json:"path"`
	Language       string          `json:"language"`
	BaseContent    string          `json:"baseContent"`
	OursContent    string          `json:"oursContent"`
	TheirsContent  string          `json:"theirsContent"`
	WorkingContent string          `json:"workingContent"`
	Chunks         []ConflictChunk `json:"chunks"`
}

// BlameLine represents per-line git blame metadata for inline Annotate.
type BlameLine struct {
	Line      int    `json:"line"`
	Hash      string `json:"hash"`
	ShortHash string `json:"shortHash"`
	Author    string `json:"author"`
	RelDate   string `json:"relDate"`
	Timestamp int64  `json:"timestamp"`
	Summary   string `json:"summary"`
}

// RebaseTodoItem represents a single commit instruction in Interactive Rebase.
type RebaseTodoItem struct {
	Hash       string `json:"hash"`
	ShortHash  string `json:"shortHash"`
	Subject    string `json:"subject"`
	Author     string `json:"author"`
	RelDate    string `json:"relDate"`
	Action     string `json:"action"` // "pick" | "reword" | "squash" | "fixup" | "drop"
	NewMessage string `json:"newMessage"`
}

// GetConflictFile reads :1 (base), :2 (ours), :3 (theirs), and working tree content for a conflicted file.
func (s *Service) GetConflictFile(repoRoot string, relPath string) (*ConflictFile, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}

	baseBytes := readGitObject(root, ":1:"+relPath)
	oursBytes := readGitObject(root, ":2:"+relPath)
	theirsBytes := readGitObject(root, ":3:"+relPath)

	abs := filepath.Join(root, filepath.FromSlash(relPath))
	workingBytes, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read conflicted file: %w", err)
	}

	workingStr := string(workingBytes)
	return &ConflictFile{
		Path:           relPath,
		Language:       workspace.DetectLanguage(relPath),
		BaseContent:    string(baseBytes),
		OursContent:    string(oursBytes),
		TheirsContent:  string(theirsBytes),
		WorkingContent: workingStr,
		Chunks:         parseConflictChunks(workingStr),
	}, nil
}

// ResolveConflict writes the resolved file contents and optionally stages the file to mark conflict resolved.
func (s *Service) ResolveConflict(repoRoot string, relPath string, resolvedContent string, stageAfter bool) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}

	abs := filepath.Join(root, filepath.FromSlash(relPath))
	if err := os.WriteFile(abs, []byte(resolvedContent), 0o644); err != nil {
		return fmt.Errorf("write resolved file: %w", err)
	}

	if stageAfter {
		if _, err := runGitOK(root, "add", "--", relPath); err != nil {
			return err
		}
	}
	return nil
}

// MergeBranch merges targetBranch into the currently checked-out branch.
// Returns a status string ("merged" or "conflicts") so UI can open 3-way merge when needed.
func (s *Service) MergeBranch(repoRoot string, targetBranch string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	out, errOut, err := runGit(root, "", "merge", targetBranch)
	if err != nil {
		combined := out + "\n" + errOut
		if strings.Contains(combined, "CONFLICT") || detectRepoState(root) == "merging" {
			return "conflicts", nil
		}
		return "", errors.New(strings.TrimSpace(combined))
	}
	return "merged", nil
}

// AbortMerge aborts an in-progress merge.
func (s *Service) AbortMerge(repoRoot string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, err := runGitOK(root, "merge", "--abort")
	return err
}

// CherryPick applies a single commit onto the current branch.
func (s *Service) CherryPick(repoRoot string, hash string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	out, errOut, err := runGit(root, "", "cherry-pick", hash)
	if err != nil {
		combined := out + "\n" + errOut
		if strings.Contains(combined, "CONFLICT") {
			return "conflicts", nil
		}
		return "", errors.New(strings.TrimSpace(combined))
	}
	return "ok", nil
}

// RevertCommit creates a new commit reverting the specified commit.
func (s *Service) RevertCommit(repoRoot string, hash string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	out, errOut, err := runGit(root, "", "revert", "--no-edit", hash)
	if err != nil {
		combined := out + "\n" + errOut
		if strings.Contains(combined, "CONFLICT") {
			return "conflicts", nil
		}
		return "", errors.New(strings.TrimSpace(combined))
	}
	return "ok", nil
}

// ResetBranch resets current HEAD to targetHash using mode: "soft", "mixed", or "hard".
func (s *Service) ResetBranch(repoRoot string, targetHash string, mode string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	flag := "--mixed"
	switch mode {
	case "soft":
		flag = "--soft"
	case "mixed", "":
		flag = "--mixed"
	case "hard":
		flag = "--hard"
	default:
		return fmt.Errorf("invalid reset mode: %s", mode)
	}
	_, err := runGitOK(root, "reset", flag, targetHash)
	return err
}

// CreateTag creates a lightweight tag on the specified commit hash.
func (s *Service) CreateTag(repoRoot string, tagName string, hash string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	clean := strings.TrimSpace(tagName)
	if clean == "" {
		return errors.New("tag name is empty")
	}
	args := []string{"tag", clean}
	if strings.TrimSpace(hash) != "" {
		args = append(args, strings.TrimSpace(hash))
	}
	_, err := runGitOK(root, args...)
	return err
}

// GetFileHistory returns commit entries that touched relPath (following renames).
func (s *Service) GetFileHistory(repoRoot string, relPath string, limit int) ([]CommitEntry, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []CommitEntry{}, nil
	}
	if limit <= 0 {
		limit = 120
	}

	const fieldSep = "\x1f"
	const recSep = "\x1e"
	format := strings.Join([]string{
		"%H", "%h", "%P", "%an", "%ae", "%aI", "%ar", "%s", "%D",
	}, fieldSep) + recSep

	out, errOut, err := runGit(root, "",
		"log", "--follow", fmt.Sprintf("-n%d", limit), "--format="+format, "--", relPath,
	)
	if err != nil {
		if strings.Contains(errOut, "does not have any commits yet") {
			return []CommitEntry{}, nil
		}
		return nil, errors.New(strings.TrimSpace(errOut))
	}

	var commits []CommitEntry
	for _, rec := range strings.Split(out, recSep) {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.Split(rec, fieldSep)
		if len(parts) < 9 {
			continue
		}
		parents := []string{}
		if p := strings.TrimSpace(parts[2]); p != "" {
			parents = strings.Fields(p)
		}
		commits = append(commits, CommitEntry{
			Hash:      parts[0],
			ShortHash: parts[1],
			Parents:   parents,
			Author:    parts[3],
			Email:     parts[4],
			DateISO:   parts[5],
			RelDate:   parts[6],
			Subject:   parts[7],
			Refs:      parseDecorations(parts[8]),
			Edges:     []GraphEdge{},
		})
	}
	return commits, nil
}

// GetBlame returns line-by-line git blame metadata for inline Annotate.
func (s *Service) GetBlame(repoRoot string, relPath string) ([]BlameLine, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []BlameLine{}, nil
	}

	out, errOut, err := runGit(root, "", "blame", "--porcelain", "--", relPath)
	if err != nil {
		// Untracked file or empty repo -> return empty slice cleanly.
		if strings.Contains(errOut, "no such path") || strings.Contains(errOut, "fatal: cannot stat") {
			return []BlameLine{}, nil
		}
		return nil, errors.New(strings.TrimSpace(errOut))
	}

	type commitMeta struct {
		author    string
		timestamp int64
		summary   string
	}
	metaCache := make(map[string]*commitMeta)
	var result []BlameLine

	lines := strings.Split(out, "\n")
	var curHash string
	var curLine int

	for _, raw := range lines {
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "\t") {
			// Source content line ends this porcelain entry.
			if curHash != "" && curLine > 0 {
				m := metaCache[curHash]
				author := "Unknown"
				summary := ""
				var ts int64
				if m != nil {
					author = m.author
					summary = m.summary
					ts = m.timestamp
				}
				short := curHash
				if len(short) > 7 {
					short = short[:7]
				}
				if strings.Trim(curHash, "0") == "" {
					short = "uncomm"
					author = "Not Committed"
				}
				result = append(result, BlameLine{
					Line:      curLine,
					Hash:      curHash,
					ShortHash: short,
					Author:    author,
					RelDate:   formatShortRelTime(ts),
					Timestamp: ts,
					Summary:   summary,
				})
			}
			continue
		}

		// Header line: <40-hex-hash> <orig-line> <final-line> [<num-lines>]
		fields := strings.Fields(raw)
		if len(fields) >= 3 && len(fields[0]) == 40 && isHexString(fields[0]) {
			curHash = fields[0]
			curLine, _ = strconv.Atoi(fields[2])
			if _, ok := metaCache[curHash]; !ok {
				metaCache[curHash] = &commitMeta{}
			}
			continue
		}

		if curHash == "" {
			continue
		}
		m := metaCache[curHash]
		switch {
		case strings.HasPrefix(raw, "author "):
			m.author = strings.TrimPrefix(raw, "author ")
		case strings.HasPrefix(raw, "author-time "):
			m.timestamp, _ = strconv.ParseInt(strings.TrimPrefix(raw, "author-time "), 10, 64)
		case strings.HasPrefix(raw, "summary "):
			m.summary = strings.TrimPrefix(raw, "summary ")
		}
	}

	return result, nil
}

// GetRebaseTodo returns commits in chronological order (oldest -> newest) from ontoHash..HEAD.
func (s *Service) GetRebaseTodo(repoRoot string, ontoHash string) ([]RebaseTodoItem, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}

	const fieldSep = "\x1f"
	const recSep = "\x1e"
	format := strings.Join([]string{"%H", "%h", "%s", "%an", "%ar"}, fieldSep) + recSep

	revRange := ontoHash + "..HEAD"
	if strings.TrimSpace(ontoHash) == "" || ontoHash == "--root" {
		revRange = "HEAD"
	}

	out, err := runGitOK(root, "log", "--reverse", "--format="+format, revRange)
	if err != nil {
		return nil, err
	}

	var items []RebaseTodoItem
	for _, rec := range strings.Split(out, recSep) {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.Split(rec, fieldSep)
		if len(parts) < 5 {
			continue
		}
		items = append(items, RebaseTodoItem{
			Hash:       parts[0],
			ShortHash:  parts[1],
			Subject:    parts[2],
			Author:     parts[3],
			RelDate:    parts[4],
			Action:     "pick",
			NewMessage: parts[2],
		})
	}
	return items, nil
}

// ExecuteInteractiveRebase performs a non-interactive `git rebase -i` using the caller's exact todo list.
// Supports pick, reword, squash, fixup, drop, and commit reordering!
func (s *Service) ExecuteInteractiveRebase(repoRoot string, ontoHash string, items []RebaseTodoItem) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if len(items) == 0 {
		return "", errors.New("rebase todo list is empty")
	}

	tmpDir, err := os.MkdirTemp("", "scarp-rebase-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	var todoBuf strings.Builder
	var msgFiles []string

	for i, it := range items {
		action := strings.ToLower(strings.TrimSpace(it.Action))
		switch action {
		case "pick", "reword", "squash", "fixup", "drop":
		default:
			return "", fmt.Errorf("unsupported rebase action: %s", it.Action)
		}
		todoBuf.WriteString(fmt.Sprintf("%s %s %s\n", action, it.Hash, it.Subject))

		if action == "reword" || action == "squash" {
			msg := strings.TrimSpace(it.NewMessage)
			if msg == "" {
				msg = it.Subject
			}
			msgFile := filepath.Join(tmpDir, fmt.Sprintf("msg_%03d.txt", i))
			if err := os.WriteFile(msgFile, []byte(msg+"\n"), 0o644); err != nil {
				return "", err
			}
			msgFiles = append(msgFiles, msgFile)
		}
	}

	todoFile := filepath.Join(tmpDir, "todo.txt")
	if err := os.WriteFile(todoFile, []byte(todoBuf.String()), 0o644); err != nil {
		return "", err
	}

	seqScript := filepath.Join(tmpDir, "seq-editor.sh")
	seqBody := fmt.Sprintf("#!/bin/sh\ncp %q \"$1\"\n", todoFile)
	if err := os.WriteFile(seqScript, []byte(seqBody), 0o755); err != nil {
		return "", err
	}

	// Queue file for sequential GIT_EDITOR invocations (for reword / squash messages).
	queueFile := filepath.Join(tmpDir, "msg_queue.txt")
	if err := os.WriteFile(queueFile, []byte(strings.Join(msgFiles, "\n")+"\n"), 0o644); err != nil {
		return "", err
	}

	msgEditorScript := filepath.Join(tmpDir, "msg-editor.sh")
	msgEditorBody := fmt.Sprintf(`#!/bin/sh
NEXT=$(head -n 1 %q)
if [ -n "$NEXT" ] && [ -f "$NEXT" ]; then
  tail -n +2 %q > %q.tmp && mv %q.tmp %q
  cp "$NEXT" "$1"
fi
`, queueFile, queueFile, queueFile, queueFile, queueFile)
	if err := os.WriteFile(msgEditorScript, []byte(msgEditorBody), 0o755); err != nil {
		return "", err
	}

	args := []string{"-C", root, "rebase", "-i"}
	if strings.TrimSpace(ontoHash) == "" || ontoHash == "--root" {
		args = append(args, "--root")
	} else {
		args = append(args, ontoHash)
	}

	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
		"GIT_SEQUENCE_EDITOR="+seqScript,
		"GIT_EDITOR="+msgEditorScript,
	)
	outBytes, err := cmd.CombinedOutput()
	out := string(outBytes)
	if err != nil {
		if strings.Contains(out, "CONFLICT") || detectRepoState(root) == "rebasing" {
			return "conflicts", nil
		}
		return "", errors.New(strings.TrimSpace(out))
	}
	return "ok", nil
}

// RebaseOnto rebases the current branch onto the specified upstream branch/ref/commit.
// Returns "ok", "conflicts", or an error.
func (s *Service) RebaseOnto(repoRoot string, upstream string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	target := strings.TrimSpace(upstream)
	if target == "" {
		return "", errors.New("rebase target is empty")
	}
	out, errOut, err := runGit(root, "", "rebase", "--autostash", target)
	if err != nil {
		combined := strings.TrimSpace(out + "\n" + errOut)
		if strings.Contains(combined, "CONFLICT") || detectRepoState(root) == "rebasing" {
			return "conflicts", nil
		}
		return "", errors.New(combined)
	}
	return "ok", nil
}

// CheckoutAndRebase checks out branch and rebases it onto ontoRef (PyCharm's "Checkout and Rebase onto '<current>'").
func (s *Service) CheckoutAndRebase(repoRoot string, branch string, ontoRef string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	b := strings.TrimSpace(branch)
	onto := strings.TrimSpace(ontoRef)
	if b == "" || onto == "" {
		return "", errors.New("branch and target ref are required")
	}
	if _, err := runGitOK(root, "checkout", b); err != nil {
		return "", err
	}
	return s.RebaseOnto(root, onto)
}

// PullRebase runs `git pull --rebase --autostash` (optionally from a specific remote/branch ref like "origin/main").
func (s *Service) PullRebase(repoRoot string, remoteBranch string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	args := []string{"pull", "--rebase", "--autostash"}
	rb := strings.TrimSpace(remoteBranch)
	if rb != "" {
		if idx := strings.Index(rb, "/"); idx != -1 {
			args = append(args, rb[:idx], rb[idx+1:])
		} else {
			args = append(args, "origin", rb)
		}
	}
	out, errOut, err := runGit(root, "", args...)
	if err != nil {
		combined := strings.TrimSpace(out + "\n" + errOut)
		if strings.Contains(combined, "CONFLICT") || detectRepoState(root) == "rebasing" {
			return "conflicts", nil
		}
		return "", errors.New(combined)
	}
	combined := strings.TrimSpace(out + "\n" + errOut)
	if combined == "" {
		combined = "Already up to date"
	}
	return combined, nil
}

// AbortRebase aborts an in-progress rebase.
func (s *Service) AbortRebase(repoRoot string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, err := runGitOK(root, "rebase", "--abort")
	return err
}

// SkipRebase skips the current conflicting patch during an in-progress rebase.
func (s *Service) SkipRebase(repoRoot string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	out, errOut, err := runGit(root, "", "rebase", "--skip")
	if err != nil {
		combined := strings.TrimSpace(out + "\n" + errOut)
		if strings.Contains(combined, "CONFLICT") || detectRepoState(root) == "rebasing" {
			return "conflicts", nil
		}
		return "", errors.New(combined)
	}
	return "ok", nil
}

// ContinueRebase continues an in-progress rebase after conflicts are resolved.
func (s *Service) ContinueRebase(repoRoot string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	cmd := exec.Command("git", "-C", root, "rebase", "--continue")
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
		"GIT_EDITOR=true",
	)
	outBytes, err := cmd.CombinedOutput()
	out := string(outBytes)
	if err != nil {
		if strings.Contains(out, "CONFLICT") || detectRepoState(root) == "rebasing" {
			return "conflicts", nil
		}
		return "", errors.New(strings.TrimSpace(out))
	}
	return "ok", nil
}

func parseConflictChunks(content string) []ConflictChunk {
	lines := strings.Split(content, "\n")
	var chunks []ConflictChunk
	var cur *ConflictChunk
	inTheirs := false
	var oursLines, theirsLines []string

	for i, line := range lines {
		lineNo := i + 1
		switch {
		case strings.HasPrefix(line, "<<<<<<<"):
			cur = &ConflictChunk{
				Index:     len(chunks),
				StartLine: lineNo,
				OursLabel: strings.TrimSpace(strings.TrimPrefix(line, "<<<<<<<")),
			}
			inTheirs = false
			oursLines = nil
			theirsLines = nil
		case cur != nil && strings.HasPrefix(line, "======="):
			inTheirs = true
		case cur != nil && strings.HasPrefix(line, ">>>>>>>"):
			cur.EndLine = lineNo
			cur.TheirsLabel = strings.TrimSpace(strings.TrimPrefix(line, ">>>>>>>"))
			cur.OursText = strings.Join(oursLines, "\n")
			cur.TheirsText = strings.Join(theirsLines, "\n")
			chunks = append(chunks, *cur)
			cur = nil
		case cur != nil:
			if inTheirs {
				theirsLines = append(theirsLines, line)
			} else {
				oursLines = append(oursLines, line)
			}
		}
	}

	return chunks
}

func isHexString(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func formatShortRelTime(unixSec int64) string {
	if unixSec <= 0 {
		return "uncommitted"
	}
	diff := time.Since(time.Unix(unixSec, 0))
	switch {
	case diff < time.Minute:
		return "now"
	case diff < time.Hour:
		return fmt.Sprintf("%dm", int(diff.Minutes()))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%dh", int(diff.Hours()))
	case diff < 30*24*time.Hour:
		return fmt.Sprintf("%dd", int(diff.Hours()/24))
	case diff < 365*24*time.Hour:
		return fmt.Sprintf("%dmo", int(diff.Hours()/(24*30)))
	default:
		return fmt.Sprintf("%dy", int(diff.Hours()/(24*365)))
	}
}
