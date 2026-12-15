package git

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"scarp/internal/workspace"
)

// defaultRemoteName returns the first configured remote, preferring "origin".
func defaultRemoteName(root string) string {
	out, _, err := runGit(root, "", "remote")
	if err != nil {
		return "origin"
	}
	remotes := strings.Fields(out)
	if len(remotes) == 0 {
		return "origin"
	}
	for _, r := range remotes {
		if r == "origin" {
			return "origin"
		}
	}
	return remotes[0]
}

// splitRemoteBranch splits "origin/feat/x" into ("origin", "feat/x") using actual configured remotes.
func splitRemoteBranch(root string, full string) (string, string) {
	full = strings.TrimSpace(strings.TrimPrefix(full, "refs/remotes/"))
	out, _, err := runGit(root, "", "remote")
	if err == nil {
		remotes := strings.Fields(out)
		// Match longest remote name first so "origin-2/foo" isn't misread as "origin".
		sort.Slice(remotes, func(i, j int) bool { return len(remotes[i]) > len(remotes[j]) })
		for _, r := range remotes {
			if strings.HasPrefix(full, r+"/") {
				return r, strings.TrimPrefix(full, r+"/")
			}
		}
	}
	if idx := strings.Index(full, "/"); idx != -1 {
		return full[:idx], full[idx+1:]
	}
	return defaultRemoteName(root), full
}

// DeleteRemoteBranch deletes a branch on the remote server (`git push <remote> --delete <branch>`).
// If remote is empty, remoteBranch may be "origin/feat/foo" and will be split automatically.
func (s *Service) DeleteRemoteBranch(repoRoot string, remote string, remoteBranch string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(remote, remoteBranch); err != nil {
		return "", err
	}
	remote = strings.TrimSpace(remote)
	remoteBranch = strings.TrimSpace(remoteBranch)
	if remoteBranch == "" {
		return "", errors.New("remote branch name is required")
	}
	if remote == "" {
		remote, remoteBranch = splitRemoteBranch(root, remoteBranch)
	}
	if remote == "" || remoteBranch == "" {
		return "", errors.New("could not determine remote and branch name")
	}
	out, errOut, err := runGit(root, "", "push", remote, "--delete", remoteBranch)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	// Prune the remote-tracking ref locally if git didn't already remove it.
	_, _, _ = runGit(root, "", "branch", "-d", "-r", remote+"/"+remoteBranch)
	return fmt.Sprintf("Deleted remote branch %s/%s", remote, remoteBranch), nil
}

// FetchPrune fetches all remotes, prunes deleted remote-tracking branches, and updates tags.
func (s *Service) FetchPrune(repoRoot string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	out, errOut, err := runGit(root, "", "fetch", "--all", "--prune", "--prune-tags", "--tags")
	if err != nil {
		// Older git versions may not support --prune-tags together with --tags; fall back gracefully.
		out, errOut, err = runGit(root, "", "fetch", "--all", "--prune", "--tags")
		if err != nil {
			return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
		}
	}
	combined := strings.TrimSpace(out + "\n" + errOut)
	if combined == "" {
		combined = "Fetched & pruned all remotes"
	}
	return combined, nil
}

// CheckoutTag checks out a tag in detached HEAD state.
func (s *Service) CheckoutTag(repoRoot string, tagName string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(tagName); err != nil {
		return err
	}
	tagName = strings.TrimSpace(tagName)
	if tagName == "" {
		return errors.New("tag name is required")
	}
	_, err := runGitOK(root, "checkout", "tags/"+tagName)
	return err
}

// PushTag pushes a single tag to the given remote (defaults to origin).
func (s *Service) PushTag(repoRoot string, remote string, tagName string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(remote, tagName); err != nil {
		return "", err
	}
	tagName = strings.TrimSpace(tagName)
	if tagName == "" {
		return "", errors.New("tag name is required")
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		remote = defaultRemoteName(root)
	}
	out, errOut, err := runGit(root, "", "push", remote, "refs/tags/"+tagName)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	return fmt.Sprintf("Pushed tag %s to %s", tagName, remote), nil
}

