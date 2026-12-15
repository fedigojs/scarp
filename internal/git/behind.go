package git

import (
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
