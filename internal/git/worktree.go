package git

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// WorktreeInfo is one working tree of the repository (`git worktree list`): the main one and
// every linked one, wherever it lives on disk. Another tool may be working in a linked worktree
// right now, so the Git panel shows them all next to the branches.
type WorktreeInfo struct {
	Path string `json:"path"`
	Head string `json:"head"`
	// Branch is the short branch name ("" when detached or bare).
	Branch   string `json:"branch"`
	Detached bool   `json:"detached"`
	Bare     bool   `json:"bare"`
	Locked   bool   `json:"locked"`
	// LockReason is the text given to `git worktree lock --reason` ("" if none).
	LockReason string `json:"lockReason"`
	// Prunable: the folder is gone, `git worktree prune` would remove its record.
	Prunable       bool   `json:"prunable"`
	PrunableReason string `json:"prunableReason"`
	// IsMain is the repository's main working tree (listed first by git); it can't be removed.
	IsMain bool `json:"isMain"`
	// IsCurrent is the worktree this project is opened in.
	IsCurrent bool `json:"isCurrent"`
	// Changes counts uncommitted changes (tracked and new files), -1 if it could not be read.
	Changes int `json:"changes"`
	// State is "normal", "merging", "rebasing", "cherry-picking" or "reverting".
	State string `json:"state"`
	// NewCommits counts commits of this tree that the tree the project is opened in doesn't
	// have yet: work that could be brought in.
	NewCommits int `json:"newCommits"`
}