// DeleteLocalTag deletes a local Git tag (`git tag -d <tag>`).
func (s *Service) DeleteLocalTag(repoRoot string, tagName string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(tagName); err != nil {
		return err
	}
	tagName = strings.TrimSpace(tagName)
	if tagName == "" {
		return errors.New("tag name is required")
	}
	_, err := runGitOK(root, "tag", "-d", tagName)
	return err
}

// DeleteRemoteTag deletes a tag on the remote server (`git push <remote> --delete refs/tags/<tag>`).
func (s *Service) DeleteRemoteTag(repoRoot string, remote string, tagName string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(remote, tagName); err != nil {
		return "", err
	}
	tagName = strings.TrimSpace(tagName)
	if tagName == "" {
		return "", errors.New("tag name is required")
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		remote = defaultRemoteName(root)
	}
	out, errOut, err := runGit(root, "", "push", remote, "--delete", "refs/tags/"+tagName)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	return fmt.Sprintf("Deleted remote tag %s from %s", tagName, remote), nil
}

// CheckoutFileFromCommit restores a single file from any commit (or commit^) into the working tree.
func (s *Service) CheckoutFileFromCommit(repoRoot string, ref string, relPath string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(ref); err != nil {
		return err
	}
	ref = strings.TrimSpace(ref)
	relPath = strings.TrimSpace(relPath)
	if ref == "" || relPath == "" {
		return errors.New("commit ref and file path are required")
	}
	_, err := runGitOK(root, "checkout", ref, "--", relPath)
	return err
}

// CompareBranches compares baseRef (default HEAD) against targetRef, returning exclusive commits
// on each side and the aggregated file diff between baseRef and targetRef.
func (s *Service) CompareBranches(repoRoot string, baseRef string, targetRef string) (*BranchCompareResult, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(baseRef, targetRef); err != nil {
		return nil, err
	}
	baseRef = strings.TrimSpace(baseRef)
	targetRef = strings.TrimSpace(targetRef)
	if targetRef == "" {
		return nil, errors.New("target branch or ref is required")
	}
	if baseRef == "" {
		if out, err := runGitOK(root, "rev-parse", "--abbrev-ref", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
			baseRef = strings.TrimSpace(out)
		} else {
			baseRef = "HEAD"
		}
	}

	// Resolve both refs up front: a typo must surface as an error, not as "no differences".
	for _, ref := range []string{baseRef, targetRef} {
		if _, err := runGitOK(root, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}"); err != nil {
			return nil, fmt.Errorf("unknown branch or ref %q", ref)
		}
	}

	targetOnly := parseSimpleCommitLog(root, baseRef+".."+targetRef, 200)
	baseOnly := parseSimpleCommitLog(root, targetRef+".."+baseRef, 200)
	files, err := diffFilesBetweenRefs(root, baseRef, targetRef)
	if err != nil {
		return nil, fmt.Errorf("diff %s..%s: %w", baseRef, targetRef, err)
	}
	if files == nil {
		files = []CommitFileChange{}
	}

	return &BranchCompareResult{
		BaseRef:    baseRef,
		TargetRef:  targetRef,
		TargetOnly: targetOnly,
		BaseOnly:   baseOnly,
		Files:      files,
	}, nil
}

