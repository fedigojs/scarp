package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/applog"
	"scarp/internal/gitaccounts"
	"scarp/internal/workspace"
)

// Service exposes full-featured Git operations over the native `git` CLI.
type Service struct{}

// NewService creates a new Git Service.
func NewService() *Service {
	return &Service{}
}

// gitProcesses counts the git processes started: each one costs a fork of this large
// process, so code that runs on every refresh is tested against it.
var gitProcesses atomic.Int64

func runGit(repoRoot string, stdin string, args ...string) (string, string, error) {
	return runGitEnv(repoRoot, stdin, nil, args...)
}

// runGitEnv is runGit with extra environment variables (e.g. GIT_EDITOR=true for
// `rebase --continue`), which win over the user's own environment.
func runGitEnv(repoRoot string, stdin string, extraEnv []string, args ...string) (string, string, error) {
	return runGitCtx(context.Background(), repoRoot, stdin, extraEnv, args...)
}

// runGitCtx is runGitEnv bound to ctx: when ctx ends (the frontend cancelled the call), git is
// killed, or the command never starts if it is still waiting for its turn in the repository
// (see repolock.go).
func runGitCtx(parent context.Context, repoRoot string, stdin string, extraEnv []string, args ...string) (string, string, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return "", "", errors.New("repository root is empty")
	}
	prefs := currentPreferences()
	args = withNoVerify(prefs, args)
	sub := firstGitSubcommand(args)
	runArgs := args
	emit := currentProgressEmitter()
	if emit != nil && progressSubcommands[sub] {
		// The Git console keeps showing the command without --progress.
		runArgs = withProgressFlag(args)
	} else {
		emit = nil
	}
	cmdArgs := append([]string{"-C", repoRoot}, withNoExtDiff(runArgs)...)
	// A project bound to a Git account commits as its author and authenticates with its token
	// only (see internal/gitaccounts). The options go into cmdArgs only, so the Git console
	// never shows them.
	accArgs, accEnv, accErr := gitaccounts.GitOptions(repoRoot, talksToRemote(args))
	if accErr != nil {
		recordGitConsole(repoRoot, args, "", accErr.Error(), accErr, 0)
		return "", accErr.Error(), accErr
	}
	// The untrusted-repository options go first so the account's own -c options win.
	cmdArgs = append(append(append(restrictedArgs(repoRoot), signingArgs(prefs)...), accArgs...), cmdArgs...)
	timeout := gitTimeoutFor(args)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	unlock, lockErr := lockRepo(ctx, repoRoot, repoLockFor(args))
	if lockErr != nil {
		err := gitCtxError(ctx, args, timeout)
		recordGitConsole(repoRoot, args, "", err.Error(), err, 0)
		return "", err.Error(), err
	}
	defer unlock()
	cmd := exec.CommandContext(ctx, "git", cmdArgs...)
	// If git is killed on timeout, don't wait forever for helpers (ssh, credential managers)
	// that inherited its stdout/stderr pipes.
	cmd.WaitDelay = 3 * time.Second
	cmd.Env = gitEnv(append(accEnv, extraEnv...)...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if emit != nil {
		cmd.Stderr = io.MultiWriter(&stderr, newProgressWriter(emit, repoRoot, sub, sub == "push" && !prefs.SkipHooks && hasPrePushHook(ctx, repoRoot)))
	}
	started := time.Now()
	gitProcesses.Add(1)
	err := cmd.Run()
	took := time.Since(started)
	outStr := stdout.String()
	errStr := stderr.String()
	if emit != nil {
		errStr = stripProgress(errStr)
	}
	if ctx.Err() != nil {
		err = gitCtxError(ctx, args, timeout)
		errStr = strings.TrimSpace(errStr + "\n" + err.Error())
	}
	recordGitConsole(repoRoot, args, outStr, errStr, err, took)
	logSlowGit(repoRoot, sub, talksToRemote(args), took, ctx.Err())
	return outStr, errStr, err
}

// slowGitThreshold: a git command running this long shows up in scarp.log. Background refreshes
// run several at once, so slow ones explain a sluggish UI on a busy or slow machine.
const slowGitThreshold = time.Second

func logSlowGit(repoRoot, sub string, network bool, took time.Duration, ctxErr error) {
	switch {
	case errors.Is(ctxErr, context.DeadlineExceeded):
		applog.Warn("git", "git command timed out", "cmd", sub, "repo", repoRoot, "took", took)
	case took >= slowGitThreshold && !network: // fetch/push/pull are slow by nature
		applog.Warn("git", "slow git command", "cmd", sub, "repo", repoRoot, "took", took)
	}
}

// gitCtxError explains why a git command stopped early: its own timeout or a cancelled call.
func gitCtxError(ctx context.Context, args []string, timeout time.Duration) error {
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("git %s timed out after %s (network or authentication prompt?)", firstGitSubcommand(args), timeout)
	}
	return fmt.Errorf("git %s cancelled: %w", firstGitSubcommand(args), context.Canceled)
}

