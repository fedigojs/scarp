package git

import (
	"errors"
	"strconv"
	"strings"
)

// BehindCount is how many commits a branch has that HEAD does not.
type BehindCount struct {
	Ref    string `json:"ref"`
	Behind int    `json:"behind"`
}

// CountBehind returns, for each ref that exists, the number of commits on it that are not in
// HEAD: "dev got N commits your branch does not have yet". Unknown refs and option-like names
// are left out instead of failing the whole call, since the list comes from a setting that names
// branches which only some repositories have.
func (s *Service) CountBehind(repoRoot string, refs []string) ([]BehindCount, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return []BehindCount{}, nil
	}
	res := []BehindCount{}
	seen := map[string]bool{}
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" || seen[ref] || strings.HasPrefix(ref, "-") || strings.Contains(ref, "..") {
			continue
		}
		seen[ref] = true
		if _, err := runGitOK(root, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}"); err != nil {
			continue
		}
		out, err := runGitOK(root, "rev-list", "--count", "--end-of-options", "HEAD.."+ref)
		if err != nil {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(out))
		if err != nil {
			continue
		}
		res = append(res, BehindCount{Ref: ref, Behind: n})
	}
	return res, nil
}

// FastForwardLocalBranch moves the local branch of a remote one ("origin/main" → "main") up to
// it, without checking anything out, when that is a fast-forward. A local branch with commits
// of its own, the current branch and a missing one are left alone. True when it moved.
func (s *Service) FastForwardLocalBranch(repoRoot string, remoteRef string) (bool, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return false, errors.New("not a git repository")
	}
	local, ok := remoteBranchLocalName(root, remoteRef)
	if !ok || !refExists(root, "refs/heads/"+local) {
		return false, nil
	}
	if cur, err := runGitOK(root, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil && strings.TrimSpace(cur) == local {
		return false, nil
	}
	oldSha, err := runGitOK(root, "rev-parse", "--verify", "refs/heads/"+local)
	if err != nil {
		return false, nil
	}
	newSha, err := runGitOK(root, "rev-parse", "--verify", "--end-of-options", remoteRef+"^{commit}")
	if err != nil {
		return false, nil
	}
	oldSha, newSha = strings.TrimSpace(oldSha), strings.TrimSpace(newSha)
	if oldSha == newSha {
		return false, nil
	}
	if _, err := runGitOK(root, "merge-base", "--is-ancestor", oldSha, newSha); err != nil {
		return false, nil // the local branch has commits of its own
	}
	// The old value pins the update: if the branch moved meanwhile, git refuses.
	if _, err := runGitOK(root, "update-ref", "-m", "scarp: fast-forward to "+remoteRef, "refs/heads/"+local, newSha, oldSha); err != nil {
		return false, err
	}
	return true, nil
}
