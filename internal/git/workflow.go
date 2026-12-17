package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"scarp/internal/workspace"
)

// PushPreview describes outgoing commits and aggregated changed files ready to be pushed for a branch.
type PushPreview struct {
	Branch       string             `json:"branch"`
	Remote       string             `json:"remote"`
	TargetBranch string             `json:"targetBranch"`
	Upstream     string             `json:"upstream"`
	HasUpstream  bool               `json:"hasUpstream"`
	BaseRef      string             `json:"baseRef"`
	Commits      []CommitEntry      `json:"commits"`
	Files        []CommitFileChange `json:"files"`
}

// GetTags lists repository tags sorted by creation/committer date descending.
func (s *Service) GetTags(repoRoot string) ([]TagInfo, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []TagInfo{}, nil
	}
	const sep = "\x1f"
	format := strings.Join([]string{"%(refname:short)", "%(objectname:short)", "%(subject)", "%(creatordate:relative)"}, sep)
	out, _, err := runGit(root, "", "for-each-ref", "--sort=-creatordate", "--format="+format, "refs/tags")
	if err != nil {
		return []TagInfo{}, nil
	}
	var tags []TagInfo
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, sep)
		if len(parts) < 4 {
			continue
		}
		tags = append(tags, TagInfo{
			Name:    parts[0],
			Hash:    parts[1],
			Subject: parts[2],
			RelDate: parts[3],
		})
	}
	return tags, nil
}

// RenameBranch renames an existing local branch.
func (s *Service) RenameBranch(repoRoot string, oldName string, newName string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	n := strings.TrimSpace(newName)
	if n == "" {
		return errors.New("new branch name is empty")
	}
	_, err := runGitOK(root, "branch", "-m", oldName, n)
	return err
}

// CheckoutRevision checks out a specific commit hash (detached HEAD).
func (s *Service) CheckoutRevision(repoRoot string, hash string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, err := runGitOK(root, "checkout", hash)
	return err
}

// UndoLastCommit performs a soft reset to HEAD~1 (keeps changes staged) for "Undo Commit...".
func (s *Service) UndoLastCommit(repoRoot string) (err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	done := beginOp(root, "Undo Commit")
	defer func() { done("", err) }()
	_, err = runGitOK(root, "reset", "--soft", "HEAD~1")
	return err
}

// DropCommit removes a single commit from history via interactive rebase.
func (s *Service) DropCommit(repoRoot string, hash string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	full, err := resolveCommit(root, hash)
	if err != nil {
		return "", err
	}
	parentOut, err := runGitOK(root, "rev-parse", full+"^")
	if err != nil {
		return "", errors.New("cannot drop root commit")
	}
	parent := strings.TrimSpace(parentOut)
	if err := checkRewritable(root, parent, full); err != nil {
		return "", err
	}
	todo, err := s.GetRebaseTodo(root, parent)
	if err != nil {
		return "", err
	}
	dropped := 0
	for i := range todo {
		if todo[i].Hash == full {
			todo[i].Action = "drop"
			dropped++
		}
	}
	if dropped == 0 {
		return "", fmt.Errorf("commit %s is not on %s", shortHash(full), currentBranchName(root))
	}
	res, err := s.executeInteractiveRebase(root, "Drop Commit", parent, todo)
	if err == nil && res == "ok" {
		err = checkDropped(root, full)
	}
	return res, err
}

// RewordCommit updates the commit message of HEAD (via amend) or an ancestor commit (via interactive rebase).
func (s *Service) RewordCommit(repoRoot string, hash string, newMessage string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	msg := strings.TrimSpace(newMessage)
	if msg == "" {
		return "", errors.New("commit message cannot be empty")
	}

	headOut, _ := runGitOK(root, "rev-parse", "HEAD")
	headHash := strings.TrimSpace(headOut)
	if strings.HasPrefix(headHash, hash) || strings.HasPrefix(hash, headHash) {
		_, err := runGitOK(root, "commit", "--amend", "--only", "-m", msg)
		if err != nil {
			return "", err
		}
		return "ok", nil
	}

	full, err := resolveCommit(root, hash)
	if err != nil {
		return "", err
	}
	hash = full
	parentOut, err := runGitOK(root, "rev-parse", hash+"^")
	onto := "--root"
	if err == nil {
		onto = strings.TrimSpace(parentOut)
	}
	if err := checkRewritable(root, onto, hash); err != nil {
		return "", err
	}
	todo, err := s.GetRebaseTodo(root, onto)
	if err != nil {
		return "", err
	}
	for i := range todo {
		if strings.HasPrefix(todo[i].Hash, hash) || strings.HasPrefix(hash, todo[i].Hash) {
			todo[i].Action = "reword"
			todo[i].NewMessage = msg
		}
	}
	return s.executeInteractiveRebase(root, "Edit Commit Message", onto, todo)
}

