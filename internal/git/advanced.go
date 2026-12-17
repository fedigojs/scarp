package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"scarp/internal/workspace"
)

// ConflictChunk represents a single <<<<<<< / ======= / >>>>>>> block inside a conflicted file.
type ConflictChunk struct {
	Index       int    `json:"index"`
	StartLine   int    `json:"startLine"` // 1-based line number in WorkingContent
	EndLine     int    `json:"endLine"`
	OursLabel   string `json:"oursLabel"`
	TheirsLabel string `json:"theirsLabel"`
	OursText    string `json:"oursText"`
	TheirsText  string `json:"theirsText"`
}

// ConflictContext describes the active rebase/merge/cherry-pick state and human-readable side labels.
type ConflictContext struct {
	State         string `json:"state"` // "rebasing" | "merging" | "cherry-picking" | "normal"
	OursLabel     string `json:"oursLabel"`
	TheirsLabel   string `json:"theirsLabel"`
	RebaseStep    int    `json:"rebaseStep"`
	RebaseTotal   int    `json:"rebaseTotal"`
	CommitHash    string `json:"commitHash"`
	CommitSubject string `json:"commitSubject"`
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
	Context        ConflictContext `json:"context"`
	// TextMerge is true when the file can be merged as text: both sides kept it, every
	// stage is a regular file and none is binary. Only then may the Conflicts dialog try
	// to resolve it on its own; a deletion, symlink, submodule or binary always needs a person.
	TextMerge bool `json:"textMerge"`
	// EditedSinceStop is true when the file in the working tree was written after git stopped
	// on the conflict, i.e. someone has been resolving it by hand. Resolving it automatically
	// would throw that work away.
	EditedSinceStop bool `json:"editedSinceStop"`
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
	Body       string `json:"body"`
	Author     string `json:"author"`
	RelDate    string `json:"relDate"`
	Action     string `json:"action"` // "pick" | "reword" | "squash" | "fixup" | "drop"
	NewMessage string `json:"newMessage"`
}

// RebasePlan describes an interactive rebase session prepared from a selected commit up to HEAD.
type RebasePlan struct {
	OntoHash string           `json:"ontoHash"`
	FromHash string           `json:"fromHash"`
	Items    []RebaseTodoItem `json:"items"`
}

// GetConflictContext returns rich rebase/merge step info and clear side labels.
func (s *Service) GetConflictContext(repoRoot string) (*ConflictContext, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return &ConflictContext{State: "normal", OursLabel: "Local (Ours)", TheirsLabel: "Incoming (Theirs)"}, nil
	}
	ctx := readConflictContext(root)
	return &ctx, nil
}