func parseSimpleCommitLog(root string, revRange string, limit int) []CommitEntry {
	const fieldSep = "\x1f"
	const recSep = "\x1e"
	format := strings.Join([]string{"%H", "%h", "%P", "%an", "%ae", "%aI", "%ar", "%s", "%D"}, fieldSep) + recSep

	out, _, err := runGit(root, "", "log", "--decorate=full", fmt.Sprintf("-n%d", limit), "--format="+format, "--end-of-options", revRange)
	if err != nil || strings.TrimSpace(out) == "" {
		return []CommitEntry{}
	}
	entries := make([]CommitEntry, 0)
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
		entries = append(entries, CommitEntry{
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
	return entries
}

// GetMultiCommitFiles aggregates all files touched across a set of selected commits.
// Returns combined status and line stats across the selected commits.
func (s *Service) GetMultiCommitFiles(repoRoot string, hashes []string) ([]CommitFileChange, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(hashes...); err != nil {
		return nil, err
	}
	if len(hashes) == 0 {
		return []CommitFileChange{}, nil
	}
	if len(hashes) == 1 {
		d, err := s.GetCommitDetail(root, hashes[0])
		if err != nil {
			return nil, err
		}
		return d.Files, nil
	}

	// Order hashes oldest-first by commit timestamp so aggregated statuses reflect chronological order.
	ordered := orderHashesOldestFirst(root, hashes)
	oldest := ordered[0]
	newest := ordered[len(ordered)-1]

	// Fast path: if oldest is an ancestor of newest and all selected commits form a contiguous chain,
	// diff oldest^..newest directly for exact net additions/deletions.
	if isContiguousChain(root, ordered) {
		baseRef := oldest + "^"
		if _, _, err := runGit(root, "", "rev-parse", "--verify", baseRef); err != nil {
			baseRef = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
		}
		files, err := diffFilesBetweenRefs(root, baseRef, newest)
		if err == nil {
			if files == nil {
				files = []CommitFileChange{}
			}
			return files, nil
		}
	}

	// General path: union per-commit changed files in chronological order.
	byPath := make(map[string]*CommitFileChange)
	orderPaths := make([]string, 0)
	for _, h := range ordered {
		d, err := s.GetCommitDetail(root, h)
		if err != nil {
			continue
		}
		for _, f := range d.Files {
			if existing, ok := byPath[f.Path]; ok {
				existing.Additions += f.Additions
				existing.Deletions += f.Deletions
				if f.Status == "D" || existing.Status != "A" {
					existing.Status = f.Status
				}
			} else {
				cp := f
				byPath[f.Path] = &cp
				orderPaths = append(orderPaths, f.Path)
			}
		}
	}
	sort.Strings(orderPaths)
	res := make([]CommitFileChange, 0, len(orderPaths))
	for _, p := range orderPaths {
		res = append(res, *byPath[p])
	}
	return res, nil
}

// GetMultiCommitFileDiff returns side-by-side diff for relPath across multiple selected commits
// (comparing parent of oldest selected commit against newest selected commit).
func (s *Service) GetMultiCommitFileDiff(repoRoot string, hashes []string, relPath string) (*FileDiff, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(hashes...); err != nil {
		return nil, err
	}
	if len(hashes) == 0 {
		return nil, errors.New("no commits selected")
	}
	if len(hashes) == 1 {
		return s.GetCommitFileDiff(root, hashes[0], relPath)
	}
	ordered := orderHashesOldestFirst(root, hashes)
	oldest := ordered[0]
	newest := ordered[len(ordered)-1]

	baseRef := oldest + "^"
	if _, _, err := runGit(root, "", "rev-parse", "--verify", baseRef); err != nil {
		baseRef = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	}
	return s.GetRangeFileDiff(root, baseRef, newest, relPath)
}

func orderHashesOldestFirst(root string, hashes []string) []string {
	type timed struct {
		hash string
		ts   int64
		idx  int
	}
	items := make([]timed, 0, len(hashes))
	seen := make(map[string]bool, len(hashes))
	for i, h := range hashes {
		h = strings.TrimSpace(h)
		if h == "" || seen[h] {
			continue
		}
		seen[h] = true
		var ts int64
		if out, _, err := runGit(root, "", "show", "-s", "--format=%ct", h); err == nil {
			ts, _ = strconv.ParseInt(strings.TrimSpace(out), 10, 64)
		}
		items = append(items, timed{hash: h, ts: ts, idx: i})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].ts != items[j].ts {
			return items[i].ts < items[j].ts
		}
		// Preserve reverse of UI order (Git Log is newest-first) when timestamps tie.
		return items[i].idx > items[j].idx
	})
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.hash
	}
	return out
}

