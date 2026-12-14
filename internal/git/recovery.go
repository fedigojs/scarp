package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StashAndCheckout switches to branch when uncommitted changes (tracked or new files) would be
// overwritten by a plain checkout: the changes are stashed first (new files included) and the
// stash entry is named after both branches. If the checkout still fails, the changes are put
// back, so nothing is left hidden in the stash. Returns the stash message, or "" when there
// was nothing to stash.
func (s *Service) StashAndCheckout(repoRoot string, branch string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if err := rejectOptionLikeArgs(branch); err != nil {
		return "", err
	}
	status, err := runGitOK(root, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) == "" {
		_, err := runGitOK(root, "checkout", branch)
		return "", err
	}
	cur := currentBranchName(root)
	msg := fmt.Sprintf("Changes on '%s' before switching to '%s'", cur, branch)
	before := stashTop(root)
	if _, err := runGitOK(root, "stash", "push", "--include-untracked", "-m", msg); err != nil {
		return "", err
	}
	// Status can list changes git stash doesn't save (a dirty submodule): then nothing was
	// stashed, and a "pop" below would apply an older, unrelated stash entry.
	stashed := stashTop(root) != before
	if !stashed {
		msg = ""
	}
	if _, err := runGitOK(root, "checkout", branch); err != nil {
		if !stashed {
			return "", err
		}
		if _, popErr := runGitOK(root, "stash", "pop", "--index"); popErr != nil {
			return "", fmt.Errorf("%w\n\nYour changes are kept in Stashes as \"%s\"", err, msg)
		}
		return "", err
	}
	return msg, nil
}

// currentBranchName is the checked-out branch, or the short commit hash when detached.
func currentBranchName(root string) string {
	if out, err := runGitOK(root, "symbolic-ref", "--short", "-q", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	out, _ := runGitOK(root, "rev-parse", "--short", "HEAD")
	return strings.TrimSpace(out)
}

// UnreachableAfterLeavingHead counts commits that only a detached HEAD points to (not on any
// branch, tag or remote branch). Leaving HEAD makes them hard to find (only the reflog has
// them), so the UI asks first. Zero when HEAD is on a branch.
func (s *Service) UnreachableAfterLeavingHead(repoRoot string) (int, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return 0, errors.New("not a git repository")
	}
	if _, err := runGitOK(root, "symbolic-ref", "-q", "HEAD"); err == nil {
		return 0, nil
	}
	out, err := runGitOK(root, "rev-list", "--count", "HEAD", "--not", "--branches", "--tags", "--remotes")
	if err != nil {
		return 0, err
	}
	n := 0
	_, _ = fmt.Sscanf(strings.TrimSpace(out), "%d", &n)
	return n, nil
}

// indexLockMinAge: a lock file younger than this may belong to a git command that is still
// running, so it is never removed.
const indexLockMinAge = 5 * time.Second

// RemoveStaleIndexLock deletes .git/index.lock left behind by a git process that crashed or was
// killed ("Unable to create '.../index.lock': File exists"). It refuses when there is no lock
// or the lock is fresh (a git command may still be running).
func (s *Service) RemoveStaleIndexLock(repoRoot string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	out, err := runGitOK(root, "rev-parse", "--git-path", "index.lock")
	if err != nil {
		return err
	}
	lock := strings.TrimSpace(out)
	if !filepath.IsAbs(lock) {
		lock = filepath.Join(root, lock)
	}
	st, err := os.Stat(lock)
	if os.IsNotExist(err) {
		return errors.New("there is no lock file: the repository is not locked")
	}
	if err != nil {
		return err
	}
	if age := time.Since(st.ModTime()); age < indexLockMinAge {
		return errors.New("the lock file was just created: a Git command is probably still running. Wait for it to finish and try again")
	}
	return os.Remove(lock)
}

// Rerere ("reuse recorded resolution") makes git remember how a conflict was resolved and apply
// the same resolution when the same conflict comes back, e.g. on every rebase of a long-lived
// branch. States: "on", "off", or "declined" (the user said no to the offer for this repository).
const rerereDeclinedKey = "scarp.rerereOffer"

// GetRerereState reports whether conflict resolutions are remembered in this repository.
func (s *Service) GetRerereState(repoRoot string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if out, err := runGitOK(root, "config", "--bool", "rerere.enabled"); err == nil && strings.TrimSpace(out) == "true" {
		return "on", nil
	}
	if out, err := runGitOK(root, "config", rerereDeclinedKey); err == nil && strings.TrimSpace(out) == "declined" {
		return "declined", nil
	}
	return "off", nil
}

// SetRerereState turns remembered resolutions on or off for this repository (its own
// .git/config), or records that the user declined the offer. With "on", a reused resolution is
// also staged (rerere.autoUpdate), so the file no longer shows up as conflicted.
func (s *Service) SetRerereState(repoRoot string, state string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	switch state {
	case "on":
		if _, err := runGitOK(root, "config", "--local", "rerere.enabled", "true"); err != nil {
			return err
		}
		_, err := runGitOK(root, "config", "--local", "rerere.autoUpdate", "true")
		return err
	case "off":
		_, err := runGitOK(root, "config", "--local", "rerere.enabled", "false")
		return err
	case "declined":
		_, err := runGitOK(root, "config", "--local", rerereDeclinedKey, "declined")
		return err
	}
	return fmt.Errorf("unknown state %q", state)
}