func readConflictContext(root string) ConflictContext {
	state := detectRepoState(root)
	ctx := ConflictContext{
		State:       state,
		OursLabel:   "Local (Ours)",
		TheirsLabel: "Incoming (Theirs)",
	}

	gitDir := filepath.Join(root, ".git")
	if out, _, err := runGit(root, "", "rev-parse", "--git-dir"); err == nil && strings.TrimSpace(out) != "" {
		gd := strings.TrimSpace(out)
		if !filepath.IsAbs(gd) {
			gd = filepath.Join(root, gd)
		}
		gitDir = gd
	}

	readTrim := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}

	if state == "rebasing" {
		rebaseDir := filepath.Join(gitDir, "rebase-merge")
		if _, err := os.Stat(rebaseDir); err != nil {
			rebaseDir = filepath.Join(gitDir, "rebase-apply")
		}
		if n, err := strconv.Atoi(readTrim(filepath.Join(rebaseDir, "msgnum"))); err == nil {
			ctx.RebaseStep = n
		}
		if n, err := strconv.Atoi(readTrim(filepath.Join(rebaseDir, "end"))); err == nil {
			ctx.RebaseTotal = n
		}
		headName := strings.TrimPrefix(readTrim(filepath.Join(rebaseDir, "head-name")), "refs/heads/")
		stopped := readTrim(filepath.Join(rebaseDir, "stopped-sha"))
		if stopped == "" {
			if out, _, err := runGit(root, "", "rev-parse", "REBASE_HEAD"); err == nil {
				stopped = strings.TrimSpace(out)
			}
		}
		if stopped != "" {
			if len(stopped) > 7 {
				ctx.CommitHash = stopped[:7]
			} else {
				ctx.CommitHash = stopped
			}
			if sub, _, err := runGit(root, "", "log", "-1", "--format=%s", stopped); err == nil {
				ctx.CommitSubject = strings.TrimSpace(sub)
			}
		}
		// During git rebase: stage :2: (ours) is the target/base branch we are rebasing onto,
		// and stage :3: (theirs) is the commit being replayed!
		ctx.OursLabel = "Target (Current Base)"
		if headName != "" {
			ctx.TheirsLabel = fmt.Sprintf("Rebasing '%s'", headName)
		} else {
			ctx.TheirsLabel = "Rebasing Commit"
		}
		if ctx.CommitHash != "" {
			ctx.TheirsLabel = fmt.Sprintf("Commit %s", ctx.CommitHash)
		}
	} else if state == "merging" {
		curBranch := ""
		if out, _, err := runGit(root, "", "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
			curBranch = strings.TrimSpace(out)
		}
		ctx.OursLabel = "Local (Yours)"
		if curBranch != "" && curBranch != "HEAD" {
			ctx.OursLabel = fmt.Sprintf("Local (%s)", curBranch)
		}
		mergeHead := readTrim(filepath.Join(gitDir, "MERGE_HEAD"))
		if mergeHead != "" {
			if len(mergeHead) > 7 {
				ctx.CommitHash = mergeHead[:7]
			} else {
				ctx.CommitHash = mergeHead
			}
			if sub, _, err := runGit(root, "", "log", "-1", "--format=%s", mergeHead); err == nil {
				ctx.CommitSubject = strings.TrimSpace(sub)
			}
			ctx.TheirsLabel = fmt.Sprintf("Incoming (%s)", ctx.CommitHash)
		}
	} else if state == "cherry-picking" {
		cpHead := readTrim(filepath.Join(gitDir, "CHERRY_PICK_HEAD"))
		if cpHead != "" {
			if len(cpHead) > 7 {
				ctx.CommitHash = cpHead[:7]
			} else {
				ctx.CommitHash = cpHead
			}
			if sub, _, err := runGit(root, "", "log", "-1", "--format=%s", cpHead); err == nil {
				ctx.CommitSubject = strings.TrimSpace(sub)
			}
			ctx.TheirsLabel = fmt.Sprintf("Cherry-pick (%s)", ctx.CommitHash)
		}
	}

	return ctx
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
	workingStr := ""
	if err == nil {
		workingStr = string(workingBytes)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read conflicted file: %w", err)
	}

	textMerge := false
	if stages := conflictStages(root, relPath); stages[2] != "" && stages[3] != "" {
		textMerge = true
		for _, mode := range stages {
			if mode != "100644" && mode != "100755" {
				textMerge = false
			}
		}
		if hasNullByte(baseBytes) || hasNullByte(oursBytes) || hasNullByte(theirsBytes) {
			textMerge = false
		}
	}

	return &ConflictFile{
		TextMerge:       textMerge,
		EditedSinceStop: editedSinceStop(root, abs),
		Path:            relPath,
		Language:        workspace.DetectLanguage(relPath),
		BaseContent:     string(baseBytes),
		OursContent:     string(oursBytes),
		TheirsContent:   string(theirsBytes),
		WorkingContent:  workingStr,
		Chunks:          parseConflictChunks(workingStr),
		Context:         readConflictContext(root),
	}, nil
}

// editedSinceStop reports whether the working file is newer than MERGE_MSG, which git writes
// right after it has written the conflicted files (merge, rebase, cherry-pick and revert all
// leave it). Without MERGE_MSG, or without the file, nothing can be told and it returns false.
func editedSinceStop(root, abs string) bool {
	out, _, err := runGit(root, "", "rev-parse", "--git-path", "MERGE_MSG")
	if err != nil {
		return false
	}
	msgPath := strings.TrimSpace(out)
	if !filepath.IsAbs(msgPath) {
		msgPath = filepath.Join(root, msgPath)
	}
	msg, err := os.Stat(msgPath)
	if err != nil {
		return false
	}
	file, err := os.Stat(abs)
	if err != nil {
		return false
	}
	return file.ModTime().After(msg.ModTime())
}