func isContiguousChain(root string, oldestFirst []string) bool {
	if len(oldestFirst) < 2 {
		return true
	}
	for i := 1; i < len(oldestFirst); i++ {
		out, _, err := runGit(root, "", "rev-parse", oldestFirst[i]+"^")
		if err != nil {
			return false
		}
		parent := strings.TrimSpace(out)
		if !strings.HasPrefix(parent, oldestFirst[i-1]) && !strings.HasPrefix(oldestFirst[i-1], parent) {
			return false
		}
	}
	return true
}

// CherryPickCommits cherry-picks multiple commits in chronological (oldest-first) order.
// Returns "CONFLICT" if any cherry-pick hits merge conflicts so the 3-way merge window opens.
func (s *Service) CherryPickCommits(repoRoot string, hashes []string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	done := beginOp(root, "Cherry-Pick")
	defer func() { done(res, err) }()
	if err := rejectOptionLikeArgs(hashes...); err != nil {
		return "", err
	}
	ordered := orderHashesOldestFirst(root, hashes)
	if len(ordered) == 0 {
		return "", errors.New("no commits selected")
	}
	args := append([]string{"cherry-pick"}, ordered...)
	before := headCommit(root)
	out, errOut, err := runGit(root, "", args...)
	skipped := 0
	if err != nil {
		combined := strings.TrimSpace(errOut + "\n" + out)
		if !hasUnmergedFiles(root) && detectRepoState(root) == "cherry-picking" {
			// Commits already on the branch stop git with an empty cherry-pick: skip them and
			// go on with the rest instead of leaving the repository half-way.
			skipped, err = skipEmptyCherryPicks(root, len(ordered))
			if err != nil {
				return "", err
			}
		}
		if hasUnmergedFiles(root) {
			return "CONFLICT", nil
		}
		if skipped == 0 || detectRepoState(root) != "normal" {
			return "", errors.New(combined)
		}
	}
	if skipped > 0 && headCommit(root) == before {
		return ResultAlreadyApplied, nil
	}
	if skipped > 0 {
		return fmt.Sprintf("Cherry-picked %d commit(s); %d already on this branch were skipped", len(ordered)-skipped, skipped), nil
	}
	return fmt.Sprintf("Cherry-picked %d commit(s)", len(ordered)), nil
}

// DropCommits removes multiple commits from the current branch via automated interactive rebase.
func (s *Service) DropCommits(repoRoot string, hashes []string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(hashes...); err != nil {
		return "", err
	}
	ordered := orderHashesOldestFirst(root, hashes)
	if len(ordered) == 0 {
		return "", errors.New("no commits selected")
	}
	oldest := ordered[0]
	ontoOut, _, err := runGit(root, "", "rev-parse", oldest+"^")
	if err != nil {
		return "", errors.New("cannot drop the root commit")
	}
	onto := strings.TrimSpace(ontoOut)
	if err := checkRewritable(root, onto, ordered...); err != nil {
		return "", err
	}
	todo, err := s.GetRebaseTodo(root, onto)
	if err != nil {
		return "", err
	}
	dropSet := make(map[string]bool, len(ordered))
	for _, h := range ordered {
		dropSet[h] = true
	}
	dropped := 0
	for i := range todo {
		for h := range dropSet {
			if strings.HasPrefix(todo[i].Hash, h) || strings.HasPrefix(h, todo[i].Hash) {
				todo[i].Action = "drop"
				dropped++
				break
			}
		}
	}
	if dropped == 0 {
		return "", errors.New("selected commits are not on the current branch")
	}
	res, err := s.executeInteractiveRebase(root, "Drop Commits", onto, todo)
	if err == nil && res == "ok" {
		err = checkDropped(root, ordered...)
	}
	return res, err
}