func runGitOK(repoRoot string, args ...string) (string, error) {
	out, errOut, err := runGit(repoRoot, "", args...)
	if err != nil {
		msg := strings.TrimSpace(errOut)
		if msg == "" {
			msg = strings.TrimSpace(out)
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return out, nil
}

// gitRootCache maps a folder to the top of the work tree it is in, and gitDirCache a work
// tree's top to its git directory. Nearly every Service method resolves the top first, so a
// full refresh ran a dozen `git rev-parse` processes (about 25 ms each here) whose answer
// never changes while the repository stays where it is. A cached answer is checked against
// the disk before use (see gitRootStillValid).
var (
	gitRootCache sync.Map // string -> string
	gitDirCache  sync.Map // string -> string
)

func resolveGitRoot(dir string) (string, bool) {
	key := ""
	if dir != "" && filepath.IsAbs(dir) {
		key = filepath.Clean(dir)
		if v, ok := gitRootCache.Load(key); ok {
			if top := v.(string); gitRootStillValid(key, top) {
				return top, true
			}
			gitRootCache.Delete(key)
		}
	}
	out, _, err := runGit(dir, "", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}
	top := strings.TrimSpace(out)
	if key != "" && top != "" {
		gitRootCache.Store(key, top)
	}
	return top, true
}

// gitRootStillValid tells whether top is still the work tree dir is in: top still has its
// .git, and no folder from dir up to (not including) top has become a repository of its
// own since (`git init`, a new worktree or submodule). Paths git printed with symlinks
// resolved never match dir textually and are looked up again each time, as before.
func gitRootStillValid(dir, top string) bool {
	top = filepath.Clean(filepath.FromSlash(top))
	if _, err := os.Lstat(filepath.Join(top, ".git")); err != nil {
		return false
	}
	for d := dir; d != top; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return false
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false // top is not above dir
		}
		d = parent
	}
	return true
}

// resolveGitDir returns the git directory of the work tree at gitRoot.
func resolveGitDir(gitRoot string) (string, bool) {
	if v, ok := gitDirCache.Load(gitRoot); ok {
		if gd := v.(string); dirExistsAt(gd) && dirExistsAt(gitRoot) {
			return gd, true
		}
		gitDirCache.Delete(gitRoot)
	}
	gitDirOut, _, err := runGit(gitRoot, "", "rev-parse", "--git-dir")
	if err != nil {
		return "", false
	}
	gitDir := strings.TrimSpace(gitDirOut)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(gitRoot, gitDir)
	}
	if filepath.IsAbs(gitRoot) {
		gitDirCache.Store(gitRoot, gitDir)
	}
	return gitDir, true
}

func dirExistsAt(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func detectRepoState(gitRoot string) string {
	gitDir, ok := resolveGitDir(gitRoot)
	if !ok {
		return "normal"
	}
	if _, err := os.Stat(filepath.Join(gitDir, "MERGE_HEAD")); err == nil {
		return "merging"
	}
	if _, err := os.Stat(filepath.Join(gitDir, "rebase-merge")); err == nil {
		return "rebasing"
	}
	if _, err := os.Stat(filepath.Join(gitDir, "rebase-apply")); err == nil {
		return "rebasing"
	}
	if _, err := os.Stat(filepath.Join(gitDir, "CHERRY_PICK_HEAD")); err == nil {
		return "cherry-picking"
	}
	if _, err := os.Stat(filepath.Join(gitDir, "REVERT_HEAD")); err == nil {
		return "reverting"
	}
	return "normal"
}

// GetStatus returns branch info, ahead/behind counts, and all working tree/index changes.
func (s *Service) GetStatus(repoRoot string) (*RepoStatus, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return &RepoStatus{IsRepo: false, Root: repoRoot, State: "normal", Changes: []FileChange{}}, nil
	}

	out, err := runGitOK(root, "status", "--porcelain=v2", "--branch", "-uall")
	if err != nil {
		return nil, err
	}

	st := &RepoStatus{
		IsRepo:  true,
		Root:    root,
		State:   detectRepoState(root),
		Changes: []FileChange{},
	}

	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "# branch.oid "):
			oid := strings.TrimPrefix(line, "# branch.oid ")
			if oid != "(initial)" {
				st.HeadHash = oid
			}
		case strings.HasPrefix(line, "# branch.head "):
			head := strings.TrimPrefix(line, "# branch.head ")
			if head == "(detached)" {
				st.Detached = true
				if len(st.HeadHash) >= 7 {
					st.Branch = st.HeadHash[:7]
				} else {
					st.Branch = "HEAD"
				}
			} else {
				st.Branch = head
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			st.Upstream = strings.TrimPrefix(line, "# branch.upstream ")
		case strings.HasPrefix(line, "# branch.ab "):
			ab := strings.TrimPrefix(line, "# branch.ab ")
			parts := strings.Fields(ab)
			if len(parts) == 2 {
				st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(parts[0], "+"))
				st.Behind, _ = strconv.Atoi(strings.TrimPrefix(parts[1], "-"))
			}
		case strings.HasPrefix(line, "1 "):
			// Ordinary changed entry: 1 XY sub mH mI mW hH hI path
			fields := strings.SplitN(line, " ", 9)
			if len(fields) == 9 {
				xy := fields[1]
				st.Changes = append(st.Changes, makeFileChange(fields[8], "", xy[0], xy[1], false, false))
			}
		case strings.HasPrefix(line, "2 "):
			// Renamed/copied entry: 2 XY sub mH mI mW hH hI Xscore path\torigPath
			fields := strings.SplitN(line, " ", 10)
			if len(fields) == 10 {
				xy := fields[1]
				pathParts := strings.SplitN(fields[9], "\t", 2)
				orig := ""
				if len(pathParts) == 2 {
					orig = pathParts[1]
				}
				st.Changes = append(st.Changes, makeFileChange(pathParts[0], orig, xy[0], xy[1], false, false))
			}
		case strings.HasPrefix(line, "u "):
			// Unmerged (conflicted) entry: u XY sub m1 m2 m3 mW h1 h2 h3 path
			fields := strings.SplitN(line, " ", 11)
			if len(fields) == 11 {
				xy := fields[1]
				st.Changes = append(st.Changes, makeFileChange(fields[10], "", xy[0], xy[1], false, true))
			}
		case strings.HasPrefix(line, "? "):
			p := strings.TrimPrefix(line, "? ")
			st.Changes = append(st.Changes, makeFileChange(p, "", '?', '?', true, false))
		}
	}
	// A branch with an upstream proves there is a remote; only otherwise ask git (one cheap call).
	st.HasRemote = st.Upstream != ""
	if !st.HasRemote {
		if out, _, err := runGit(root, "", "remote"); err == nil && strings.TrimSpace(out) != "" {
			st.HasRemote = true
		}
	}
	return st, nil
}