// ListResolvedConflicts returns the files that were in conflict in the operation in progress
// and have been resolved since (git keeps their original stages as "resolve-undo" data in the
// index). Outside a merge, rebase, cherry-pick or revert it returns nothing: git keeps that
// data after a merge commit, and by then there is nothing left to undo.
func (s *Service) ListResolvedConflicts(repoRoot string) ([]string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []string{}, nil
	}
	if detectRepoState(root) == "normal" {
		return []string{}, nil
	}
	return resolveUndoPaths(root), nil
}

// resolveUndoPaths lists the paths with resolve-undo data, without duplicates. An old git
// without `ls-files --resolve-undo` yields an empty list.
func resolveUndoPaths(root string) []string {
	paths := []string{}
	out, _, err := runGit(root, "", "ls-files", "-z", "--resolve-undo")
	if err != nil {
		return paths
	}
	seen := map[string]bool{}
	for _, rec := range strings.Split(out, "\x00") {
		_, path, ok := strings.Cut(rec, "\t")
		if !ok || path == "" || seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	return paths
}

// RevertConflictResolution puts a resolved file back into conflict (`git checkout -m`): the
// conflict stages return to the index and the file gets its conflict markers again. The
// resolution in the working tree is lost, so the UI confirms first. Refused outside an
// operation in progress and for a file git has no resolve-undo data for.
func (s *Service) RevertConflictResolution(repoRoot string, relPath string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if detectRepoState(root) == "normal" {
		return errors.New("no merge, rebase, cherry-pick or revert in progress")
	}
	if !slices.Contains(resolveUndoPaths(root), relPath) {
		return fmt.Errorf("%s has no conflict resolution to revert", relPath)
	}
	_, err := runGitOK(root, "checkout", "-m", "--", relPath)
	return err
}

// hasUnresolvedConflictMarkers reports leftover conflict markers. Every conflict block starts
// with "<<<<<<<" and ends with ">>>>>>>", and half a block is still a conflict, so those two
// are enough. A bare "=======" is deliberately not a marker: on its own it is ordinary text,
// e.g. a Markdown heading underline.
func hasUnresolvedConflictMarkers(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSuffix(line, "\r")
		for _, m := range []string{"<<<<<<<", ">>>>>>>"} {
			if line == m || strings.HasPrefix(line, m+" ") {
				return true
			}
		}
	}
	return false
}

// ResolveConflict writes the resolved file contents and optionally stages the file to mark conflict resolved.
// Refuses to write or stage if unresolved conflict markers (<<<<<<</=======/>>>>>>>) are still present!
func (s *Service) ResolveConflict(repoRoot string, relPath string, resolvedContent string, stageAfter bool) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}

	if hasUnresolvedConflictMarkers(resolvedContent) {
		return errors.New("cannot apply resolution: file still contains unresolved conflict markers")
	}

	abs := filepath.Join(root, filepath.FromSlash(relPath))
	// An existing file keeps its mode (os.WriteFile only applies perm when creating). A file
	// that is missing from the working tree (one side deleted it) is recreated executable when
	// either side had it executable, so resolving a conflict in a script keeps it runnable.
	perm := os.FileMode(0o644)
	for _, mode := range conflictStages(root, relPath) {
		if mode == "100755" {
			perm = 0o755
		}
	}
	if err := os.WriteFile(abs, []byte(resolvedContent), perm); err != nil {
		return fmt.Errorf("write resolved file: %w", err)
	}

	if stageAfter {
		if _, err := runGitOK(root, "add", "--", relPath); err != nil {
			return err
		}
	}
	return nil
}

// CompleteMerge creates the merge commit after all merge conflicts have been resolved.
func (s *Service) CompleteMerge(repoRoot string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, err := runGitOK(root, "commit", "--no-edit")
	return err
}

// AbortCherryPick aborts an in-progress cherry-pick.
func (s *Service) AbortCherryPick(repoRoot string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, err := runGitOK(root, "cherry-pick", "--abort")
	if err == nil {
		opAborted(root)
	}
	return err
}

