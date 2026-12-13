package git

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Bringing work from another worktree into this one. All worktrees share one repository, so
// the other tree's commits are already here as its branch; nothing is fetched. Only committed
// work can be brought in: the other tree's uncommitted files are not in git yet. Everything
// runs in THIS tree only. The other tree (where an agent may still be working) is never
// touched: no rebase of its branch, no checkout there.

// BringCommit is one commit that would come in.
type BringCommit struct {
	Hash    string `json:"hash"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	RelDate string `json:"relDate"`
}

// BringFile is one file the other tree's commits change ("M", "A", "D", "R"...).
type BringFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

// BringInPreview says what bringing a worktree's work into this tree would do. Nothing is
// changed to compute it.
type BringInPreview struct {
	// Source is the ref that would be merged: the other tree's branch, or its commit when detached.
	Source string `json:"source"`
	// SourceLabel is the branch name or the short commit, for the UI.
	SourceLabel string        `json:"sourceLabel"`
	Target      string        `json:"target"`
	Commits     []BringCommit `json:"commits"`
	Files       []BringFile   `json:"files"`
	// ConflictCheck is "clean", "conflicts" or "unknown" (git too old for a dry run).
	ConflictCheck string   `json:"conflictCheck"`
	Conflicts     []string `json:"conflicts"`
	// The other tree: uncommitted changes there won't come; locked = someone says it is busy.
	SourceChanges int    `json:"sourceChanges"`
	SourceLocked  bool   `json:"sourceLocked"`
	LockReason    string `json:"lockReason"`
	SourceState   string `json:"sourceState"`
	// This tree.
	TargetChanges int    `json:"targetChanges"`
	TargetStaged  int    `json:"targetStaged"`
	TargetState   string `json:"targetState"`
	// TargetDetached: this tree is not on a branch, so there is nothing to bring the work into.
	TargetDetached bool `json:"targetDetached"`
	// AlreadyIn: merging would change no file here (e.g. the work was squashed in before).
	AlreadyIn bool `json:"alreadyIn"`
}

// sourceTree finds the other worktree and the ref to bring in from it.
func sourceTree(root, path string) (WorktreeInfo, string, string, error) {
	list, err := listWorktrees(root)
	if err != nil {
		return WorktreeInfo{}, "", "", err
	}
	for _, wt := range list {
		if wt.Path != path && !samePath(wt.Path, path) {
			continue
		}
		if wt.IsCurrent {
			return WorktreeInfo{}, "", "", errors.New("that is this tree")
		}
		if wt.Bare || wt.Head == "" {
			return WorktreeInfo{}, "", "", errors.New("that worktree has no commit to bring in")
		}
		if wt.Branch != "" {
			return wt, "refs/heads/" + wt.Branch, wt.Branch, nil
		}
		return wt, wt.Head, shortHash(wt.Head), nil
	}
	return WorktreeInfo{}, "", "", fmt.Errorf("%s is not a worktree of this repository", path)
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

// PreviewBringIn lists what would come from the worktree at path into this tree's branch, and
// tries the merge without touching anything (`git merge-tree`) to tell whether it conflicts.
func (s *Service) PreviewBringIn(repoRoot string, path string) (*BringInPreview, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	wt, src, label, err := sourceTree(root, path)
	if err != nil {
		return nil, err
	}
	p := &BringInPreview{
		Source:        src,
		SourceLabel:   label,
		SourceChanges: wt.Changes,
		SourceLocked:  wt.Locked,
		LockReason:    wt.LockReason,
		SourceState:   wt.State,
		TargetState:   detectRepoState(root),
		Commits:       []BringCommit{},
		Files:         []BringFile{},
		Conflicts:     []string{},
	}
	if b, err := runGitOK(root, "symbolic-ref", "--short", "-q", "HEAD"); err == nil && strings.TrimSpace(b) != "" {
		p.Target = strings.TrimSpace(b)
	} else {
		p.TargetDetached = true
		p.Target = currentBranchName(root)
	}
	if st, err := runGitOK(root, "status", "--porcelain"); err == nil {
		for _, l := range strings.Split(st, "\n") {
			if strings.TrimSpace(l) == "" {
				continue
			}
			p.TargetChanges++
			if l[0] != ' ' && l[0] != '?' {
				p.TargetStaged++
			}
		}
	}
	// Commits on their side only, oldest first.
	out, err := runGitOK(root, "log", "--reverse", "--format=%H%x1f%s%x1f%an%x1f%ar", "HEAD.."+src, "--")
	if err != nil {
		return nil, err
	}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, "\x1f")
		if len(f) == 4 {
			p.Commits = append(p.Commits, BringCommit{Hash: f[0], Subject: f[1], Author: f[2], RelDate: f[3]})
		}
	}
	if len(p.Commits) == 0 {
		p.ConflictCheck = "clean"
		return p, nil
	}
	// Files their side changed since the common ancestor (three dots).
	if out, err := runGitOK(root, "diff", "--name-status", "-M", "HEAD..."+src, "--"); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
			f := strings.Split(l, "\t")
			if len(f) >= 2 {
				p.Files = append(p.Files, BringFile{Status: f[0][:1], Path: f[len(f)-1]})
			}
		}
	}
	var tree string
	p.ConflictCheck, p.Conflicts, tree = dryRunMerge(root, src)
	if tree != "" {
		if head, err := runGitOK(root, "rev-parse", "HEAD^{tree}"); err == nil && strings.TrimSpace(head) == tree {
			p.AlreadyIn = true
		}
	}
	return p, nil
}

// dryRunMerge merges HEAD and src in memory only (git 2.38+): nothing in the working tree,
// the index or any branch changes.
func dryRunMerge(root, src string) (check string, conflicts []string, tree string) {
	out, errOut, err := runGit(root, "", "merge-tree", "--write-tree", "--name-only", "--no-messages", "HEAD", src)
	if err == nil {
		return "clean", []string{}, strings.TrimSpace(out)
	}
	// Exit code 1 means conflicts; anything else (old git without --write-tree, ...) is unknown.
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 || strings.TrimSpace(errOut) != "" {
		return "unknown", []string{}, ""
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 2 {
		return "unknown", []string{}, ""
	}
	// First line is the tree id; the rest are the conflicted files.
	files := []string{}
	seen := map[string]bool{}
	for _, l := range lines[1:] {
		l = strings.TrimSpace(l)
		if l != "" && !seen[l] {
			seen[l] = true
			files = append(files, l)
		}
	}
	if len(files) == 0 {
		return "unknown", files, ""
	}
	return "conflicts", files, ""
}

// BringInSquash adds the other tree's work to this branch as ONE new commit. It refuses when
// the dry run predicts conflicts (use a merge then: the merge flow handles conflicts) or when
// files are already staged here (they would end up in that commit). If git still stops, the
// half-done squash is rolled back so the tree is as before.
func (s *Service) BringInSquash(repoRoot string, path string, message string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	p, err := s.PreviewBringIn(root, path)
	if err != nil {
		return "", err
	}
	switch {
	case p.TargetDetached:
		return "", errors.New("this tree is not on a branch")
	case p.TargetState != "normal":
		return "", fmt.Errorf("a %s is in progress in this tree", p.TargetState)
	case len(p.Commits) == 0 || p.AlreadyIn:
		return "", errors.New("nothing to bring in: this branch already has that work")
	case p.ConflictCheck == "conflicts":
		return "", fmt.Errorf("the work conflicts with this branch in %d file(s); use Merge to resolve the conflicts", len(p.Conflicts))
	case p.TargetStaged > 0:
		return "", errors.New("some files are staged in this tree; commit or unstage them first so they don't end up in the squashed commit")
	}
	if strings.TrimSpace(message) == "" {
		message = defaultSquashMessage(p)
	}
	done := beginOp(root, "Squash")
	defer func() { done(res, err) }()
	if _, errOut, err := runGit(root, "", "merge", "--squash", p.Source); err != nil {
		// Put back only what the squash touched; unrelated local edits stay.
		_, _, _ = runGit(root, "", "reset", "--merge")
		return "", errors.New(strings.TrimSpace(errOut))
	}
	if _, err := runGitOK(root, "commit", "-q", "-m", message); err != nil {
		_, _, _ = runGit(root, "", "reset", "--merge")
		return "", err
	}
	return "merged", nil
}

func defaultSquashMessage(p *BringInPreview) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Squash '%s' into %s\n\n", p.SourceLabel, p.Target)
	for _, c := range p.Commits {
		fmt.Fprintf(&b, "- %s\n", c.Subject)
	}
	return strings.TrimRight(b.String(), "\n")
}

var slugRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// SuggestWorktreePath proposes a folder for a new worktree next to the main one:
// ~/dev/app + "feat/login" -> ~/dev/app-feat-login (with -2, -3... if taken).
func (s *Service) SuggestWorktreePath(repoRoot string, branch string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	list, err := listWorktrees(root)
	if err != nil || len(list) == 0 {
		return "", errors.New("can't read the repository's worktrees")
	}
	main := list[0].Path
	slug := strings.Trim(slugRe.ReplaceAllString(strings.ReplaceAll(branch, "/", "-"), "-"), "-.")
	if slug == "" {
		slug = "tree"
	}
	base := filepath.Join(filepath.Dir(main), filepath.Base(main)+"-"+slug)
	cand := base
	for i := 2; ; i++ {
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand, nil
		}
		cand = base + "-" + strconv.Itoa(i)
	}
}

// CreateWorktree makes a new working tree at path. With newBranch it creates branch from
// startPoint (default: this tree's HEAD); otherwise it checks out the existing branch there
// (git refuses if it is checked out in another tree). The folder must not exist or be empty,
// so nothing of the user's is ever overwritten.
func (s *Service) CreateWorktree(repoRoot, path, branch string, newBranch bool, startPoint string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	path = strings.TrimSpace(path)
	branch = strings.TrimSpace(branch)
	if !filepath.IsAbs(path) {
		return errors.New("the worktree folder must be an absolute path")
	}
	if branch == "" {
		return errors.New("choose a branch")
	}
	if err := rejectOptionLikeArgs(branch, startPoint); err != nil {
		return err
	}
	if entries, err := os.ReadDir(path); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s already exists and is not empty", path)
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	args := []string{"worktree", "add"}
	if newBranch {
		if _, err := runGitOK(root, "check-ref-format", "--branch", branch); err != nil {
			return fmt.Errorf("invalid branch name %q", branch)
		}
		args = append(args, "-b", branch, "--", path)
		if strings.TrimSpace(startPoint) != "" {
			args = append(args, strings.TrimSpace(startPoint))
		}
	} else {
		args = append(args, "--", path, branch)
	}
	_, err := runGitOK(root, args...)
	return err
}