// GetPushPreview returns the target remote/upstream and exact outgoing commits for a branch.
func (s *Service) GetPushPreview(repoRoot string, branch string) (*PushPreview, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if strings.TrimSpace(branch) == "" {
		out, err := runGitOK(root, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return nil, err
		}
		branch = strings.TrimSpace(out)
	}

	preview := &PushPreview{
		Branch:       branch,
		Remote:       "origin",
		TargetBranch: branch,
		Commits:      []CommitEntry{},
		Files:        []CommitFileChange{},
	}

	// Detect configured remote and upstream
	if remOut, _, err := runGit(root, "", "config", "branch."+branch+".remote"); err == nil && strings.TrimSpace(remOut) != "" {
		preview.Remote = strings.TrimSpace(remOut)
	} else if remotesOut, _, err := runGit(root, "", "remote"); err == nil {
		lines := strings.Fields(remotesOut)
		if len(lines) > 0 {
			preview.Remote = lines[0]
		}
	}

	revRange := branch
	if upOut, _, err := runGit(root, "", "rev-parse", "--abbrev-ref", branch+"@{upstream}"); err == nil && strings.TrimSpace(upOut) != "" {
		preview.Upstream = strings.TrimSpace(upOut)
		preview.HasUpstream = true
		if strings.HasPrefix(preview.Upstream, preview.Remote+"/") {
			preview.TargetBranch = strings.TrimPrefix(preview.Upstream, preview.Remote+"/")
		} else if idx := strings.Index(preview.Upstream, "/"); idx != -1 {
			preview.Remote = preview.Upstream[:idx]
			preview.TargetBranch = preview.Upstream[idx+1:]
		}
		preview.BaseRef = preview.Upstream
		revRange = preview.Upstream + ".." + branch
	} else {
		preview.Upstream = preview.Remote + "/" + branch
		// Show commits not reachable from any remote ref.
		revRange = ""
	}

	const fieldSep = "\x1f"
	const recSep = "\x1e"
	format := strings.Join([]string{"%H", "%h", "%P", "%an", "%ae", "%aI", "%ar", "%s", "%D"}, fieldSep) + recSep

	var args []string
	if revRange != "" {
		args = []string{"log", "--decorate=full", "-n100", "--format=" + format, revRange}
	} else {
		args = []string{"log", "--decorate=full", "-n100", "--format=" + format, branch, "--not", "--remotes"}
	}

	out, _, err := runGit(root, "", args...)
	if err == nil {
		for _, rec := range strings.Split(out, recSep) {
			rec = strings.TrimSpace(rec)
			if rec == "" {
				continue
			}
			parts := strings.Split(rec, fieldSep)
			if len(parts) < 9 {
				continue
			}
			preview.Commits = append(preview.Commits, CommitEntry{
				Hash:      parts[0],
				ShortHash: parts[1],
				Author:    parts[3],
				Email:     parts[4],
				DateISO:   parts[5],
				RelDate:   parts[6],
				Subject:   parts[7],
				Refs:      parseDecorations(parts[8]),
				Unpushed:  true,
				Edges:     []GraphEdge{},
			})
		}
	}

	// Compute aggregated file changes across all outgoing commits.
	if len(preview.Commits) > 0 {
		baseRef := preview.BaseRef
		if baseRef == "" {
			oldest := preview.Commits[len(preview.Commits)-1].Hash
			if pOut, _, err := runGit(root, "", "rev-parse", oldest+"^"); err == nil && strings.TrimSpace(pOut) != "" {
				baseRef = strings.TrimSpace(pOut)
			} else {
				// Git's well-known empty tree hash (for repos where outgoing commits include the root commit).
				baseRef = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
			}
			preview.BaseRef = baseRef
		}
		if files, err := diffFilesBetweenRefs(root, baseRef, branch); err == nil && files != nil {
			preview.Files = files
		}
	}

	return preview, nil
}