// AbortOperation cleanly aborts whatever Git conflict operation is currently in progress
// (rebase, merge, cherry-pick, or revert) — even if the user already partially resolved/staged some files —
// restoring the branch, HEAD, and all working tree files back to their state before the operation started.
func (s *Service) AbortOperation(repoRoot string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	defer func() {
		if err == nil {
			opAborted(root)
		}
	}()
	state := detectRepoState(root)
	switch state {
	case "rebasing":
		if amInProgress(root) {
			if _, err := runGitOK(root, "am", "--abort"); err != nil {
				return "", err
			}
			return "Applying patches (git am) aborted — restored original branch and files", nil
		}
		if _, err := runGitOK(root, "rebase", "--abort"); err != nil {
			return "", err
		}
		cleanupRebaseMessages(root)
		return "Rebase aborted — restored original branch and files", nil
	case "merging":
		if _, err := runGitOK(root, "merge", "--abort"); err != nil {
			if _, err2 := runGitOK(root, "reset", "--merge"); err2 != nil {
				return "", err
			}
		}
		return "Merge aborted — restored original files", nil
	case "cherry-picking":
		if _, err := runGitOK(root, "cherry-pick", "--abort"); err != nil {
			return "", err
		}
		return "Cherry-pick aborted — restored original files", nil
	case "reverting":
		if _, err := runGitOK(root, "revert", "--abort"); err != nil {
			return "", err
		}
		return "Revert aborted — restored original files", nil
	default:
		return "No operation in progress", nil
	}
}

