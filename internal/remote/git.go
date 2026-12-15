package remote

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"scarp/internal/git"
	"scarp/internal/workspace"
)

func (s *Service) runRemoteGit(alias, remoteRoot string, stdin []byte, timeout time.Duration, args ...string) (string, string, error) {
	if strings.TrimSpace(remoteRoot) == "" {
		return "", "", errors.New("remote root is empty")
	}
	quoted := make([]string, 0, len(args)+3)
	quoted = append(quoted, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "git", "-C", shellQuote(remoteRoot))
	for _, a := range args {
		quoted = append(quoted, shellQuote(a))
	}
	return s.runSSH(context.Background(), alias, stdin, strings.Join(quoted, " "), timeout)
}

// remoteGitTop returns the top folder of the repository containing remoteRoot. Paths in git
// status are relative to it, so every call that takes such paths must run there: the project
// can be a sub-folder of the repository (a monorepo package opened on its own).
func (s *Service) remoteGitTop(alias, remoteRoot string) (string, error) {
	out, _, err := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	top := strings.TrimSpace(out)
	if top == "" {
		return "", errors.New("not a git repository")
	}
	return top, nil
}

// RemoteGitStatus inspects Git status in remoteRoot on an SSH host.
func (s *Service) RemoteGitStatus(alias string, remoteRoot string) (*git.RepoStatus, error) {
	out, _, err := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, "rev-parse", "--show-toplevel")
	if err != nil {
		return &git.RepoStatus{IsRepo: false, Changes: []git.FileChange{}}, nil
	}
	gitRoot := strings.TrimSpace(out)

	statusOut, _, err := s.runRemoteGit(alias, gitRoot, nil, 15*time.Second, "status", "--porcelain=v2", "--branch", "-uall")
	if err != nil {
		return &git.RepoStatus{IsRepo: false, Changes: []git.FileChange{}}, nil
	}

	st := parseRemoteGitStatus(gitRoot, statusOut)
	return st, nil
}

func parseRemoteGitStatus(gitRoot, out string) *git.RepoStatus {
	st := &git.RepoStatus{
		IsRepo:  true,
		Root:    gitRoot,
		State:   "normal",
		Changes: make([]git.FileChange, 0, 16),
	}

	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "# branch.oid "):
			oid := strings.TrimSpace(strings.TrimPrefix(line, "# branch.oid "))
			if oid != "(initial)" {
				st.HeadHash = oid
			}
		case strings.HasPrefix(line, "# branch.head "):
			head := strings.TrimSpace(strings.TrimPrefix(line, "# branch.head "))
			if head == "(detached)" {
				st.Detached = true
				st.Branch = "HEAD"
			} else {
				st.Branch = head
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			st.Upstream = strings.TrimSpace(strings.TrimPrefix(line, "# branch.upstream "))
		case strings.HasPrefix(line, "# branch.ab "):
			parts := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			for _, p := range parts {
				if strings.HasPrefix(p, "+") {
					st.Ahead, _ = strconv.Atoi(p[1:])
				} else if strings.HasPrefix(p, "-") {
					st.Behind, _ = strconv.Atoi(p[1:])
				}
			}
		case strings.HasPrefix(line, "? "):
			rel := strings.TrimPrefix(line, "? ")
			st.Changes = append(st.Changes, git.FileChange{
				Path:        rel,
				IndexStatus: "?",
				WorkStatus:  "?",
				Staged:      "none",
				Untracked:   true,
			})
		case strings.HasPrefix(line, "1 "):
			// 1 XY sub mH mI mW hH hI path
			parts := strings.SplitN(line, " ", 9)
			if len(parts) < 9 {
				continue
			}
			xy := parts[1]
			idx, work := xyStatusChar(xy, 0), xyStatusChar(xy, 1)
			st.Changes = append(st.Changes, git.FileChange{
				Path:        parts[8],
				IndexStatus: idx,
				WorkStatus:  work,
				Staged:      stagedFlag(idx, work),
			})
		case strings.HasPrefix(line, "2 "):
			// 2 XY sub mH mI mW hH hI Xscore path\torigPath
			parts := strings.SplitN(line, " ", 10)
			if len(parts) < 10 {
				continue
			}
			xy := parts[1]
			idx, work := xyStatusChar(xy, 0), xyStatusChar(xy, 1)
			paths := strings.SplitN(parts[9], "\t", 2)
			orig := ""
			if len(paths) == 2 {
				orig = paths[1]
			}
			st.Changes = append(st.Changes, git.FileChange{
				Path:        paths[0],
				OrigPath:    orig,
				IndexStatus: idx,
				WorkStatus:  work,
				Staged:      stagedFlag(idx, work),
			})
		case strings.HasPrefix(line, "u "):
			parts := strings.SplitN(line, " ", 11)
			if len(parts) < 11 {
				continue
			}
			st.Changes = append(st.Changes, git.FileChange{
				Path:        parts[10],
				IndexStatus: "U",
				WorkStatus:  "U",
				Staged:      "none",
				Conflicted:  true,
			})
		}
	}
	return st
}

