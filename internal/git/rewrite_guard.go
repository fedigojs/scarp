package git

import (
	"fmt"
	"strings"
)

// Drop / Edit Message / Squash / Interactively Rebase from Here rewrite history with `git rebase -i <onto>`, built from the
// commits in onto..HEAD. Two cases used to go wrong silently:
//   - the commit is not on the current branch (e.g. another branch's tip shown in the "All"
//     log): it is not in the todo list, nothing is dropped, and git happily replays the rest,
//     so the user sees "success" and the commit is still there;
//   - onto..HEAD contains merge commits: a plain `rebase -i` cannot replay them (it flattens
//     the history or stops on the merge, which looked like "conflicts").
// checkRewritable refuses both before anything runs.

// checkRewritable returns an error when the commits can't be rewritten on the current branch.
// onto is the rebase base ("--root" for the whole history).
func checkRewritable(root, onto string, hashes ...string) error {
	branch := currentBranchName(root)
	for _, h := range hashes {
		if _, _, err := runGit(root, "", "merge-base", "--is-ancestor", h, "HEAD"); err != nil {
			return fmt.Errorf("commit %s is not on %s: it belongs to another branch", shortHash(h), branch)
		}
	}
	rng := onto + "..HEAD"
	if strings.TrimSpace(onto) == "" || onto == "--root" {
		rng = "HEAD"
	}
	out, err := runGitOK(root, "rev-list", "--merges", "-n", "1", rng)
	if err != nil {
		return err
	}
	if m := strings.TrimSpace(out); m != "" {
		return fmt.Errorf("history of %s after this commit contains merge commits (%s), "+
			"rewriting it would flatten them. Use Revert Commit instead", branch, shortHash(m))
	}
	return nil
}

// checkDropped makes sure a drop that git reported as done really removed the commits.
func checkDropped(root string, hashes ...string) error {
	for _, h := range hashes {
		if _, _, err := runGit(root, "", "merge-base", "--is-ancestor", h, "HEAD"); err == nil {
			return fmt.Errorf("git finished, but commit %s is still on %s", shortHash(h), currentBranchName(root))
		}
	}
	return nil
}

// resolveCommit turns a (possibly short) hash into the full commit id.
func resolveCommit(root, hash string) (string, error) {
	h := strings.TrimSpace(hash)
	if err := rejectOptionLikeArgs(h); err != nil {
		return "", err
	}
	if h == "" {
		return "", fmt.Errorf("commit hash is empty")
	}
	out, err := runGitOK(root, "rev-parse", "--verify", "--quiet", h+"^{commit}")
	if err != nil || strings.TrimSpace(out) == "" {
		return "", fmt.Errorf("unknown commit %s", h)
	}
	return strings.TrimSpace(out), nil
}