// GetRangeFileDiff returns a Side-by-Side FileDiff comparing baseRef:relPath against headRef:relPath.
func (s *Service) GetRangeFileDiff(repoRoot string, baseRef string, headRef string, relPath string) (*FileDiff, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
	var oldBytes []byte
	if baseRef != "" && baseRef != emptyTree {
		oldBytes = readGitObject(root, baseRef+":"+relPath)
	}
	newBytes := readGitObject(root, headRef+":"+relPath)
	diffOut, _, _ := runGit(root, "", "diff", "--no-color", "--unified=3", baseRef, headRef, "--", relPath)

	isBin := hasNullByte(oldBytes) || hasNullByte(newBytes)
	oldStr, newStr := "", ""
	if !isBin {
		oldStr = string(oldBytes)
		newStr = string(newBytes)
	}

	shortLabel := func(r string) string {
		if r == "" || r == emptyTree {
			return "Empty"
		}
		if len(r) == 40 && isHexString(r) {
			return r[:7]
		}
		return r
	}

	return &FileDiff{
		Path:       relPath,
		Staged:     false,
		Language:   workspace.DetectLanguage(relPath),
		IsBinary:   isBin,
		OldContent: oldStr,
		NewContent: newStr,
		OldLabel:   shortLabel(baseRef),
		NewLabel:   shortLabel(headRef),
		Hunks:      parseUnifiedDiffHunks(diffOut),
	}, nil
}

func diffFilesBetweenRefs(root string, baseRef string, headRef string) ([]CommitFileChange, error) {
	statusOut, err := runGitOK(root, "diff", "--name-status", baseRef, headRef)
	if err != nil {
		return nil, err
	}
	numOut, _ := runGitOK(root, "diff", "--numstat", baseRef, headRef)
	numMap := make(map[string][2]int)
	for _, line := range strings.Split(strings.TrimRight(numOut, "\n"), "\n") {
		cols := strings.Split(line, "\t")
		if len(cols) >= 3 {
			a, _ := strconv.Atoi(cols[0])
			d, _ := strconv.Atoi(cols[1])
			numMap[cols[2]] = [2]int{a, d}
		}
	}

	files := []CommitFileChange{}
	for _, line := range strings.Split(strings.TrimRight(statusOut, "\n"), "\n") {
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		code := cols[0][:1]
		p := cols[1]
		orig := ""
		if (code == "R" || code == "C") && len(cols) >= 3 {
			orig = cols[1]
			p = cols[2]
		}
		ns := numMap[p]
		files = append(files, CommitFileChange{
			Path:      p,
			OrigPath:  orig,
			Status:    code,
			Additions: ns[0],
			Deletions: ns[1],
		})
	}
	return files, nil
}

// PushBranch pushes a specific branch (setting upstream if needed, with optional target branch, --force-with-lease, and tag pushing).
func (s *Service) PushBranch(repoRoot string, branch string, remote string, targetBranch string, forceWithLease bool, pushTags string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if strings.TrimSpace(remote) == "" {
		remote = "origin"
	}
	args := []string{"push", "-u"}
	if forceWithLease {
		args = append(args, pushForceArgs()...)
	}
	switch pushTags {
	case "all":
		args = append(args, "--tags")
	case "current":
		args = append(args, "--follow-tags")
	}
	b := strings.TrimSpace(branch)
	tb := strings.TrimSpace(targetBranch)
	if b != "" {
		if tb != "" && tb != b {
			args = append(args, remote, fmt.Sprintf("%s:refs/heads/%s", b, tb))
		} else {
			args = append(args, remote, b)
		}
	}
	out, errOut, err := runGit(root, "", args...)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	combined := strings.TrimSpace(out + "\n" + errOut)
	if combined == "" {
		dest := b
		if tb != "" {
			dest = tb
		}
		combined = fmt.Sprintf("Pushed %s to %s/%s", b, remote, dest)
	}
	return combined, nil
}

