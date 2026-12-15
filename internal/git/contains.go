package git

import (
	"context"
	"errors"
	"sort"
	"strings"
)

// GetCommitBranches lists the local and remote branches that contain the commit
// (`git for-each-ref --contains`), for the commit details pane. The branch checked
// out in this working tree comes first with kind "head", then local branches,
// then remote ones, each alphabetically. A remote's HEAD symref is left out.
//
// On a big repository --contains can take seconds, so the call is bound to ctx:
// the frontend cancels it when another commit is selected. A cancelled call answers
// nothing, with no error: Wails reports a cancelled call that still fails as an
// unhandled rejection, and nobody waits for this answer anymore.
func (s *Service) GetCommitBranches(ctx context.Context, repoRoot string, hash string) ([]CommitRef, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	hash = strings.TrimSpace(hash)
	if len(hash) < 4 || len(hash) > 64 || !isHexString(hash) {
		return nil, errors.New("invalid commit hash")
	}

	const sep = "\x1f"
	out, errOut, err := runGitCtx(ctx, root, "", nil,
		"for-each-ref", "--contains="+hash, "--format=%(HEAD)"+sep+"%(refname)",
		"refs/heads", "refs/remotes")
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, nil
	}
	if err != nil {
		if msg := strings.TrimSpace(errOut); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, err
	}

	var head, local, remote []CommitRef
	for _, line := range strings.Split(out, "\n") {
		mark, ref, found := strings.Cut(line, sep)
		if !found {
			continue
		}
		switch {
		case strings.HasPrefix(ref, "refs/heads/"):
			name := strings.TrimPrefix(ref, "refs/heads/")
			if mark == "*" {
				head = append(head, CommitRef{Name: name, Kind: "head"})
			} else {
				local = append(local, CommitRef{Name: name, Kind: "local"})
			}
		case strings.HasPrefix(ref, "refs/remotes/"):
			name := strings.TrimPrefix(ref, "refs/remotes/")
			if strings.HasSuffix(name, "/HEAD") {
				continue
			}
			remote = append(remote, CommitRef{Name: name, Kind: "remote"})
		}
	}
	byName := func(refs []CommitRef) {
		sort.Slice(refs, func(i, j int) bool { return refs[i].Name < refs[j].Name })
	}
	byName(local)
	byName(remote)
	res := make([]CommitRef, 0, len(head)+len(local)+len(remote))
	res = append(res, head...)
	res = append(res, local...)
	return append(res, remote...), nil
}