// MergeBranch merges targetBranch into the currently checked-out branch.
// Returns a status string ("merged" or "conflicts") so UI can open 3-way merge when needed.
func (s *Service) MergeBranch(repoRoot string, targetBranch string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	done := beginOp(root, "Merge")
	defer func() { done(res, err) }()
	before := headCommit(root)
	out, errOut, err := runGit(root, "", "merge", targetBranch)
	if err != nil {
		combined := out + "\n" + errOut
		if strings.Contains(combined, "CONFLICT") || detectRepoState(root) == "merging" {
			return "conflicts", nil
		}
		return "", errors.New(strings.TrimSpace(combined))
	}
	// "Already up to date": git succeeds without doing anything. Don't call that a merge.
	if before != "" && headCommit(root) == before {
		return ResultUpToDate, nil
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
	if err == nil {
		opAborted(root)
	}
	return err
}

// CherryPick applies a single commit onto the current branch.
func (s *Service) CherryPick(repoRoot string, hash string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	done := beginOp(root, "Cherry-Pick")
	defer func() { done(res, err) }()
	out, errOut, err := runGit(root, "", "cherry-pick", hash)
	if err != nil {
		combined := out + "\n" + errOut
		if strings.Contains(combined, "CONFLICT") || hasUnmergedFiles(root) {
			return "conflicts", nil
		}
		// The commit is already on the branch: git stops with an empty cherry-pick in progress.
		if skipped, serr := skipEmptyCherryPicks(root, 1); serr == nil && skipped > 0 {
			if detectRepoState(root) == "normal" {
				return ResultAlreadyApplied, nil
			}
			return "conflicts", nil
		}
		return "", errors.New(strings.TrimSpace(combined))
	}
	return "ok", nil
}

// RevertCommit creates a new commit reverting the specified commit.
func (s *Service) RevertCommit(repoRoot string, hash string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	done := beginOp(root, "Revert")
	defer func() { done(res, err) }()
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
func (s *Service) ResetBranch(repoRoot string, targetHash string, mode string) (err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	done := beginOp(root, "Reset")
	defer func() { done("", err) }()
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
	_, err = runGitOK(root, "reset", flag, targetHash)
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
		"log", "--decorate=full", "--follow", fmt.Sprintf("-n%d", limit), "--format="+format, "--", relPath,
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

// conflictStages returns the file mode of each index stage of a conflicted path
// (1 = common base, 2 = ours, 3 = theirs). A side that deleted the file has no stage.
func conflictStages(root, relPath string) map[int]string {
	stages := map[int]string{}
	out, _, err := runGit(root, "", "ls-files", "--unmerged", "--", relPath)
	if err != nil {
		return stages
	}
	for _, line := range strings.Split(out, "\n") {
		// "<mode> <object> <stage>\t<path>"
		meta, _, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 3 {
			continue
		}
		if n, err := strconv.Atoi(f[2]); err == nil {
			stages[n] = f[0]
		}
	}
	return stages
}

// AcceptConflictSide resolves a conflicted file directly using "ours" (yours/local) or "theirs" (incoming) and stages it.
// When the chosen side deleted the file, accepting it removes the file. The file is only ever
// removed in that case: any other failure is returned and leaves the file alone.
func (s *Service) AcceptConflictSide(repoRoot string, relPath string, side string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	flag, stage := "", 0
	switch strings.ToLower(strings.TrimSpace(side)) {
	case "ours", "yours", "local":
		flag, stage = "--ours", 2
	case "theirs", "incoming":
		flag, stage = "--theirs", 3
	default:
		return fmt.Errorf("invalid conflict side: %s", side)
	}
	stages := conflictStages(root, relPath)
	if len(stages) == 0 {
		return fmt.Errorf("%s is not in conflict", relPath)
	}
	if _, present := stages[stage]; !present {
		// Modify/delete conflict and the chosen side is the deletion.
		_, err := runGitOK(root, "rm", "--quiet", "--force", "--", relPath)
		return err
	}
	if _, err := runGitOK(root, "checkout", flag, "--", relPath); err != nil {
		return err
	}
	_, err := runGitOK(root, "add", "--", relPath)
	return err
}

// GetRebaseTodoFromCommit prepares an interactive rebase starting AT commitHash (inclusive, "Interactively Rebase from Here...").
func (s *Service) GetRebaseTodoFromCommit(repoRoot string, commitHash string) (*RebasePlan, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	h := strings.TrimSpace(commitHash)
	if h == "" {
		return nil, errors.New("commit hash is empty")
	}
	onto := "--root"
	if pOut, _, err := runGit(root, "", "rev-parse", h+"^"); err == nil && strings.TrimSpace(pOut) != "" {
		onto = strings.TrimSpace(pOut)
	}
	// Refuse here, before the dialog opens: a plain `rebase -i` would flatten merges in the
	// range, and a commit from another branch would be replayed as a no-op.
	if err := checkRewritable(root, onto, h); err != nil {
		return nil, err
	}
	items, err := s.GetRebaseTodo(root, onto)
	if err != nil {
		return nil, err
	}
	return &RebasePlan{
		OntoHash: onto,
		FromHash: h,
		Items:    items,
	}, nil
}

// GetRebaseTodo returns commits in chronological order (oldest -> newest) from ontoHash..HEAD.
func (s *Service) GetRebaseTodo(repoRoot string, ontoHash string) ([]RebaseTodoItem, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}

	const fieldSep = "\x1f"
	const recSep = "\x1e"
	format := strings.Join([]string{"%H", "%h", "%s", "%B", "%an", "%ar"}, fieldSep) + recSep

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
		if len(parts) < 6 {
			continue
		}
		fullMsg := strings.TrimSpace(parts[3])
		if fullMsg == "" {
			fullMsg = parts[2]
		}
		items = append(items, RebaseTodoItem{
			Hash:       parts[0],
			ShortHash:  parts[1],
			Subject:    parts[2],
			Body:       fullMsg,
			Author:     parts[4],
			RelDate:    parts[5],
			Action:     "pick",
			NewMessage: fullMsg,
		})
	}
	return items, nil
}

// ExecuteInteractiveRebase performs a non-interactive `git rebase -i --autostash` using the caller's exact todo list.
// Supports pick, reword, squash (single or multi-commit chains), fixup, drop, and commit reordering!
func (s *Service) ExecuteInteractiveRebase(repoRoot string, ontoHash string, items []RebaseTodoItem) (string, error) {
	if root, ok := resolveGitRoot(repoRoot); ok {
		if err := checkRewritable(root, ontoHash); err != nil {
			return "", err
		}
	}
	return s.executeInteractiveRebase(repoRoot, "Interactive Rebase", ontoHash, items)
}

// executeInteractiveRebase is ExecuteInteractiveRebase recorded under opName for Undo Last
// Operation (Drop Commit, Squash, ...).
func (s *Service) executeInteractiveRebase(repoRoot string, opName string, ontoHash string, items []RebaseTodoItem) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if len(items) == 0 {
		return "", errors.New("rebase todo list is empty")
	}
	done := beginOp(root, opName)
	defer func() { done(res, err) }()

	// Normalize actions & validate.
	normalized := make([]RebaseTodoItem, len(items))
	for i, it := range items {
		act := strings.ToLower(strings.TrimSpace(it.Action))
		switch act {
		case "pick", "reword", "squash", "fixup", "drop":
		default:
			return "", fmt.Errorf("unsupported rebase action: %s", it.Action)
		}
		it.Action = act
		normalized[i] = it
	}

	tmpDir, err := os.MkdirTemp("", "scarp-rebase-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	var todoBuf strings.Builder
	// Commit -> message for the reword commits and the last squash of each group: git asks the
	// editor for exactly those (see rebase_messages.go).
	msgs := map[string]string{}
	setMsg := func(hash, msg string) {
		m := strings.TrimSpace(msg)
		if m == "" {
			m = "rebased commit"
		}
		msgs[hash] = m
	}

	// Emit todo lines with exact 1-to-1 GIT_EDITOR alignment for contiguous squash/fixup chains.
	// In git rebase -i, a chain like `pick A; squash B; squash C` invokes GIT_EDITOR ONCE at the end of the chain.
	// By emitting intermediate squashes as `fixup` and the final squash as `squash` with the combined message,
	// we guarantee GIT_EDITOR is invoked exactly once per squash group with the user's exact edited message.
	i := 0
	for i < len(normalized) {
		it := normalized[i]
		if it.Action == "drop" {
			todoBuf.WriteString(fmt.Sprintf("drop %s %s\n", it.Hash, it.Subject))
			i++
			continue
		}

		// Look ahead for any following squash/fixup (allowing dropped items in between).
		j := i + 1
		lastSquash := -1
		for j < len(normalized) {
			a := normalized[j].Action
			if a == "squash" {
				lastSquash = j
				j++
			} else if a == "fixup" || a == "drop" {
				j++
			} else {
				break
			}
		}

		if lastSquash == -1 {
			// No squash in this group (only optional fixups/drops).
			todoBuf.WriteString(fmt.Sprintf("%s %s %s\n", it.Action, it.Hash, it.Subject))
			if it.Action == "reword" {
				msg := strings.TrimSpace(it.NewMessage)
				if msg == "" {
					msg = it.Subject
				}
				setMsg(it.Hash, msg)
			}
			for k := i + 1; k < j; k++ {
				todoBuf.WriteString(fmt.Sprintf("%s %s %s\n", normalized[k].Action, normalized[k].Hash, normalized[k].Subject))
			}
		} else {
			// Group has at least one squash -> base commit is picked (no separate reword prompt),
			// intermediate squashes become fixup, and lastSquash stays `squash` with the combined message.
			todoBuf.WriteString(fmt.Sprintf("pick %s %s\n", it.Hash, it.Subject))
			var defaultCombined []string
			if b := strings.TrimSpace(it.NewMessage); b != "" {
				defaultCombined = append(defaultCombined, b)
			} else if s := strings.TrimSpace(it.Subject); s != "" {
				defaultCombined = append(defaultCombined, s)
			}

			for k := i + 1; k < j; k++ {
				cur := normalized[k]
				if cur.Action == "drop" {
					todoBuf.WriteString(fmt.Sprintf("drop %s %s\n", cur.Hash, cur.Subject))
				} else if cur.Action == "fixup" {
					todoBuf.WriteString(fmt.Sprintf("fixup %s %s\n", cur.Hash, cur.Subject))
				} else if k < lastSquash {
					todoBuf.WriteString(fmt.Sprintf("fixup %s %s\n", cur.Hash, cur.Subject))
					if s := strings.TrimSpace(cur.NewMessage); s != "" {
						defaultCombined = append(defaultCombined, s)
					}
				} else {
					// k == lastSquash
					todoBuf.WriteString(fmt.Sprintf("squash %s %s\n", cur.Hash, cur.Subject))
					finalMsg := strings.TrimSpace(cur.NewMessage)
					if finalMsg == "" {
						finalMsg = strings.Join(defaultCombined, "\n\n")
					}
					setMsg(cur.Hash, finalMsg)
				}
			}
		}
		i = j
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

	// The messages outlive this call: a Continue after a conflict still needs them.
	msgEditorScript, err := prepareRebaseMessages(root, msgs)
	if err != nil {
		return "", err
	}
	defer cleanupRebaseMessages(root)

	args := []string{"-C", root, "rebase", "-i", "--autostash"}
	if strings.TrimSpace(ontoHash) == "" || ontoHash == "--root" {
		args = append(args, "--root")
	} else {
		args = append(args, ontoHash)
	}

	autostashFailed := autostashGuard(root)
	unlock, err := lockRepo(context.Background(), root, lockWorktree)
	if err != nil {
		return "", err
	}
	defer unlock()
	cmd := exec.Command("git", append(append(restrictedArgs(root), signingArgs(currentPreferences())...), args...)...)
	cmd.Env = gitEnv(
		"GIT_SEQUENCE_EDITOR="+seqScript,
		"GIT_EDITOR="+msgEditorScript,
	)
	started := time.Now()
	outBytes, err := cmd.CombinedOutput()
	out := string(outBytes)
	// The todo list goes into the Git Console / log too: it is what Scarp asked git to do.
	recordGitConsole(root, args[2:], "todo:\n"+todoBuf.String()+"\n"+out, "", err, time.Since(started))
	if err != nil {
		if strings.Contains(out, "CONFLICT") || detectRepoState(root) == "rebasing" {
			return ResultConflicts, nil
		}
		return "", errors.New(strings.TrimSpace(out))
	}
	if autostashFailed(out) {
		return ResultAutostashConflicts, nil
	}
	return "ok", nil
}

// RebaseOnto rebases the current branch onto the specified upstream branch/ref/commit.
// Returns "ok", "conflicts", or an error.
func (s *Service) RebaseOnto(repoRoot string, upstream string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	done := beginOp(root, "Rebase")
	defer func() { done(res, err) }()
	target := strings.TrimSpace(upstream)
	if target == "" {
		return "", errors.New("rebase target is empty")
	}
	autostashFailed := autostashGuard(root)
	out, errOut, err := runGit(root, "", "rebase", "--autostash", target)
	if err != nil {
		combined := strings.TrimSpace(out + "\n" + errOut)
		if strings.Contains(combined, "CONFLICT") || detectRepoState(root) == "rebasing" {
			return ResultConflicts, nil
		}
		return "", errors.New(combined)
	}
	if autostashFailed(out + errOut) {
		return ResultAutostashConflicts, nil
	}
	combined := strings.ToLower(out + "\n" + errOut)
	if strings.Contains(combined, "is up to date") {
		return "up-to-date", nil
	}
	return "ok", nil
}

// CheckoutAndRebase checks out branch and rebases it onto ontoRef ("Checkout and Rebase onto '<current>'").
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
func (s *Service) PullRebase(repoRoot string, remoteBranch string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	done := beginOp(root, "Pull")
	defer func() { done(res, err) }()
	args := []string{"pull", "--rebase", "--autostash"}
	rb := strings.TrimSpace(remoteBranch)
	if rb != "" {
		if idx := strings.Index(rb, "/"); idx != -1 {
			args = append(args, rb[:idx], rb[idx+1:])
		} else {
			args = append(args, "origin", rb)
		}
	}
	autostashFailed := autostashGuard(root)
	out, errOut, err := runGit(root, "", args...)
	combined := strings.TrimSpace(out + "\n" + errOut)
	if err != nil {
		if strings.Contains(combined, "CONFLICT") || detectRepoState(root) == "rebasing" {
			return ResultConflicts, nil
		}
		return "", errors.New(combined)
	}
	if autostashFailed(combined) {
		return ResultAutostashConflicts, nil
	}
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
	cmd := "rebase"
	if amInProgress(root) {
		cmd = "am"
	}
	_, err := runGitOK(root, cmd, "--abort")
	if err == nil {
		opAborted(root)
		cleanupRebaseMessages(root)
	}
	return err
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