// UpdateBranch updates either the currently checked-out branch (via pull --rebase or pull --merge)
// or a non-current local branch directly from its remote tracking branch (`git fetch <remote> <remoteBranch>:<localBranch>`)
// without switching branches — powers the "Update" action on any branch in Git Log.
func (s *Service) UpdateBranch(repoRoot string, branch string, strategy string, autoStash bool) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}

	curOut, _, _ := runGit(root, "", "rev-parse", "--abbrev-ref", "HEAD")
	currentBranch := strings.TrimSpace(curOut)
	target := strings.TrimSpace(branch)
	if target == "" {
		target = currentBranch
	}

	// Case 1: Updating the currently checked-out branch -> git pull (--rebase or --merge)
	if target == currentBranch || currentBranch == "HEAD" {
		done := beginOp(root, "Update")
		res, err := s.pullCurrent(root, target, strategy, autoStash)
		done(res, err)
		return res, err
	}
	return s.updateOtherBranch(root, target)
}

// pullCurrent updates the checked-out branch with git pull.
func (s *Service) pullCurrent(root, target, strategy string, autoStash bool) (string, error) {
	autostashFailed := autostashGuard(root)
	out, errOut, err := runGit(root, "", PullArgs(strategy, autoStash)...)
	combined := strings.TrimSpace(out + "\n" + errOut)
	if err != nil {
		if strings.Contains(combined, "CONFLICT") || detectRepoState(root) == "rebasing" || detectRepoState(root) == "merging" {
			return ResultConflicts, nil
		}
		// Judged by the branch state, not git's wording (it differs between versions).
		if strategy == StrategyFFOnly && divergedFromUpstream(root) {
			return ResultDiverged, nil
		}
		if gone := upstreamGoneError(root, target, combined); gone != nil {
			return "", gone
		}
		return "", errors.New(combined)
	}
	if autostashFailed(combined) {
		return ResultAutostashConflicts, nil
	}
	if combined == "" {
		combined = fmt.Sprintf("Branch '%s' is up to date", target)
	}
	return combined, nil
}

// UpstreamGoneMarker ends the error of an update whose remote branch was deleted on the server;
// the UI recognizes it and offers to push the branch again or unset its upstream.
const UpstreamGoneMarker = "no longer exists on the server"

// upstreamGoneError turns git's "couldn't find remote ref" (fetch) or "no such ref was fetched"
// (pull) into a plain explanation when the branch's configured remote branch was deleted.
func upstreamGoneError(root, branch, gitOutput string) error {
	lower := strings.ToLower(gitOutput)
	if !strings.Contains(lower, "couldn't find remote ref") && !strings.Contains(lower, "no such ref was fetched") {
		return nil
	}
	remote, _, _ := runGit(root, "", "config", "branch."+branch+".remote")
	merge, _, _ := runGit(root, "", "config", "branch."+branch+".merge")
	remote, merge = strings.TrimSpace(remote), strings.TrimPrefix(strings.TrimSpace(merge), "refs/heads/")
	if remote == "" || merge == "" {
		remote, merge = "origin", branch
	}
	return fmt.Errorf("the remote branch %s/%s of '%s' %s (it was deleted, e.g. after its pull request was merged)", remote, merge, branch, UpstreamGoneMarker)
}

// UnsetUpstream makes a local branch stop tracking a remote branch (git branch --unset-upstream).
// Only the branch's configuration changes; no commits are touched.
func (s *Service) UnsetUpstream(repoRoot, branch string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(branch); err != nil {
		return err
	}
	_, err := runGitOK(root, "branch", "--unset-upstream", branch)
	return err
}

