package git

import (
	"errors"
	"path/filepath"
	"strings"
)

// BranchChanges lists the files a branch changed since it left its base, plus the working
// tree's edits and new files.
type BranchChanges struct {
	Base  string   `json:"base"`  // the ref compared with, e.g. origin/main
	Files []string `json:"files"` // absolute paths
}

// defaultBaseCandidates are tried in order when no base is given.
var defaultBaseCandidates = []string{"origin/HEAD", "main", "master", "origin/main", "origin/master"}

// BranchChangedFiles returns what the current branch changed since its merge base with base
// (the remote's default branch when base is ""), including uncommitted and untracked files.
// Changes that only base got after the branch left it are not listed.
func (s *Service) BranchChangedFiles(repoRoot string, base string) (*BranchChanges, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	base = strings.TrimSpace(base)
	if strings.HasPrefix(base, "-") {
		return nil, errors.New("invalid base ref")
	}
	cands := defaultBaseCandidates
	if base != "" {
		cands = []string{base}
	}
	resolved := ""
	for _, c := range cands {
		if _, err := runGitOK(root, "rev-parse", "--verify", "--quiet", c+"^{commit}"); err == nil {
			resolved = c
			break
		}
	}
	if resolved == "" {
		if base != "" {
			return nil, errors.New("unknown ref " + base)
		}
		return nil, errors.New("no main or master branch to compare with")
	}
	if resolved == "origin/HEAD" {
		if name, err := runGitOK(root, "rev-parse", "--abbrev-ref", "origin/HEAD"); err == nil && strings.TrimSpace(name) != "" {
			resolved = strings.TrimSpace(name)
		}
	}
	mb, err := runGitOK(root, "merge-base", "HEAD", resolved)
	if err != nil {
		return nil, err
	}
	diff, err := runGitOK(root, "diff", "--name-only", "--no-renames", "-z", strings.TrimSpace(mb), "--")
	if err != nil {
		return nil, err
	}
	untracked, err := runGitOK(root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := &BranchChanges{Base: resolved, Files: []string{}}
	for _, p := range strings.Split(diff+untracked, "\x00") {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out.Files = append(out.Files, filepath.Join(root, filepath.FromSlash(p)))
	}
	return out, nil
}
