package git

import (
	"errors"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CleanupBranch is a local branch that may no longer be needed, with the reasons why.
type CleanupBranch struct {
	Name       string `json:"name"`
	Hash       string `json:"hash"`
	Subject    string `json:"subject"`
	Author     string `json:"author"`
	CommitTime int64  `json:"commitTime"`
	Upstream   string `json:"upstream"`
	// MergedInto is the base branch it is fully merged into ("" when it is not).
	MergedInto string `json:"mergedInto"`
	// Gone: its remote branch was deleted (usually after the pull request was merged).
	Gone bool `json:"gone"`
	// Stale: no commit for longer than the chosen number of days.
	Stale bool `json:"stale"`
	// Unmerged counts commits that are in no base branch: what deleting it would lose.
	Unmerged int `json:"unmerged"`
}

// CleanupOptions says what counts as done with: merged into one of Bases (e.g. "main, dev";
// the remote copy is used when there is one), no commit for StaleDays (0: off), and which
// branches never to offer (Exclude: globs such as "release/*").
type CleanupOptions struct {
	Bases     []string `json:"bases"`
	StaleDays int      `json:"staleDays"`
	Exclude   []string `json:"exclude"`
}

// resolveBaseRefs maps base names to refs that exist, preferring the remote copy of the
// branch's remote (origin), which is what pull requests are merged into.
func resolveBaseRefs(root string, bases []string) []string {
	var refs []string
	seen := map[string]bool{}
	for _, b := range bases {
		b = strings.TrimSpace(b)
		if b == "" || strings.HasPrefix(b, "-") || strings.Contains(b, "..") {
			continue
		}
		for _, cand := range []string{"origin/" + b, b} {
			if refExists(root, cand) {
				if !seen[cand] {
					seen[cand] = true
					refs = append(refs, cand)
				}
				break
			}
		}
	}
	return refs
}

func excluded(name string, globs []string) bool {
	for _, g := range globs {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if ok, _ := path.Match(g, name); ok {
			return true
		}
	}
	return false
}

// GetCleanupBranches lists local branches that are merged, whose remote is gone, or that are
// stale. Never listed: the current branch, branches checked out in a worktree, the base
// branches themselves and excluded ones. Nothing is deleted here.
func (s *Service) GetCleanupBranches(repoRoot string, opts CleanupOptions) ([]CleanupBranch, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	baseRefs := resolveBaseRefs(root, opts.Bases)
	keep := map[string]bool{}
	for _, b := range opts.Bases {
		keep[strings.TrimSpace(b)] = true
	}
	if out, err := runGitOK(root, "worktree", "list", "--porcelain"); err == nil {
		for _, wt := range parseWorktreePorcelain(out) {
			if wt.Branch != "" {
				keep[wt.Branch] = true
			}
		}
	}
	if cur, err := runGitOK(root, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		keep[strings.TrimSpace(cur)] = true
	}

	mergedInto := map[string]string{}
	for _, ref := range baseRefs {
		out, err := runGitOK(root, "branch", "--merged", ref, "--format=%(refname:short)")
		if err != nil {
			continue
		}
		for _, line := range strings.Split(out, "\n") {
			if n := strings.TrimSpace(line); n != "" && mergedInto[n] == "" {
				mergedInto[n] = ref
			}
		}
	}

	const sep = "\x1f"
	format := strings.Join([]string{
		"%(refname:short)", "%(objectname)", "%(subject)", "%(authorname)",
		"%(committerdate:unix)", "%(upstream:short)", "%(upstream:track)",
	}, sep)
	out, err := runGitOK(root, "for-each-ref", "--sort=committerdate", "--format="+format, "refs/heads")
	if err != nil {
		return nil, err
	}
	staleBefore := int64(0)
	if opts.StaleDays > 0 {
		staleBefore = time.Now().Add(-time.Duration(opts.StaleDays) * 24 * time.Hour).Unix()
	}
	res := []CleanupBranch{}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		parts := strings.Split(line, sep)
		if len(parts) < 7 || keep[parts[0]] || excluded(parts[0], opts.Exclude) {
			continue
		}
		ts, _ := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64)
		_, _, gone := parseUpstreamTrack(parts[6])
		b := CleanupBranch{
			Name:       parts[0],
			Hash:       parts[1],
			Subject:    parts[2],
			Author:     parts[3],
			CommitTime: ts,
			Upstream:   parts[5],
			MergedInto: mergedInto[parts[0]],
			Gone:       gone,
			Stale:      staleBefore > 0 && ts > 0 && ts < staleBefore,
		}
		if b.MergedInto == "" && !b.Gone && !b.Stale {
			continue
		}
		if b.MergedInto == "" && len(baseRefs) > 0 {
			args := []string{"rev-list", "--count", parts[1]}
			for _, ref := range baseRefs {
				args = append(args, "^"+ref)
			}
			if n, err := runGitOK(root, args...); err == nil {
				b.Unmerged, _ = strconv.Atoi(strings.TrimSpace(n))
			}
		}
		res = append(res, b)
	}
	return res, nil
}

// DeletedBranch reports one branch of DeleteBranches: the commit it pointed at (to restore it)
// or why it was not deleted.
type DeletedBranch struct {
	Name  string `json:"name"`
	Hash  string `json:"hash"`
	Error string `json:"error"`
}

// DeleteBranches deletes local branches, each only if it still points at the commit the user
// saw in the preview (expected[name]): a branch that got new commits meanwhile is kept. The
// current branch is never deleted (git refuses it too).
func (s *Service) DeleteBranches(repoRoot string, expected map[string]string) ([]DeletedBranch, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	names := make([]string, 0, len(expected))
	for name := range expected {
		names = append(names, name)
	}
	sort.Strings(names)
	res := []DeletedBranch{}
	for _, name := range names {
		want := expected[name]
		d := DeletedBranch{Name: name}
		if strings.HasPrefix(name, "-") || name == "" {
			d.Error = "invalid branch name"
			res = append(res, d)
			continue
		}
		got, err := runGitOK(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
		got = strings.TrimSpace(got)
		switch {
		case err != nil:
			d.Error = "branch no longer exists"
		case want != "" && got != want:
			d.Error = "branch has new commits since the preview; kept"
		default:
			if _, err := runGitOK(root, "branch", "-D", "--", name); err != nil {
				d.Error = err.Error()
			} else {
				d.Hash = got
			}
		}
		res = append(res, d)
	}
	return res, nil
}