// divergedFromUpstream reports whether HEAD and its upstream each have commits the other lacks.
func divergedFromUpstream(root string) bool {
	out, _, err := runGit(root, "", "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	return err == nil && DivergedCounts(out)
}

// DivergedCounts reads `rev-list --left-right --count A...B` output: true when both sides are
// non-zero.
func DivergedCounts(out string) bool {
	f := strings.Fields(out)
	return len(f) == 2 && f[0] != "0" && f[1] != "0"
}

// updateOtherBranch fast-forwards a local branch that is not checked out from its upstream.
func (s *Service) updateOtherBranch(root, target string) (string, error) {
	// Case 2: Updating a NON-current local branch without checking it out (fast-forward fetch)!
	remote := "origin"
	remoteBranch := target
	if upOut, _, err := runGit(root, "", "rev-parse", "--abbrev-ref", target+"@{upstream}"); err == nil && strings.TrimSpace(upOut) != "" {
		up := strings.TrimSpace(upOut)
		if idx := strings.Index(up, "/"); idx != -1 {
			remote = up[:idx]
			remoteBranch = up[idx+1:]
		}
	} else if remOut, _, err := runGit(root, "", "config", "branch."+target+".remote"); err == nil && strings.TrimSpace(remOut) != "" {
		remote = strings.TrimSpace(remOut)
	}

	beforeHash, _, _ := runGit(root, "", "rev-parse", "refs/heads/"+target)
	refspec := fmt.Sprintf("refs/heads/%s:refs/heads/%s", remoteBranch, target)
	out, errOut, err := runGit(root, "", "fetch", remote, refspec)
	if err != nil {
		combined := strings.TrimSpace(errOut + "\n" + out)
		if strings.Contains(combined, "non-fast-forward") || strings.Contains(combined, "rejected") {
			return "", fmt.Errorf("cannot fast-forward '%s' from %s/%s (diverged) — checkout '%s' and rebase/pull", target, remote, remoteBranch, target)
		}
		if gone := upstreamGoneError(root, target, combined); gone != nil {
			return "", gone
		}
		return "", errors.New(combined)
	}
	// Also refresh the remote-tracking ref so incoming/outgoing badges update immediately.
	_, _, _ = runGit(root, "", "fetch", remote, fmt.Sprintf("refs/heads/%s:refs/remotes/%s/%s", remoteBranch, remote, remoteBranch))
	afterHash, _, _ := runGit(root, "", "rev-parse", "refs/heads/"+target)
	if strings.TrimSpace(beforeHash) != "" && strings.TrimSpace(beforeHash) == strings.TrimSpace(afterHash) {
		return fmt.Sprintf("Branch '%s' is already up to date with %s/%s", target, remote, remoteBranch), nil
	}
	return fmt.Sprintf("Updated '%s' from %s/%s", target, remote, remoteBranch), nil
}

// PushUpToCommit pushes all commits up to (and including) hash onto the branch on remote.
func (s *Service) PushUpToCommit(repoRoot string, hash string, branch string, remote string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if strings.TrimSpace(remote) == "" {
		remote = "origin"
	}
	if strings.TrimSpace(branch) == "" {
		out, err := runGitOK(root, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return "", err
		}
		branch = strings.TrimSpace(out)
	}
	refspec := fmt.Sprintf("%s:refs/heads/%s", hash, branch)
	out, errOut, err := runGit(root, "", "push", remote, refspec)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	combined := strings.TrimSpace(out + "\n" + errOut)
	if combined == "" {
		combined = fmt.Sprintf("Pushed up to %s on %s/%s", hash[:min(7, len(hash))], remote, branch)
	}
	return combined, nil
}

// CompareRefWithLocal returns changed files between a branch/commit ref and the current working tree.
func (s *Service) CompareRefWithLocal(repoRoot string, ref string) ([]CommitFileChange, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	statusOut, err := runGitOK(root, "diff", "--name-status", ref)
	if err != nil {
		return nil, err
	}
	numOut, _ := runGitOK(root, "diff", "--numstat", ref)
	numMap := make(map[string][2]int)
	for _, line := range strings.Split(strings.TrimRight(numOut, "\n"), "\n") {
		cols := strings.Split(line, "\t")
		if len(cols) >= 3 {
			a, _ := strconv.Atoi(cols[0])
			d, _ := strconv.Atoi(cols[1])
			numMap[cols[2]] = [2]int{a, d}
		}
	}

	var files []CommitFileChange
	for _, line := range strings.Split(strings.TrimRight(statusOut, "\n"), "\n") {
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		code := cols[0][:1]
		p := cols[1]
		orig := ""
		if (code == "R" || code == "C") && len(cols) >= 3 {
			orig = cols[1]
			p = cols[2]
		}
		ns := numMap[p]
		files = append(files, CommitFileChange{
			Path:      p,
			OrigPath:  orig,
			Status:    code,
			Additions: ns[0],
			Deletions: ns[1],
		})
	}
	return files, nil
}

// GetRefWorkingFileDiff returns Side-by-Side Diff comparing ref:relPath against the current working tree file.
func (s *Service) GetRefWorkingFileDiff(repoRoot string, ref string, relPath string) (*FileDiff, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	oldBytes := readGitObject(root, ref+":"+relPath)
	abs := filepath.Join(root, filepath.FromSlash(relPath))
	newBytes, _ := os.ReadFile(abs)
	diffOut, _, _ := runGit(root, "", "diff", "--no-color", "--unified=3", ref, "--", relPath)

	isBin := hasNullByte(oldBytes) || hasNullByte(newBytes)
	oldStr, newStr := "", ""
	if !isBin {
		oldStr = string(oldBytes)
		newStr = string(newBytes)
	}
	label := ref
	if len(label) == 40 && isHexString(label) {
		label = label[:7]
	}

	return &FileDiff{
		Path:       relPath,
		Staged:     false,
		Language:   workspace.DetectLanguage(relPath),
		IsBinary:   isBin,
		OldContent: oldStr,
		NewContent: newStr,
		OldLabel:   label,
		NewLabel:   "Working Tree",
		Hunks:      parseUnifiedDiffHunks(diffOut),
	}, nil
}

// ---- Helpers for branch tracking & unpushed detection ----

var (
	aheadTrackRe  = regexp.MustCompile(`ahead (\d+)`)
	behindTrackRe = regexp.MustCompile(`behind (\d+)`)
)

func parseUpstreamTrack(track string) (ahead int, behind int, gone bool) {
	if track == "" {
		return 0, 0, false
	}
	if strings.Contains(track, "gone") {
		gone = true
	}
	if m := aheadTrackRe.FindStringSubmatch(track); len(m) == 2 {
		ahead, _ = strconv.Atoi(m[1])
	}
	if m := behindTrackRe.FindStringSubmatch(track); len(m) == 2 {
		behind, _ = strconv.Atoi(m[1])
	}
	return ahead, behind, gone
}

func getMergedBranchesSet(root string) map[string]bool {
	res := make(map[string]bool)
	out, _, err := runGit(root, "", "branch", "--merged", "HEAD", "--format=%(refname:short)")
	if err != nil {
		return res
	}
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if name != "" {
			res[name] = true
		}
	}
	return res
}