func makeFileChange(path, origPath string, x, y byte, untracked, conflicted bool) FileChange {
	idx := ""
	if x != '.' {
		idx = string(x)
	}
	wrk := ""
	if y != '.' {
		wrk = string(y)
	}
	staged := "none"
	if !untracked && !conflicted {
		switch {
		case idx != "" && wrk != "":
			staged = "partial"
		case idx != "" && wrk == "":
			staged = "full"
		default:
			staged = "none"
		}
	}
	return FileChange{
		Path:        path,
		OrigPath:    origPath,
		IndexStatus: idx,
		WorkStatus:  wrk,
		Staged:      staged,
		Untracked:   untracked,
		Conflicted:  conflicted,
	}
}

// GetBranches returns all local and remote branches with ahead/behind tracking & merged-into-HEAD info.
func (s *Service) GetBranches(repoRoot string) ([]BranchInfo, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []BranchInfo{}, nil
	}

	const sep = "\x1f"
	fields := []string{
		"%(HEAD)",
		"%(refname:short)",
		"%(refname)",
		"%(upstream:short)",
		"%(upstream:track)",
		"%(objectname:short)",
		"%(subject)",
		"%(committerdate:unix)",
	}
	args := func(fields []string) []string {
		return []string{"for-each-ref", "--sort=-committerdate", "--format=" + strings.Join(fields, sep), "refs/heads", "refs/remotes"}
	}

	// One git process for the whole list: %(ahead-behind:HEAD) (git 2.41+) gives every
	// branch's distance from HEAD. Counting it with a `rev-list` per branch spawned one
	// process per unmerged branch on every refresh, which kept busy machines lagging.
	// An older git, or a HEAD that names no commit yet, falls back to the per-branch count.
	out, err := runGitOK(root, args(append(fields, branchDistanceField))...)
	withDistance := err == nil
	var mergedSet map[string]bool
	if !withDistance {
		mergedSet = getMergedBranchesSet(root)
		out, err = runGitOK(root, args(fields)...)
		if err != nil {
			return nil, err
		}
	}

	var branches []BranchInfo
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, sep)
		if len(parts) < 8 {
			continue
		}
		fullName := parts[2]
		if strings.HasSuffix(fullName, "/HEAD") {
			continue
		}
		isRemote := strings.HasPrefix(fullName, "refs/remotes/")
		isCurrent := parts[0] == "*"
		ahead, behind, gone := parseUpstreamTrack(parts[4])

		aheadOfHead := 0
		var merged bool
		if withDistance {
			// `git branch --merged HEAD` lists local branches only, and so does this.
			n, ok := parseAheadOfHead(parts)
			merged = !isRemote && ok && n == 0
			if !isRemote && !isCurrent && !merged {
				aheadOfHead = n
			}
		} else {
			merged = mergedSet[parts[1]]
			if !isRemote && !isCurrent && !merged {
				aheadOfHead = countCommitsAhead(root, "HEAD", parts[1])
			}
		}

		branches = append(branches, BranchInfo{
			IsCurrent:      isCurrent,
			Name:           parts[1],
			FullName:       fullName,
			IsRemote:       isRemote,
			Upstream:       parts[3],
			Ahead:          ahead,
			Behind:         behind,
			Gone:           gone,
			MergedIntoHead: merged || isCurrent,
			AheadOfHead:    aheadOfHead,
			Hash:           parts[5],
			Subject:        parts[6],
			CommitTime:     parseUnix(parts[7]),
		})
	}
	return branches, nil
}