// parseWorktreePorcelain reads `git worktree list --porcelain`: blocks of "key value" lines
// separated by blank lines. Unknown keys are skipped so newer git versions don't break it.
func parseWorktreePorcelain(out string) []WorktreeInfo {
	var list []WorktreeInfo
	var cur *WorktreeInfo
	flush := func() {
		if cur != nil {
			list = append(list, *cur)
			cur = nil
		}
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if line == "" {
			flush()
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		if key == "worktree" {
			flush()
			cur = &WorktreeInfo{Path: val, State: "normal"}
			continue
		}
		if cur == nil {
			continue
		}
		switch key {
		case "HEAD":
			cur.Head = val
		case "branch":
			cur.Branch = strings.TrimPrefix(val, "refs/heads/")
		case "detached":
			cur.Detached = true
		case "bare":
			cur.Bare = true
		case "locked":
			cur.Locked = true
			cur.LockReason = unquoteGitText(val)
		case "prunable":
			cur.Prunable = true
			cur.PrunableReason = unquoteGitText(val)
		}
	}
	flush()
	if len(list) > 0 {
		list[0].IsMain = true
	}
	return list
}

// unquoteGitText undoes git's C-style quoting of "unusual" text (a lock reason with a
// newline, for example). Plain text is returned as is.
func unquoteGitText(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}

// samePath compares two folder paths after resolving symlinks (/tmp vs /private/tmp on macOS).
func samePath(a, b string) bool {
	clean := func(p string) string {
		p = filepath.Clean(p)
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	return clean(a) == clean(b)
}

// GetWorktrees lists every working tree of the repository that repoRoot belongs to, with
// its branch, lock/prunable flags and how many uncommitted changes it has.
func (s *Service) GetWorktrees(repoRoot string) ([]WorktreeInfo, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	return listWorktrees(root)
}

// ListWorktrees lists the repository's working trees without looking inside them: no change
// counts, states or new-commit counts, so it costs one git process instead of several per
// tree. A project tab needs only to know which tree its project is (see GetWorktrees for
// the full list the Worktrees views show).
func (s *Service) ListWorktrees(repoRoot string) ([]WorktreeInfo, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	out, err := runGitOK(root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	list := parseWorktreePorcelain(out)
	for i := range list {
		list[i].IsCurrent = samePath(list[i].Path, root)
	}
	return list, nil
}

func listWorktrees(root string) ([]WorktreeInfo, error) {
	out, err := runGitOK(root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	list := parseWorktreePorcelain(out)
	var wg sync.WaitGroup
	for i := range list {
		wt := &list[i]
		wt.IsCurrent = samePath(wt.Path, root)
		if wt.Bare || wt.Prunable {
			continue
		}
		if _, err := os.Stat(wt.Path); err != nil {
			wt.Changes = -1
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _, err := runGit(wt.Path, "", "status", "--porcelain", "--ignore-submodules=dirty")
			if err != nil {
				wt.Changes = -1
			} else {
				wt.Changes = countLines(status)
			}
			wt.State = detectRepoState(wt.Path)
			if !wt.IsCurrent && wt.Head != "" {
				if n, err := runGitOK(root, "rev-list", "--count", "HEAD.."+wt.Head, "--"); err == nil {
					wt.NewCommits, _ = strconv.Atoi(strings.TrimSpace(n))
				}
			}
		}()
	}
	wg.Wait()
	return list, nil
}

func countLines(s string) int {
	n := 0
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// findLinkedWorktree returns the listed worktree at path, refusing the main working tree and
// the one this project is opened in. Only paths git itself lists are ever acted on.
func findLinkedWorktree(root, path string) (WorktreeInfo, error) {
	list, err := listWorktrees(root)
	if err != nil {
		return WorktreeInfo{}, err
	}
	for _, wt := range list {
		if wt.Path != path && !samePath(wt.Path, path) {
			continue
		}
		if wt.IsMain {
			return WorktreeInfo{}, errors.New("the main working tree can't be removed")
		}
		if wt.IsCurrent {
			return WorktreeInfo{}, errors.New("this project is opened in that worktree")
		}
		return wt, nil
	}
	return WorktreeInfo{}, fmt.Errorf("%s is not a worktree of this repository", path)
}

// RemoveWorktree deletes a linked worktree's folder and its record. Without force git refuses
// when the worktree has uncommitted changes or new files, so they are never lost unless the
// user agreed to it. A locked worktree is always refused: unlock it first. With deleteBranch
// the tree's branch is deleted too (only after the folder is gone, and never the branch this
// project is on); otherwise it stays.
func (s *Service) RemoveWorktree(repoRoot string, path string, force bool, deleteBranch bool) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	wt, err := findLinkedWorktree(root, path)
	if err != nil {
		return err
	}
	if wt.Locked {
		msg := "worktree is locked"
		if wt.LockReason != "" {
			msg += ": " + wt.LockReason
		}
		return errors.New(msg)
	}
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	if _, err = runGitOK(root, append(args, "--", wt.Path)...); err != nil {
		return err
	}
	if deleteBranch && wt.Branch != "" && wt.Branch != currentBranchName(root) {
		if _, err := runGitOK(root, "branch", "-D", wt.Branch); err != nil {
			return fmt.Errorf("the worktree was removed, but its branch was not: %w", err)
		}
	}
	return nil
}

// PruneWorktrees removes the records of worktrees whose folders no longer exist and returns
// their paths. Folders that still exist are never touched by git here.
func (s *Service) PruneWorktrees(repoRoot string) ([]string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	list, err := listWorktrees(root)
	if err != nil {
		return nil, err
	}
	var pruned []string
	for _, wt := range list {
		if wt.Prunable && !wt.Locked {
			pruned = append(pruned, wt.Path)
		}
	}
	if len(pruned) == 0 {
		return nil, nil
	}
	if _, err := runGitOK(root, "worktree", "prune"); err != nil {
		return nil, err
	}
	return pruned, nil
}

// RevealWorktree opens a listed worktree's folder in the system file manager.
func (s *Service) RevealWorktree(repoRoot string, path string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	list, err := listWorktrees(root)
	if err != nil {
		return err
	}
	for _, wt := range list {
		if wt.Path != path || wt.Prunable {
			continue
		}
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", wt.Path)
		case "windows":
			cmd = exec.Command("explorer", wt.Path)
		default:
			cmd = exec.Command("xdg-open", wt.Path)
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
	return fmt.Errorf("%s is not a worktree of this repository", path)
}
