package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ContinueBlockers lists what keeps `git rebase --continue` from going on although no conflict
// is left. Git refuses while any tracked file has unstaged changes, and words it as "You must
// edit all merge conflicts", without naming the file.
type ContinueBlockers struct {
	// Unstaged are tracked files whose changes are not staged, without those in NameClashes.
	Unstaged []string `json:"unstaged"`
	// NameClashes are files git tracks under several names that are one file on this disk.
	// Staging does not help: it would commit the same content under every name.
	NameClashes []NameClash `json:"nameClashes"`
}

// NameClash is one file on disk that git tracks under names differing only in letter case. It
// comes from two branches adding e.g. README.md and readme.md: on a case-insensitive disk (the
// macOS and Windows default) the second one written replaces the first, which then always looks
// modified.
type NameClash struct {
	Names []ClashingName `json:"names"`
}

// ClashingName is one of the names in a NameClash.
type ClashingName struct {
	Path string `json:"path"`
	// InHead: the commit being built on already has this name; otherwise the commit being
	// applied adds it.
	InHead bool `json:"inHead"`
}

// GetContinueBlockers reports what keeps the rebase in progress from continuing.
func (s *Service) GetContinueBlockers(repoRoot string) (*ContinueBlockers, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	unstaged, err := unstagedFiles(root)
	if err != nil {
		return nil, err
	}
	res := &ContinueBlockers{Unstaged: []string{}, NameClashes: []NameClash{}}
	if len(unstaged) == 0 {
		return res, nil
	}
	clashes, err := nameClashes(root)
	if err != nil {
		return nil, err
	}
	clashing := map[string]bool{}
	for _, names := range clashes {
		if !slices.ContainsFunc(names, func(n string) bool { return slices.Contains(unstaged, n) }) {
			continue
		}
		var c NameClash
		for _, n := range names {
			clashing[n] = true
			_, _, err := runGit(root, "", "cat-file", "-e", "HEAD:"+n)
			c.Names = append(c.Names, ClashingName{Path: n, InHead: err == nil})
		}
		res.NameClashes = append(res.NameClashes, c)
	}
	for _, p := range unstaged {
		if !clashing[p] {
			res.Unstaged = append(res.Unstaged, p)
		}
	}
	return res, nil
}

// unstagedFiles are the tracked files that differ from the index: the check git itself makes
// before `rebase --continue` (submodules do not count there either).
func unstagedFiles(root string) ([]string, error) {
	out, err := runGitOK(root, "diff", "--name-only", "-z", "--ignore-submodules=all")
	if err != nil {
		return nil, err
	}
	return splitNul(out), nil
}

// nameClashes finds tracked paths that differ only in letter case and are the same file on
// disk. Asking the disk, not core.ignorecase, keeps two real files on a case-sensitive disk
// apart.
func nameClashes(root string) ([][]string, error) {
	out, err := runGitOK(root, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	byFold := map[string][]string{}
	var order []string
	for _, p := range splitNul(out) {
		k := strings.ToLower(p)
		if len(byFold[k]) == 1 {
			order = append(order, k)
		}
		byFold[k] = append(byFold[k], p)
	}
	var res [][]string
	for _, k := range order {
		names := byFold[k]
		first, err := os.Lstat(filepath.Join(root, filepath.FromSlash(names[0])))
		if err != nil {
			continue
		}
		same := []string{names[0]}
		for _, n := range names[1:] {
			if fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(n))); err == nil && os.SameFile(first, fi) {
				same = append(same, n)
			}
		}
		if len(same) > 1 {
			res = append(res, same)
		}
	}
	return res, nil
}

func splitNul(out string) []string {
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
}

// KeepClashingName settles a NameClash: git keeps tracking the file as keep, with the content
// staged for that name, and stops tracking its other names. A file edited since git stopped
// (it matches none of the staged versions) is kept as it is and staged instead of overwritten.
func (s *Service) KeepClashingName(repoRoot string, keep string) error {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return errors.New("not a git repository")
	}
	if hasUnmergedFiles(root) {
		return errors.New("resolve the conflicts first")
	}
	clashes, err := nameClashes(root)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(clashes, func(names []string) bool { return slices.Contains(names, keep) })
	if i < 0 {
		return fmt.Errorf("%s no longer shares its file with another name", keep)
	}

	onDisk, err := runGitOK(root, "hash-object", "--path="+keep, "--", keep)
	if err != nil {
		return err
	}
	edited := true
	drop := []string{"update-index", "--force-remove", "--"}
	other := ""
	for _, n := range clashes[i] {
		staged, err := runGitOK(root, "rev-parse", "--verify", ":"+n)
		if err != nil {
			return err
		}
		if strings.TrimSpace(staged) == strings.TrimSpace(onDisk) {
			edited = false
		}
		if n != keep {
			drop = append(drop, n)
			other = n
		}
	}
	if _, err := runGitOK(root, drop...); err != nil {
		return err
	}
	// The file may carry the other name on disk; this changes only the letter case.
	abs := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	if err := os.Rename(abs(other), abs(keep)); err != nil {
		return err
	}
	if edited {
		_, err = runGitOK(root, "add", "--", keep)
	} else {
		_, err = runGitOK(root, "checkout-index", "-f", "-u", "--", keep)
	}
	return err
}