// branchDistanceField is the for-each-ref field GetBranches reads each branch's distance
// from HEAD from; a variable so tests can make git refuse it, like a git older than 2.41.
var branchDistanceField = "%(ahead-behind:HEAD)"

// parseAheadOfHead reads the trailing "%(ahead-behind:HEAD)" field: the commits on the
// branch that HEAD lacks. ok is false when the field is missing or not two numbers.
func parseAheadOfHead(parts []string) (int, bool) {
	if len(parts) < 9 {
		return 0, false
	}
	f := strings.Fields(parts[len(parts)-1])
	if len(f) != 2 {
		return 0, false
	}
	n, err := strconv.Atoi(f[0])
	if err != nil {
		return 0, false
	}
	return n, true
}

// parseUnix parses a Unix timestamp printed by git, returning 0 when it is not a number.
func parseUnix(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// CheckoutBranch checks out an existing local branch (or creates a tracking local branch from a remote).
func (s *Service) CheckoutBranch(repoRoot string, name string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if local, ok := remoteBranchLocalName(root, name); ok {
		return checkoutRemoteBranch(root, name, local)
	}
	_, err := runGitOK(root, "checkout", name)
	return err
}

// remoteBranchLocalName tells whether name is a remote-tracking branch such as "origin/feat"
// (and no local branch has that exact name), and returns the local name it maps to ("feat").
func remoteBranchLocalName(root string, name string) (string, bool) {
	if strings.HasPrefix(name, "-") || refExists(root, "refs/heads/"+name) || !refExists(root, "refs/remotes/"+name) {
		return "", false
	}
	out, err := runGitOK(root, "remote")
	if err != nil {
		return "", false
	}
	best := ""
	for _, r := range strings.Split(strings.TrimSpace(out), "\n") {
		r = strings.TrimSpace(r)
		if r != "" && strings.HasPrefix(name, r+"/") && len(r) > len(best) {
			best = r
		}
	}
	if best == "" {
		return "", false
	}
	local := strings.TrimPrefix(name, best+"/")
	if local == "" || local == "HEAD" || strings.HasPrefix(local, "-") {
		return "", false
	}
	return local, true
}

// checkoutRemoteBranch switches to the local branch for a remote one, the way checking out a
// remote branch works in IDEs: `git checkout origin/feat` alone would leave HEAD detached, and
// commits made there would belong to no branch. A local branch that already tracks it is
// reused; a missing one is created to track it; a local branch of that name that tracks
// something else is left alone.
func checkoutRemoteBranch(root string, remoteName string, local string) error {
	if refExists(root, "refs/heads/"+local) {
		up, _ := runGitOK(root, "rev-parse", "--abbrev-ref", local+"@{upstream}")
		if strings.TrimSpace(up) != remoteName {
			return fmt.Errorf("a local branch '%s' already exists and does not track '%s'; check out '%s', or use New Branch from '%s' with another name", local, remoteName, local, remoteName)
		}
		_, err := runGitOK(root, "checkout", local)
		return err
	}
	_, err := runGitOK(root, "checkout", "-b", local, "--track", remoteName)
	return err
}

// CreateBranch creates a new branch (optionally checking it out immediately).
func (s *Service) CreateBranch(repoRoot string, name string, startPoint string, checkout bool) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	clean := strings.TrimSpace(name)
	if clean == "" {
		return errors.New("branch name is empty")
	}
	args := []string{"branch", clean}
	if checkout {
		args = []string{"checkout", "-b", clean}
	}
	if strings.TrimSpace(startPoint) != "" {
		args = append(args, strings.TrimSpace(startPoint))
	}
	_, err := runGitOK(root, args...)
	return err
}

// DeleteBranch removes a local branch.
func (s *Service) DeleteBranch(repoRoot string, name string, force bool) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := runGitOK(root, "branch", flag, name)
	return err
}

// StageFiles stages one or more relative paths.
func (s *Service) StageFiles(repoRoot string, paths []string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"add", "--"}, paths...)
	_, err := runGitOK(root, args...)
	return err
}

// UnstageFiles unstages one or more relative paths from the index.
func (s *Service) UnstageFiles(repoRoot string, paths []string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if len(paths) == 0 {
		return nil
	}
	// Check if HEAD exists (handles repos before first commit cleanly).
	_, _, headErr := runGit(root, "", "rev-parse", "--verify", "HEAD")
	if headErr != nil {
		args := append([]string{"rm", "--cached", "--"}, paths...)
		_, err := runGitOK(root, args...)
		return err
	}
	args := append([]string{"reset", "HEAD", "--"}, paths...)
	_, err := runGitOK(root, args...)
	return err
}

// StageAll stages all changes in the repository.
func (s *Service) StageAll(repoRoot string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, err := runGitOK(root, "add", "-A")
	return err
}

