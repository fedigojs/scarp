package git

import (
	"strconv"
	"strings"
	"sync"
)

// RepoSummary is what the repository switcher shows for each repository of a project: enough
// to see at a glance which one has work to push, without loading its whole status.
type RepoSummary struct {
	Root     string `json:"root"`
	Branch   string `json:"branch"`
	Detached bool   `json:"detached"`
	Upstream string `json:"upstream"`
	// Outgoing: commits a push would send. Against the upstream when the branch has one;
	// otherwise the commits on no remote branch at all (a branch an agent created locally).
	Outgoing int `json:"outgoing"`
	// Behind: upstream commits not in the branch (0 without an upstream).
	Behind int `json:"behind"`
	// Changes: changed or untracked paths (not committed yet).
	Changes   int  `json:"changes"`
	Conflicts int  `json:"conflicts"`
	HasRemote bool `json:"hasRemote"`
	// State: "normal", "merging", "rebasing"...
	State string `json:"state"`
	// Error: why this repository could not be read (it was removed, say). The others still are.
	Error string `json:"error,omitempty"`
}

// GetRepoSummaries reads a summary of each repository. One unreadable repository does not
// fail the call: its entry carries the error. Reads are local only (no fetch) and take no
// optional locks, so an agent committing in one of them at the same time is not disturbed.
func (s *Service) GetRepoSummaries(roots []string) []RepoSummary {
	res := make([]RepoSummary, len(roots))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, root := range roots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			res[i] = repoSummary(root)
		}()
	}
	wg.Wait()
	return res
}

func repoSummary(dir string) RepoSummary {
	sum := RepoSummary{Root: dir, State: "normal"}
	root, ok := resolveGitRoot(dir)
	if !ok {
		sum.Error = "not a git repository"
		return sum
	}
	out, err := runGitOK(root, "status", "--porcelain=v2", "--branch")
	if err != nil {
		sum.Error = strings.TrimSpace(err.Error())
		return sum
	}
	head := ""
	hasAB := false
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		switch {
		case line == "":
		case strings.HasPrefix(line, "# branch.oid "):
			head = strings.TrimPrefix(line, "# branch.oid ")
		case strings.HasPrefix(line, "# branch.head "):
			b := strings.TrimPrefix(line, "# branch.head ")
			if b == "(detached)" {
				sum.Detached = true
				sum.Branch = "HEAD"
				if len(head) >= 7 {
					sum.Branch = head[:7]
				}
			} else {
				sum.Branch = b
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			sum.Upstream = strings.TrimPrefix(line, "# branch.upstream ")
		case strings.HasPrefix(line, "# branch.ab "):
			parts := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			if len(parts) == 2 {
				hasAB = true
				sum.Outgoing, _ = strconv.Atoi(strings.TrimPrefix(parts[0], "+"))
				sum.Behind, _ = strconv.Atoi(strings.TrimPrefix(parts[1], "-"))
			}
		case strings.HasPrefix(line, "u "):
			sum.Conflicts++
			sum.Changes++
		case strings.HasPrefix(line, "#"):
		default: // "1 ", "2 " changed, "? " untracked
			sum.Changes++
		}
	}
	sum.State = detectRepoState(root)
	if remotes, _, err := runGit(root, "", "remote"); err == nil {
		sum.HasRemote = strings.TrimSpace(remotes) != ""
	}
	// No upstream (or it is gone): what a push would send is what no remote has yet. A
	// detached HEAD or an unborn branch is not pushed from the switcher.
	if !hasAB && !sum.Detached && head != "" && head != "(initial)" && sum.HasRemote {
		if n, _, err := runGit(root, "", "rev-list", "--count", "HEAD", "--not", "--remotes"); err == nil {
			sum.Outgoing, _ = strconv.Atoi(strings.TrimSpace(n))
		}
	}
	return sum
}