// SquashCommits squashes multiple selected commits on the current branch into one commit with newMessage.
func (s *Service) SquashCommits(repoRoot string, hashes []string, newMessage string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(hashes...); err != nil {
		return "", err
	}
	ordered := orderHashesOldestFirst(root, hashes)
	if len(ordered) < 2 {
		return "", errors.New("select at least 2 commits to squash")
	}
	oldest := ordered[0]
	ontoOut, _, err := runGit(root, "", "rev-parse", oldest+"^")
	if err != nil {
		return "", errors.New("cannot squash across the root commit")
	}
	onto := strings.TrimSpace(ontoOut)
	if err := checkRewritable(root, onto, ordered...); err != nil {
		return "", err
	}
	todo, err := s.GetRebaseTodo(root, onto)
	if err != nil {
		return "", err
	}

	targetSet := make(map[string]bool, len(ordered))
	for _, h := range ordered {
		targetSet[h] = true
	}

	// Move all selected commits together right after the oldest selected commit so even non-adjacent selections squash cleanly.
	var reordered []RebaseTodoItem
	var selectedItems []RebaseTodoItem
	insertAt := -1
	for _, it := range todo {
		matched := false
		for h := range targetSet {
			if strings.HasPrefix(it.Hash, h) || strings.HasPrefix(h, it.Hash) {
				matched = true
				break
			}
		}
		if matched {
			if insertAt == -1 {
				insertAt = len(reordered)
			}
			selectedItems = append(selectedItems, it)
		} else {
			reordered = append(reordered, it)
		}
	}
	if len(selectedItems) < 2 {
		return "", errors.New("selected commits must be on the current branch")
	}

	msg := strings.TrimSpace(newMessage)
	if msg != "" {
		selectedItems[0].Action = "reword"
		selectedItems[0].NewMessage = msg
	} else {
		selectedItems[0].Action = "pick"
	}
	for i := 1; i < len(selectedItems); i++ {
		selectedItems[i].Action = "fixup"
	}

	finalTodo := make([]RebaseTodoItem, 0, len(todo))
	finalTodo = append(finalTodo, reordered[:insertAt]...)
	finalTodo = append(finalTodo, selectedItems...)
	finalTodo = append(finalTodo, reordered[insertAt:]...)

	return s.executeInteractiveRebase(root, "Squash", onto, finalTodo)
}

// GetReflog returns recent HEAD movements so lost commits after reset/rebase can be recovered.
func (s *Service) GetReflog(repoRoot string, limit int) ([]ReflogEntry, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if limit <= 0 || limit > 300 {
		limit = 100
	}
	const fieldSep = "\x1f"
	const recSep = "\x1e"
	format := strings.Join([]string{"%H", "%h", "%gd", "%gs", "%cr", "%cI"}, fieldSep) + recSep

	out, errOut, err := runGit(root, "", "reflog", "show", fmt.Sprintf("-n%d", limit), "--format="+format)
	if err != nil {
		if strings.Contains(errOut, "does not have any commits yet") {
			return []ReflogEntry{}, nil
		}
		return nil, errors.New(strings.TrimSpace(errOut))
	}

	entries := make([]ReflogEntry, 0)
	for _, rec := range strings.Split(out, recSep) {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.Split(rec, fieldSep)
		if len(parts) < 6 {
			continue
		}
		rawSubj := strings.TrimSpace(parts[3])
		action := "head"
		msg := rawSubj
		if idx := strings.Index(rawSubj, ":"); idx != -1 {
			action = strings.TrimSpace(rawSubj[:idx])
			msg = strings.TrimSpace(rawSubj[idx+1:])
		}
		entries = append(entries, ReflogEntry{
			Hash:      parts[0],
			ShortHash: parts[1],
			Selector:  parts[2],
			Action:    action,
			Message:   msg,
			RelDate:   parts[4],
			DateISO:   parts[5],
		})
	}
	return entries, nil
}

// StashSaveOptions creates a stash with full control over message, untracked files, keep-index, and optional path list.
func (s *Service) StashSaveOptions(repoRoot string, message string, includeUntracked bool, keepIndex bool, paths []string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if keepIndex {
		args = append(args, "-k")
	}
	if m := strings.TrimSpace(message); m != "" {
		args = append(args, "-m", m)
	}
	var cleanPaths []string
	for _, p := range paths {
		if p = strings.TrimSpace(p); p != "" {
			cleanPaths = append(cleanPaths, p)
		}
	}
	if len(cleanPaths) > 0 {
		args = append(args, "--")
		args = append(args, cleanPaths...)
	}
	return stashPush(root, includeUntracked, args)
}