// UnstageAll unstages all staged changes.
func (s *Service) UnstageAll(repoRoot string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, _, headErr := runGit(root, "", "rev-parse", "--verify", "HEAD")
	if headErr != nil {
		_, err := runGitOK(root, "rm", "-r", "--cached", ".")
		return err
	}
	_, err := runGitOK(root, "reset", "HEAD")
	return err
}

// DiscardFiles reverts unstaged modifications for tracked files and removes untracked files.
func (s *Service) DiscardFiles(repoRoot string, paths []string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	for _, rel := range paths {
		// Check if path is tracked in index.
		_, _, lsErr := runGit(root, "", "ls-files", "--error-unmatch", "--", rel)
		if lsErr == nil {
			if _, err := runGitOK(root, "checkout", "--", rel); err != nil {
				return err
			}
		} else {
			abs := filepath.Join(root, filepath.FromSlash(rel))
			if err := os.RemoveAll(abs); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetFileDiff returns side-by-side Old/New content and structured hunks for a working tree or staged file.
func (s *Service) GetFileDiff(repoRoot string, relPath string, staged bool) (*FileDiff, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}

	var oldBytes, newBytes []byte
	var oldLabel, newLabel string
	var diffOut string

	if staged {
		oldLabel = "HEAD"
		newLabel = "Staged (Index)"
		oldBytes = readGitObject(root, "HEAD:"+relPath)
		newBytes = readGitObject(root, ":"+relPath)
		out, _, _ := runGit(root, "", "diff", "--cached", "--no-color", "--unified=3", "--", relPath)
		diffOut = out
	} else {
		oldLabel = "Index / HEAD"
		newLabel = "Working Tree"
		oldBytes = readGitObject(root, ":"+relPath)
		if oldBytes == nil {
			oldBytes = readGitObject(root, "HEAD:"+relPath)
		}
		abs := filepath.Join(root, filepath.FromSlash(relPath))
		if data, err := os.ReadFile(abs); err == nil {
			newBytes = data
		}
		out, _, _ := runGit(root, "", "diff", "--no-color", "--unified=3", "--", relPath)
		diffOut = out
	}

	isBin := hasNullByte(oldBytes) || hasNullByte(newBytes)
	oldStr := ""
	newStr := ""
	if !isBin {
		oldStr = string(oldBytes)
		newStr = string(newBytes)
	}

	return &FileDiff{
		Path:       relPath,
		Staged:     staged,
		Language:   workspace.DetectLanguage(relPath),
		IsBinary:   isBin,
		OldContent: oldStr,
		NewContent: newStr,
		OldLabel:   oldLabel,
		NewLabel:   newLabel,
		Hunks:      parseUnifiedDiffHunks(diffOut),
	}, nil
}

// StageHunk applies a single hunk patch directly to the Git index.
func (s *Service) StageHunk(repoRoot string, patch string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, errOut, err := runGit(root, patch, "apply", "--cached", "--unidiff-zero", "-")
	if err != nil {
		return errors.New(strings.TrimSpace(errOut))
	}
	return nil
}

// UnstageHunk reverses a single staged hunk patch from the Git index.
func (s *Service) UnstageHunk(repoRoot string, patch string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, errOut, err := runGit(root, patch, "apply", "--cached", "-R", "--unidiff-zero", "-")
	if err != nil {
		return errors.New(strings.TrimSpace(errOut))
	}
	return nil
}

// DiscardHunk reverses a single unstaged hunk patch in the working tree.
func (s *Service) DiscardHunk(repoRoot string, patch string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	_, errOut, err := runGit(root, patch, "apply", "-R", "--unidiff-zero", "-")
	if err != nil {
		return errors.New(strings.TrimSpace(errOut))
	}
	return nil
}

// Commit creates a new commit (or amends HEAD) with the given message.
func (s *Service) Commit(repoRoot string, message string, amend bool) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	msg := strings.TrimSpace(message)
	if msg == "" && !amend {
		return "", errors.New("commit message cannot be empty")
	}

	args := []string{"commit"}
	if amend {
		args = append(args, "--amend")
	}
	if msg != "" {
		args = append(args, "-m", msg)
	} else {
		args = append(args, "--no-edit")
	}

	return runGitOK(root, args...)
}

// Push pushes current branch to its upstream remote.
func (s *Service) Push(repoRoot string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	out, errOut, err := runGit(root, "", "push")
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	combined := strings.TrimSpace(out + "\n" + errOut)
	if combined == "" {
		combined = "Pushed successfully"
	}
	return combined, nil
}

// Fetch fetches all remotes and prunes stale tracking branches.
// ctx is the call's context: the frontend cancels a background fetch when its project closes,
// which kills git (and a hung ssh) instead of leaving it running for up to five minutes.
func (s *Service) Fetch(ctx context.Context, repoRoot string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	out, errOut, err := runGitCtx(ctx, root, "", nil, FetchArgs()...)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	combined := strings.TrimSpace(out + "\n" + errOut)
	if combined == "" {
		combined = "Fetched all remotes"
	}
	return combined, nil
}

// GetAuthors returns distinct commit authors sorted by commit count descending (for Git Log User filter).
func (s *Service) GetAuthors(repoRoot string) ([]string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []string{}, nil
	}
	out, _, err := runGit(root, "", "log", "--all", "-n500", "--format=%an")
	if err != nil {
		return []string{}, nil
	}
	seen := make(map[string]bool)
	authors := []string{}
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if name != "" && !seen[name] {
			seen[name] = true
			authors = append(authors, name)
		}
	}
	return authors, nil
}