func xyStatusChar(xy string, idx int) string {
	if idx >= len(xy) || xy[idx] == '.' {
		return ""
	}
	return string(xy[idx])
}

func stagedFlag(idx, work string) string {
	hasIdx := idx != "" && idx != "?"
	hasWork := work != "" && work != "?"
	if hasIdx && hasWork {
		return "partial"
	}
	if hasIdx {
		return "full"
	}
	return "none"
}

// RemoteGitBranches lists local and remote branches on the SSH host.
func (s *Service) RemoteGitBranches(alias string, remoteRoot string) ([]git.BranchInfo, error) {
	format := "%(HEAD)\x1f%(refname:short)\x1f%(refname)\x1f%(upstream:short)\x1f%(objectname:short)\x1f%(contents:subject)\x1f%(committerdate:unix)"
	out, _, err := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second,
		"for-each-ref", "--sort=-committerdate", "--format="+format, "refs/heads", "refs/remotes")
	if err != nil {
		return []git.BranchInfo{}, nil
	}

	branches := make([]git.BranchInfo, 0, 16)
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x1f")
		if len(parts) < 7 {
			continue
		}
		name := parts[1]
		full := parts[2]
		if strings.HasSuffix(name, "/HEAD") {
			continue
		}
		commitTime, _ := strconv.ParseInt(strings.TrimSpace(parts[6]), 10, 64)
		branches = append(branches, git.BranchInfo{
			Name:       name,
			FullName:   full,
			IsCurrent:  parts[0] == "*",
			IsRemote:   strings.HasPrefix(full, "refs/remotes/"),
			Upstream:   parts[3],
			Hash:       parts[4],
			Subject:    parts[5],
			CommitTime: commitTime,
		})
	}
	return branches, nil
}

// RemoteGitLog returns recent commit history from the remote repository.
func (s *Service) RemoteGitLog(alias string, remoteRoot string, branchFilter string, search string, limit int) ([]git.CommitEntry, error) {
	if limit <= 0 || limit > 400 {
		limit = 120
	}
	args := []string{
		"log",
		fmt.Sprintf("-n%d", limit),
		"--pretty=format:%H\x1f%h\x1f%P\x1f%an\x1f%ae\x1f%aI\x1f%ar\x1f%s\x1f%D",
	}
	if branchFilter == "" || branchFilter == "ALL" {
		args = append(args, "--all")
	} else if branchFilter != "HEAD" {
		args = append(args, branchFilter)
	}
	if q := strings.TrimSpace(search); q != "" {
		args = append(args, "--grep="+q, "-i")
	}

	out, _, err := s.runRemoteGit(alias, remoteRoot, nil, 20*time.Second, args...)
	if err != nil {
		return []git.CommitEntry{}, nil
	}

	entries := make([]git.CommitEntry, 0, 64)
	for i, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x1f")
		if len(parts) < 9 {
			continue
		}
		var parents []string
		if strings.TrimSpace(parts[2]) != "" {
			parents = strings.Fields(parts[2])
		}
		refs := parseRemoteDecorations(parts[8])
		isHead := false
		for _, r := range refs {
			if r.Kind == "head" {
				isHead = true
			}
		}
		var edges []git.GraphEdge
		if i > 0 {
			edges = []git.GraphEdge{{FromLane: 0, ToLane: 0, ColorIdx: 0, Kind: "straight"}}
		}
		entries = append(entries, git.CommitEntry{
			Hash:        parts[0],
			ShortHash:   parts[1],
			Parents:     parents,
			Author:      parts[3],
			Email:       parts[4],
			DateISO:     parts[5],
			RelDate:     parts[6],
			Subject:     parts[7],
			Refs:        refs,
			Lane:        0,
			ColorIdx:    0,
			MaxLanes:    1,
			HasIncoming: i > 0,
			IsHead:      isHead,
			Edges:       edges,
		})
	}
	return entries, nil
}