// stashPush runs `git stash push ...` and fails when nothing was stashed: git says "No local
// changes to save" and exits 0, which the UI used to report as "Changes Stashed" (e.g. only
// new files changed and Include untracked was off).
func stashPush(root string, includeUntracked bool, args []string) error {
	before := stashTop(root)
	if _, err := runGitOK(root, args...); err != nil {
		return err
	}
	if stashTop(root) != before {
		return nil
	}
	if !includeUntracked {
		if out, _, err := runGit(root, "", "ls-files", "--others", "--exclude-standard"); err == nil && strings.TrimSpace(out) != "" {
			return errors.New("nothing was stashed: only new (untracked) files changed. Turn on \"Include untracked files\" to stash them")
		}
	}
	return errors.New("nothing was stashed: there are no local changes to save")
}

// CreatePatch returns a unified diff patch for the given paths (or all working/staged changes if paths is empty).
func (s *Service) CreatePatch(repoRoot string, paths []string, staged bool) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	args := []string{"diff", "--no-color"}
	if staged {
		args = append(args, "--cached")
	}
	var cleanPaths []string
	for _, p := range paths {
		if p = strings.TrimSpace(p); p != "" {
			cleanPaths = append(cleanPaths, p)
		}
	}
	if len(cleanPaths) > 0 {
		args = append(args, "--")
		args = append(args, cleanPaths...)
	}
	out, errOut, err := runGit(root, "", args...)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut))
	}
	return out, nil
}

// CreateChangesPatch returns every uncommitted change to tracked files, staged or not, as one
// patch (`git diff HEAD`). New files are included once they are staged.
func (s *Service) CreateChangesPatch(repoRoot string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	out, errOut, err := runGit(root, "", "diff", "--no-color", "--binary", "HEAD")
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut))
	}
	return out, nil
}

// SaveChangesPatch writes CreateChangesPatch to dest (a path the user chose in a save dialog).
// It returns the number of files in the patch.
func (s *Service) SaveChangesPatch(repoRoot string, dest string) (int, error) {
	if !filepath.IsAbs(dest) {
		return 0, errors.New("destination must be an absolute path")
	}
	patch, err := s.CreateChangesPatch(repoRoot)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(patch) == "" {
		return 0, errors.New("there are no changes to save")
	}
	if err := os.WriteFile(dest, []byte(patch), 0o644); err != nil {
		return 0, err
	}
	files := 0
	for _, line := range strings.Split(patch, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			files++
		}
	}
	return files, nil
}

// ApplyPatchContent applies (or dry-run checks when checkOnly=true) a unified diff patch via `git apply`.
func (s *Service) ApplyPatchContent(repoRoot string, patchContent string, checkOnly bool) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if strings.TrimSpace(patchContent) == "" {
		return "", errors.New("patch content is empty")
	}
	if !strings.HasSuffix(patchContent, "\n") {
		patchContent += "\n"
	}
	args := []string{"apply", "--whitespace=nowarn"}
	if checkOnly {
		args = append(args, "--check")
	}
	args = append(args, "-")
	out, errOut, err := runGit(root, patchContent, args...)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	if checkOnly {
		return "Patch applies cleanly", nil
	}
	return "Patch applied successfully", nil
}