// GetLog returns commit history with computed SVG graph lanes and rich filters.
func (s *Service) GetLog(
	repoRoot string,
	branchFilter string,
	searchQuery string,
	isRegex bool,
	caseSensitive bool,
	authorFilter string,
	sinceFilter string,
	pathFilter string,
	limit int,
) ([]CommitEntry, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []CommitEntry{}, nil
	}
	if limit <= 0 {
		limit = 200
	}

	const fieldSep = "\x1f"
	const recSep = "\x1e"
	format := strings.Join([]string{
		"%H",
		"%h",
		"%P",
		"%an",
		"%ae",
		"%aI",
		"%ar",
		"%s",
		"%D",
	}, fieldSep) + recSep

	args := []string{
		"log",
		"--decorate=full",
		"--date-order",
		fmt.Sprintf("-n%d", limit),
		"--format=" + format,
	}
	if currentPreferences().FirstParentLog {
		args = append(args, "--first-parent")
	}

	q := strings.TrimSpace(searchQuery)
	isHashQuery := !isRegex && len(q) >= 4 && len(q) <= 40 && isHexString(q)
	if q != "" && !isHashQuery {
		if !caseSensitive {
			args = append(args, "--regexp-ignore-case")
		}
		if isRegex {
			args = append(args, "--extended-regexp", "--grep="+q)
		} else {
			args = append(args, "--fixed-strings", "--grep="+q)
		}
	}

	if af := strings.TrimSpace(authorFilter); af != "" {
		args = append(args, "--regexp-ignore-case", "--author="+af)
	}
	if sf := strings.TrimSpace(sinceFilter); sf != "" {
		args = append(args, "--since="+sf)
	}

	bf := strings.TrimSpace(branchFilter)
	if isHashQuery {
		// Try exact commit lookup first; if not a valid revision, fall back to message grep.
		if _, _, err := runGit(root, "", "rev-parse", "--verify", q+"^{commit}"); err == nil {
			args = append(args, "-n1", q)
		} else {
			args = append(args, "--fixed-strings", "--regexp-ignore-case", "--grep="+q)
			if bf == "" || bf == "ALL" {
				args = append(args, "--all")
			} else {
				args = append(args, bf)
			}
		}
	} else {
		if bf == "" || bf == "ALL" {
			args = append(args, "--all")
		} else {
			args = append(args, bf)
		}
	}

	if pf := strings.TrimSpace(pathFilter); pf != "" {
		args = append(args, "--", pf)
	}

	// The marks for unpushed and incoming commits and HEAD are read alongside the log, not
	// after it: they don't depend on its output, and waiting doubled the load time.
	var unpushedSet, incomingSet map[string]bool
	headHash := ""
	var marks sync.WaitGroup
	marks.Add(1)
	go func() {
		defer marks.Done()
		unpushedSet = getUnpushedCommitSet(root)
		incomingSet = getIncomingCommitSet(root)
		if hOut, _, err := runGit(root, "", "rev-parse", "HEAD"); err == nil {
			headHash = strings.TrimSpace(hOut)
		}
	}()
	out, errOut, err := runGit(root, "", args...)
	marks.Wait()
	if err != nil {
		// Empty repo with no commits yet returns exit 128 ("does not have any commits yet").
		if strings.Contains(errOut, "does not have any commits yet") || strings.Contains(errOut, "bad default revision") {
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
			IsHead:    headHash != "" && parts[0] == headHash,
			Unpushed:  unpushedSet[parts[0]],
			Incoming:  incomingSet[parts[0]],
			Edges:     []GraphEdge{},
		})
	}

	// Mark all commits reachable from HEAD so the graph & UI can highlight the current branch.
	if headHash != "" {
		onHead := map[string]bool{headHash: true}
		for i := range commits {
			if onHead[commits[i].Hash] {
				commits[i].OnHead = true
				for _, p := range commits[i].Parents {
					onHead[p] = true
				}
			}
		}
	}

	computeGraphLanes(commits)
	return commits, nil
}