func parseRemoteDecorations(raw string) []git.CommitRef {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []git.CommitRef
	for _, tok := range strings.Split(raw, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		switch {
		case strings.HasPrefix(tok, "HEAD -> "):
			out = append(out, git.CommitRef{Name: strings.TrimPrefix(tok, "HEAD -> "), Kind: "head"})
		case tok == "HEAD":
			out = append(out, git.CommitRef{Name: "HEAD", Kind: "head"})
		case strings.HasPrefix(tok, "tag: "):
			out = append(out, git.CommitRef{Name: strings.TrimPrefix(tok, "tag: "), Kind: "tag"})
		case strings.Contains(tok, "/"):
			out = append(out, git.CommitRef{Name: tok, Kind: "remote"})
		default:
			out = append(out, git.CommitRef{Name: tok, Kind: "local"})
		}
	}
	return out
}

// RemoteGitCommitDetail fetches full commit metadata and touched files on the remote server.
func (s *Service) RemoteGitCommitDetail(alias string, remoteRoot string, hash string) (*git.CommitDetail, error) {
	metaOut, _, err := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second,
		"show", "-s", "--pretty=format:%H\x1f%h\x1f%P\x1f%an\x1f%ae\x1f%aI\x1f%ar\x1f%s\x1f%b", hash)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(metaOut, "\x1f")
	if len(parts) < 9 {
		return nil, errors.New("unexpected git show output")
	}
	var parents []string
	if strings.TrimSpace(parts[2]) != "" {
		parents = strings.Fields(parts[2])
	}

	filesOut, _, _ := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second,
		"show", "--pretty=format:", "--name-status", hash)
	files := make([]git.CommitFileChange, 0, 8)
	for _, line := range strings.Split(filesOut, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		status := cols[0]
		if len(status) > 1 {
			status = status[:1]
		}
		fp := cols[1]
		orig := ""
		if len(cols) >= 3 {
			orig = cols[1]
			fp = cols[2]
		}
		files = append(files, git.CommitFileChange{
			Path:     fp,
			OrigPath: orig,
			Status:   status,
		})
	}

	return &git.CommitDetail{
		Hash:      parts[0],
		ShortHash: parts[1],
		Parents:   parents,
		Author:    parts[3],
		Email:     parts[4],
		DateISO:   parts[5],
		RelDate:   parts[6],
		Subject:   parts[7],
		Body:      strings.TrimSpace(parts[8]),
		Files:     files,
	}, nil
}

// RemoteGitWorkingDiff returns side-by-side before/after file content for a working/staged change on the remote host.
func (s *Service) RemoteGitWorkingDiff(alias string, remoteRoot string, relPath string, staged bool) (*git.FileDiff, error) {
	top, err := s.remoteGitTop(alias, remoteRoot)
	if err != nil {
		return nil, err
	}
	remoteRoot = top
	oldRef := "HEAD:" + relPath
	oldLabel := "HEAD"
	if !staged {
		// Compare index (if tracked) vs working tree
		if _, _, err := s.runRemoteGit(alias, remoteRoot, nil, 10*time.Second, "cat-file", "-e", ":"+relPath); err == nil {
			oldRef = ":" + relPath
			oldLabel = "Index"
		}
	}

	oldContent, _, _ := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, "show", oldRef)
	var newContent string
	newLabel := "Working Tree"
	if staged {
		newContent, _, _ = s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, "show", ":"+relPath)
		newLabel = "Staged"
	} else {
		absPath := path.Join(remoteRoot, relPath)
		if fc, err := s.ReadRemoteFile(alias, absPath); err == nil && fc != nil {
			newContent = fc.Content
		}
	}

	return &git.FileDiff{
		Path:       relPath,
		Staged:     staged,
		Language:   workspace.DetectLanguage(relPath),
		OldContent: oldContent,
		NewContent: newContent,
		OldLabel:   oldLabel,
		NewLabel:   newLabel,
		Hunks:      []git.DiffHunk{},
	}, nil
}

// RemoteGitCommitFileDiff returns side-by-side before/after file content for a single file in a remote commit.
func (s *Service) RemoteGitCommitFileDiff(alias string, remoteRoot string, hash string, relPath string) (*git.FileDiff, error) {
	oldContent, _, _ := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, "show", hash+"^:"+relPath)
	newContent, _, _ := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, "show", hash+":"+relPath)
	short := hash
	if len(short) > 7 {
		short = short[:7]
	}
	return &git.FileDiff{
		Path:       relPath,
		Language:   workspace.DetectLanguage(relPath),
		OldContent: oldContent,
		NewContent: newContent,
		OldLabel:   short + "^",
		NewLabel:   short,
		Hunks:      []git.DiffHunk{},
	}, nil
}

func (s *Service) RemoteGitStage(alias string, remoteRoot string, paths []string) error {
	top, err := s.remoteGitTop(alias, remoteRoot)
	if err != nil {
		return err
	}
	remoteRoot = top
	if len(paths) == 0 {
		_, _, err := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, "add", "-A")
		return err
	}
	args := append([]string{"add", "--"}, paths...)
	_, _, err = s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, args...)
	return err
}