// GetRemotes lists all configured remotes with their fetch and push URLs.
func (s *Service) GetRemotes(repoRoot string) ([]RemoteInfo, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	out, _, err := runGit(root, "", "remote", "-v")
	if err != nil {
		return []RemoteInfo{}, nil
	}
	byName := make(map[string]*RemoteInfo)
	order := make([]string, 0)
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		rawURL := fields[1]
		kind := ""
		if len(fields) >= 3 {
			kind = strings.Trim(fields[2], "()")
		}
		ri, exists := byName[name]
		if !exists {
			ri = &RemoteInfo{Name: name}
			byName[name] = ri
			order = append(order, name)
		}
		if kind == "push" {
			ri.PushURL = rawURL
		} else {
			ri.FetchURL = rawURL
		}
	}
	res := make([]RemoteInfo, 0, len(order))
	for _, name := range order {
		ri := byName[name]
		if ri.PushURL == "" {
			ri.PushURL = ri.FetchURL
		}
		if ri.FetchURL == "" {
			ri.FetchURL = ri.PushURL
		}
		res = append(res, *ri)
	}
	return res, nil
}

// AddRemote adds a new Git remote (`git remote add <name> <url>`).
func (s *Service) AddRemote(repoRoot string, name string, rawURL string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(name); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if name == "" || rawURL == "" {
		return errors.New("remote name and URL are required")
	}
	_, err := runGitOK(root, "remote", "add", name, rawURL)
	return err
}

// SetRemoteURL updates the URL of an existing Git remote.
func (s *Service) SetRemoteURL(repoRoot string, name string, rawURL string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(name); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if name == "" || rawURL == "" {
		return errors.New("remote name and URL are required")
	}
	_, err := runGitOK(root, "remote", "set-url", name, rawURL)
	return err
}

// RenameRemote renames a configured Git remote.
func (s *Service) RenameRemote(repoRoot string, oldName string, newName string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(oldName, newName); err != nil {
		return err
	}
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" {
		return errors.New("old and new remote names are required")
	}
	_, err := runGitOK(root, "remote", "rename", oldName, newName)
	return err
}

// RemoveRemote deletes a configured Git remote.
func (s *Service) RemoveRemote(repoRoot string, name string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(name); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("remote name is required")
	}
	_, err := runGitOK(root, "remote", "remove", name)
	return err
}

// SetBranchUpstream sets or unsets the upstream tracking branch for a local branch.
// Passing an empty upstream unsets tracking (`--unset-upstream`).
func (s *Service) SetBranchUpstream(repoRoot string, branch string, upstream string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(branch, upstream); err != nil {
		return err
	}
	branch = strings.TrimSpace(branch)
	upstream = strings.TrimSpace(upstream)
	if branch == "" {
		return errors.New("branch name is required")
	}
	if upstream == "" {
		_, err := runGitOK(root, "branch", "--unset-upstream", branch)
		return err
	}
	_, err := runGitOK(root, "branch", "--set-upstream-to="+upstream, branch)
	return err
}

// GetWebURLs derives browser URLs for the repository, a commit, and PR/MR creation from origin URL.
func (s *Service) GetWebURLs(repoRoot string, commitHash string, branch string) (*WebURLs, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	remote := defaultRemoteName(root)
	rawURL, _, err := runGit(root, "", "remote", "get-url", remote)
	if err != nil || strings.TrimSpace(rawURL) == "" {
		return &WebURLs{}, nil
	}

	provider, repoURL := parseRemoteWebURL(strings.TrimSpace(rawURL))
	if repoURL == "" {
		return &WebURLs{}, nil
	}

	res := &WebURLs{
		Provider: provider,
		RepoURL:  repoURL,
	}
	commitHash = strings.TrimSpace(commitHash)
	branch = strings.TrimSpace(branch)

	switch provider {
	case "github":
		if commitHash != "" {
			res.CommitURL = repoURL + "/commit/" + commitHash
		}
		if branch != "" {
			res.PRURL = repoURL + "/compare/" + url.PathEscape(branch) + "?expand=1"
		}
	case "gitlab":
		if commitHash != "" {
			res.CommitURL = repoURL + "/-/commit/" + commitHash
		}
		if branch != "" {
			res.PRURL = repoURL + "/-/merge_requests/new?merge_request[source_branch]=" + url.QueryEscape(branch)
		}
	case "bitbucket":
		if commitHash != "" {
			res.CommitURL = repoURL + "/commits/" + commitHash
		}
		if branch != "" {
			res.PRURL = repoURL + "/pull-requests/new?source=" + url.QueryEscape(branch)
		}
	default:
		if commitHash != "" {
			res.CommitURL = repoURL + "/commit/" + commitHash
		}
	}
	return res, nil
}