// GetCommitDetail returns full commit message metadata and list of files modified in that commit.
func (s *Service) GetCommitDetail(repoRoot string, hash string) (*CommitDetail, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}

	const sep = "\x1f"
	format := strings.Join([]string{
		"%H", "%h", "%P", "%an", "%ae", "%aI", "%ar", "%s", "%b", "%D",
	}, sep)

	metaOut, err := runGitOK(root, "show", "-s", "--decorate=full", "--format="+format, hash)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimRight(metaOut, "\n"), sep)
	if len(parts) < 10 {
		return nil, errors.New("failed to parse commit metadata")
	}

	parents := []string{}
	if p := strings.TrimSpace(parts[2]); p != "" {
		parents = strings.Fields(p)
	}

	detail := &CommitDetail{
		Hash:      parts[0],
		ShortHash: parts[1],
		Parents:   parents,
		Author:    parts[3],
		Email:     parts[4],
		DateISO:   parts[5],
		RelDate:   parts[6],
		Subject:   parts[7],
		Body:      strings.TrimSpace(parts[8]),
		Refs:      parseDecorations(parts[9]),
		Files:     []CommitFileChange{},
	}

	// File statuses (handles root commits via --root and merge commits via -m --first-parent).
	statusOut, err := runGitOK(root, "diff-tree", "--no-commit-id", "--name-status", "-r", "--root", "-m", "--first-parent", hash)
	if err == nil {
		numStatMap := parseNumStat(root, hash)
		for _, line := range strings.Split(strings.TrimRight(statusOut, "\n"), "\n") {
			if line == "" {
				continue
			}
			cols := strings.Split(line, "\t")
			if len(cols) < 2 {
				continue
			}
			rawStatus := cols[0]
			code := rawStatus[:1]
			filePath := cols[1]
			origPath := ""
			if (code == "R" || code == "C") && len(cols) >= 3 {
				origPath = cols[1]
				filePath = cols[2]
			}
			ns := numStatMap[filePath]
			detail.Files = append(detail.Files, CommitFileChange{
				Path:      filePath,
				OrigPath:  origPath,
				Status:    code,
				Additions: ns[0],
				Deletions: ns[1],
			})
		}
	}

	return detail, nil
}

// GetCommitFileDiff returns side-by-side Old (parent) vs New (commit) content for a file in a commit.
func (s *Service) GetCommitFileDiff(repoRoot string, hash string, relPath string) (*FileDiff, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}

	shortHash := hash
	if len(shortHash) > 7 {
		shortHash = shortHash[:7]
	}

	oldBytes := readGitObject(root, hash+"^:"+relPath)
	newBytes := readGitObject(root, hash+":"+relPath)
	diffOut, _, _ := runGit(root, "", "show", "--no-color", "--format=", "--unified=3", hash, "--", relPath)

	isBin := hasNullByte(oldBytes) || hasNullByte(newBytes)
	oldStr := ""
	newStr := ""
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
		OldLabel:   shortHash + "^",
		NewLabel:   shortHash,
		Hunks:      parseUnifiedDiffHunks(diffOut),
	}, nil
}

// GetStashList returns all git stash entries.
func (s *Service) GetStashList(repoRoot string) ([]StashEntry, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []StashEntry{}, nil
	}
	const sep = "\x1f"
	out, err := runGitOK(root, "stash", "list", "--format=%gd"+sep+"%H"+sep+"%gs"+sep+"%cr"+sep+"%cI")
	if err != nil {
		return []StashEntry{}, nil
	}
	list := []StashEntry{}
	idx := 0
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, sep)
		if len(parts) < 5 {
			continue
		}
		branch, title, base := parseStashSubject(parts[2])
		list = append(list, StashEntry{
			Index:   idx,
			Ref:     parts[0],
			Hash:    parts[1],
			Message: parts[2],
			Branch:  branch,
			Title:   title,
			Base:    base,
			RelDate: parts[3],
			DateISO: parts[4],
		})
		idx++
	}
	return list, nil
}

// parseStashSubject splits a stash reflog subject into its parts:
//
//	"On main: my message"            -> branch "main", title "my message"
//	"WIP on main: 1a2b3c4 fix login" -> branch "main", base "fix login"
//	"WIP on (no branch): 1a2b3c4 x"  -> branch "", base "x"
//
// Anything else comes back whole as the title.
func parseStashSubject(subject string) (branch, title, base string) {
	wip := false
	rest := subject
	switch {
	case strings.HasPrefix(rest, "WIP on "):
		wip = true
		rest = strings.TrimPrefix(rest, "WIP on ")
	case strings.HasPrefix(rest, "On "):
		rest = strings.TrimPrefix(rest, "On ")
	default:
		return "", subject, ""
	}
	i := strings.Index(rest, ": ")
	if i < 0 {
		return "", subject, ""
	}
	branch, rest = rest[:i], rest[i+2:]
	if branch == "(no branch)" {
		branch = ""
	}
	if !wip {
		return branch, rest, ""
	}
	// "<short hash> <subject>"
	if j := strings.IndexByte(rest, ' '); j > 0 {
		rest = rest[j+1:]
	}
	return branch, "", rest
}

// StashSave stashes current working tree changes.
func (s *Service) StashSave(repoRoot string, message string, includeUntracked bool) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	args := []string{"stash", "push"}
	if includeUntracked {
		args = append(args, "-u")
	}
	if m := strings.TrimSpace(message); m != "" {
		args = append(args, "-m", m)
	}
	return stashPush(root, includeUntracked, args)
}

// StashPop applies and removes a stash entry.
func (s *Service) StashPop(repoRoot string, ref string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	args := []string{"stash", "pop"}
	if strings.TrimSpace(ref) != "" {
		args = append(args, ref)
	}
	_, err := runGitOK(root, args...)
	return err
}