func countCommitsAhead(root string, base string, target string) int {
	out, _, err := runGit(root, "", "rev-list", "--count", base+".."+target)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(out))
	return n
}

func getUnpushedCommitSet(root string) map[string]bool {
	res := make(map[string]bool)
	// Commits reachable from local branches that are NOT reachable from any remote-tracking ref.
	// Even when no remote is configured yet, local commits are marked unpushed in the log.
	if out, _, err := runGit(root, "", "rev-list", "--branches", "--not", "--remotes"); err == nil {
		addHashes(res, out)
	}
	// The current branch is measured against its own upstream, as its ahead count is:
	// a commit already pushed under another remote branch still goes out with this push.
	if out, _, err := runGit(root, "", "rev-list", "HEAD", "--not", "@{u}"); err == nil {
		addHashes(res, out)
	}
	return res
}

func addHashes(set map[string]bool, revList string) {
	for _, line := range strings.Split(revList, "\n") {
		if h := strings.TrimSpace(line); h != "" {
			set[h] = true
		}
	}
}

func getIncomingCommitSet(root string) map[string]bool {
	res := make(map[string]bool)
	// Commits on tracked upstreams (e.g. origin/main) not yet pulled into their local branch.
	if out, _, err := runGit(root, "", "rev-list", "HEAD..@{u}"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			if h := strings.TrimSpace(line); h != "" {
				res[h] = true
			}
		}
	}
	if refsOut, _, err := runGit(root, "", "for-each-ref", "--format=%(refname:short)\t%(upstream:short)", "refs/heads"); err == nil {
		for _, line := range strings.Split(refsOut, "\n") {
			cols := strings.Split(strings.TrimSpace(line), "\t")
			if len(cols) < 2 || cols[0] == "" || cols[1] == "" {
				continue
			}
			if out, _, err := runGit(root, "", "rev-list", cols[0]+".."+cols[1]); err == nil {
				for _, hLine := range strings.Split(out, "\n") {
					if h := strings.TrimSpace(hLine); h != "" {
						res[h] = true
					}
				}
			}
		}
	}
	return res
}