func (s *Service) RemoteGitUnstage(alias string, remoteRoot string, paths []string) error {
	top, err := s.remoteGitTop(alias, remoteRoot)
	if err != nil {
		return err
	}
	remoteRoot = top
	if len(paths) == 0 {
		_, _, err := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, "reset", "HEAD")
		return err
	}
	args := append([]string{"reset", "HEAD", "--"}, paths...)
	_, _, err = s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second, args...)
	return err
}

// RemoteGitDiscard rolls back changes like the local DiscardFiles: tracked files go back to
// their index version, new (untracked) files are deleted. Paths are relative to the repository
// top folder, as git status reports them.
func (s *Service) RemoteGitDiscard(alias string, remoteRoot string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	top, err := s.remoteGitTop(alias, remoteRoot)
	if err != nil {
		return err
	}
	// `git checkout --` fails on a path git doesn't know, and then rolls back nothing at all.
	lsArgs := append([]string{"ls-files", "-z", "--"}, paths...)
	out, _, err := s.runRemoteGit(alias, top, nil, 15*time.Second, lsArgs...)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			known[p] = true
		}
	}
	var tracked, untracked []string
	for _, p := range paths {
		if known[p] {
			tracked = append(tracked, p)
		} else {
			untracked = append(untracked, p)
		}
	}
	if len(tracked) > 0 {
		args := append([]string{"checkout", "--"}, tracked...)
		if _, _, err := s.runRemoteGit(alias, top, nil, 15*time.Second, args...); err != nil {
			return err
		}
	}
	if len(untracked) > 0 {
		// git clean only removes untracked, non-ignored files: never a tracked or ignored one.
		args := append([]string{"clean", "-f", "-q", "--"}, untracked...)
		if _, _, err := s.runRemoteGit(alias, top, nil, 15*time.Second, args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) RemoteGitCommit(alias string, remoteRoot string, message string, amend bool) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", errors.New("commit message is required")
	}
	args := []string{"commit", "-F", "-"}
	if amend {
		args = append(args, "--amend")
	}
	out, _, err := s.runRemoteGit(alias, remoteRoot, []byte(message), 20*time.Second, args...)
	return strings.TrimSpace(out), err
}

func (s *Service) RemoteGitFetch(alias string, remoteRoot string) (string, error) {
	out, errOut, err := s.runRemoteGit(alias, remoteRoot, nil, 45*time.Second, "fetch", "--all", "--prune")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out + "\n" + errOut), nil
}

// RemoteGitPull updates the server checkout with strategy "rebase", "merge" or "ff-only".
// A refused fast-forward on diverged branches returns git.ResultDiverged.
func (s *Service) RemoteGitPull(alias string, remoteRoot string, strategy string) (string, error) {
	// Name the strategy explicitly: the server's pull.rebase / pull.ff config must not turn the
	// chosen merge into a rebase, or fail on diverged branches.
	switch strategy {
	case git.StrategyMerge, git.StrategyFFOnly:
	default:
		strategy = git.StrategyRebase
	}
	args := git.PullArgs(strategy, strategy == git.StrategyRebase)
	out, errOut, err := s.runRemoteGit(alias, remoteRoot, nil, 60*time.Second, args...)
	if err != nil {
		if strategy == git.StrategyFFOnly {
			counts, _, cerr := s.runRemoteGit(alias, remoteRoot, nil, 15*time.Second,
				"rev-list", "--left-right", "--count", "HEAD...@{upstream}")
			if cerr == nil && git.DivergedCounts(counts) {
				return git.ResultDiverged, nil
			}
		}
		return "", err
	}
	return strings.TrimSpace(out + "\n" + errOut), nil
}

func (s *Service) RemoteGitPush(alias string, remoteRoot string, force bool) (string, error) {
	args := []string{"push"}
	if force {
		args = append(args, "--force-with-lease")
	}
	out, errOut, err := s.runRemoteGit(alias, remoteRoot, nil, 60*time.Second, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out + "\n" + errOut), nil
}

func (s *Service) RemoteGitCheckout(alias string, remoteRoot string, branch string) error {
	_, _, err := s.runRemoteGit(alias, remoteRoot, nil, 20*time.Second, "checkout", branch)
	return err
}

func (s *Service) RemoteGitCreateBranch(alias string, remoteRoot string, name string, startPoint string) error {
	args := []string{"checkout", "-b", name}
	if strings.TrimSpace(startPoint) != "" {
		args = append(args, startPoint)
	}
	_, _, err := s.runRemoteGit(alias, remoteRoot, nil, 20*time.Second, args...)
	return err
}