// StashDrop drops a stash entry.
func (s *Service) StashDrop(repoRoot string, ref string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	args := []string{"stash", "drop"}
	if strings.TrimSpace(ref) != "" {
		args = append(args, ref)
	}
	_, err := runGitOK(root, args...)
	return err
}

func readGitObject(repoRoot string, spec string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), localGitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(restrictedArgs(repoRoot), "-C", repoRoot, "show", spec)...)
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return out
}

func hasNullByte(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	return bytes.IndexByte(sample, 0) != -1
}

func parseNumStat(repoRoot string, hash string) map[string][2]int {
	res := make(map[string][2]int)
	out, err := runGitOK(repoRoot, "diff-tree", "--no-commit-id", "--numstat", "-r", "--root", "-m", "--first-parent", hash)
	if err != nil {
		return res
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		cols := strings.Split(line, "\t")
		if len(cols) < 3 {
			continue
		}
		add, _ := strconv.Atoi(cols[0])
		del, _ := strconv.Atoi(cols[1])
		res[cols[2]] = [2]int{add, del}
	}
	return res
}

// parseDecorations turns a %D line printed with --decorate=full into refs.
// Full names are needed to tell a local "feat/x" from a remote "origin/x".
// refs/stash and a remote's HEAD symref (origin/HEAD) are left out: they are
// not branches and only add noise to the log.
func parseDecorations(raw string) []CommitRef {
	refs := []CommitRef{}
	for _, part := range strings.Split(strings.TrimSpace(raw), ",") {
		p := strings.TrimSpace(part)
		kind := ""
		if after, ok := strings.CutPrefix(p, "HEAD -> "); ok {
			p, kind = after, "head"
		} else if after, ok := strings.CutPrefix(p, "tag: "); ok {
			p, kind = after, "tag"
		}
		switch {
		case p == "":
			continue
		case p == "HEAD":
			refs = append(refs, CommitRef{Name: "HEAD", Kind: "head"})
		case strings.HasPrefix(p, "refs/heads/"):
			if kind == "" {
				kind = "local"
			}
			refs = append(refs, CommitRef{Name: strings.TrimPrefix(p, "refs/heads/"), Kind: kind})
		case strings.HasPrefix(p, "refs/remotes/"):
			name := strings.TrimPrefix(p, "refs/remotes/")
			if strings.HasSuffix(name, "/HEAD") {
				continue
			}
			refs = append(refs, CommitRef{Name: name, Kind: "remote"})
		case strings.HasPrefix(p, "refs/tags/"):
			refs = append(refs, CommitRef{Name: strings.TrimPrefix(p, "refs/tags/"), Kind: "tag"})
		}
	}
	return refs
}

var hunkHeaderRe = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// parseUnifiedDiffHunks splits a single-file unified diff into standalone hunks with full headers for git apply.
func parseUnifiedDiffHunks(diffText string) []DiffHunk {
	if strings.TrimSpace(diffText) == "" {
		return []DiffHunk{}
	}

	lines := strings.Split(diffText, "\n")
	var fileHeader []string
	var hunks []DiffHunk
	var cur *DiffHunk

	flush := func() {
		if cur == nil {
			return
		}
		var sb strings.Builder
		for _, hl := range fileHeader {
			sb.WriteString(hl)
			sb.WriteByte('\n')
		}
		sb.WriteString(cur.Header)
		sb.WriteByte('\n')
		for _, l := range cur.Lines {
			sb.WriteString(l)
			sb.WriteByte('\n')
		}
		cur.Patch = sb.String()
		hunks = append(hunks, *cur)
		cur = nil
	}

	inHeader := true
	for i, line := range lines {
		// Drop trailing empty split element after final newline.
		if i == len(lines)-1 && line == "" {
			break
		}
		if strings.HasPrefix(line, "@@ ") {
			inHeader = false
			flush()
			m := hunkHeaderRe.FindStringSubmatch(line)
			oldStart, oldCount, newStart, newCount := 0, 1, 0, 1
			if len(m) >= 5 {
				oldStart, _ = strconv.Atoi(m[1])
				if m[2] != "" {
					oldCount, _ = strconv.Atoi(m[2])
				}
				newStart, _ = strconv.Atoi(m[3])
				if m[4] != "" {
					newCount, _ = strconv.Atoi(m[4])
				}
			}
			cur = &DiffHunk{
				Index:    len(hunks),
				Header:   line,
				OldStart: oldStart,
				OldCount: oldCount,
				NewStart: newStart,
				NewCount: newCount,
				Lines:    []string{},
			}
			continue
		}

		if inHeader {
			if strings.HasPrefix(line, "diff --git ") ||
				strings.HasPrefix(line, "--- ") ||
				strings.HasPrefix(line, "+++ ") {
				fileHeader = append(fileHeader, line)
			}
			continue
		}

		if cur != nil {
			cur.Lines = append(cur.Lines, line)
		}
	}
	flush()

	return hunks
}