func parseRemoteWebURL(raw string) (provider string, webURL string) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, ".git")

	var host, pathPart string
	if strings.HasPrefix(s, "git@") {
		rest := strings.TrimPrefix(s, "git@")
		if idx := strings.Index(rest, ":"); idx != -1 {
			host = rest[:idx]
			pathPart = strings.TrimPrefix(rest[idx+1:], "/")
		}
	} else if strings.HasPrefix(s, "ssh://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		if u, err := url.Parse(s); err == nil {
			host = u.Hostname()
			pathPart = strings.TrimPrefix(u.Path, "/")
		}
	}

	if host == "" || pathPart == "" {
		return "", ""
	}
	lowerHost := strings.ToLower(host)
	switch {
	case strings.Contains(lowerHost, "github"):
		provider = "github"
	case strings.Contains(lowerHost, "gitlab"):
		provider = "gitlab"
	case strings.Contains(lowerHost, "bitbucket"):
		provider = "bitbucket"
	}
	return provider, "https://" + host + "/" + pathPart
}

// GetBranchCompareFileDiff returns a side-by-side diff for a file between baseRef and targetRef.
func (s *Service) GetBranchCompareFileDiff(repoRoot string, baseRef string, targetRef string, relPath string) (*FileDiff, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(baseRef, targetRef); err != nil {
		return nil, err
	}
	oldBytes := readGitObject(root, baseRef+":"+relPath)
	newBytes := readGitObject(root, targetRef+":"+relPath)
	diffOut, _, _ := runGit(root, "", "diff", "--no-color", "--unified=3", baseRef, targetRef, "--", relPath)

	isBin := hasNullByte(oldBytes) || hasNullByte(newBytes)
	oldStr, newStr := "", ""
	if !isBin {
		oldStr = string(oldBytes)
		newStr = string(newBytes)
	}
	return &FileDiff{
		Path:       relPath,
		Staged:     false,
		Language:   workspace.DetectLanguage(relPath),
		IsBinary:   isBin,
		OldContent: oldStr,
		NewContent: newStr,
		OldLabel:   baseRef,
		NewLabel:   targetRef,
		Hunks:      parseUnifiedDiffHunks(diffOut),
	}, nil
}

// rejectOptionLikeArgs refuses ref, branch, tag, remote or hash arguments that start with "-".
// Such values would be parsed by git as options (e.g. `git log --output=<file>` writes a file),
// so they must never be passed through from the UI.
func rejectOptionLikeArgs(values ...string) error {
	for _, v := range values {
		if strings.HasPrefix(strings.TrimSpace(v), "-") {
			return fmt.Errorf("invalid git reference %q: must not start with '-'", strings.TrimSpace(v))
		}
	}
	return nil
}

// headCommit returns the commit HEAD points to, or "" (no commits yet).
func headCommit(root string) string {
	out, _, err := runGit(root, "", "rev-parse", "-q", "--verify", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// skipEmptyCherryPicks skips cherry-picks that stopped only because the commit has nothing
// left to apply (it is already on the branch), at most max times, and returns how many it
// skipped. It stops at conflicts or when the cherry-pick is over.
func skipEmptyCherryPicks(root string, maxSkips int) (int, error) {
	skipped := 0
	for skipped < maxSkips && detectRepoState(root) == "cherry-picking" && !hasUnmergedFiles(root) {
		// Something staged means the user's resolution, not an empty commit: leave it.
		if _, _, err := runGit(root, "", "diff", "--cached", "--quiet"); err != nil {
			break
		}
		_, errOut, err := runGitEnv(root, "", []string{"GIT_EDITOR=true"}, "cherry-pick", "--skip")
		skipped++
		if err != nil && detectRepoState(root) == "normal" {
			return skipped, errors.New(strings.TrimSpace(errOut))
		}
	}
	return skipped, nil
}
