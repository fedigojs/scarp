package git

import (
	"errors"
	"strconv"
	"strings"
)

// Kinds of push rejection, so the UI can offer the action that fits.
const (
	// PushBehind: the remote branch has commits you don't have (someone else pushed).
	// Update your branch, then push.
	PushBehind = "behind"
	// PushRewritten: you rewrote commits that were already pushed (rebase, amend, squash),
	// and every remote commit you don't have is an older version of your own work. A force
	// push with lease replaces the remote branch.
	PushRewritten = "rewritten"
	// PushStaleLease: a force push with lease was refused because the remote branch moved
	// since your last fetch. Fetch and look before forcing again.
	PushStaleLease = "stale-lease"
	// PushProtected: the server forbids pushing to this branch (protected branch rules).
	PushProtected = "protected"
	// PushTooLarge: the server refused a file over its size limit.
	PushTooLarge = "too-large"
	// PushHookDeclined: a server-side hook refused the push.
	PushHookDeclined = "hook-declined"
	// PushOther: anything else; the UI shows git's own message.
	PushOther = "other"
)

// PushRejection explains why a push failed and what can be done about it.
type PushRejection struct {
	Kind         string `json:"kind"`
	Branch       string `json:"branch"`
	Remote       string `json:"remote"`
	TargetBranch string `json:"targetBranch"`
	// Incoming: commits on the remote branch that the local branch does not have.
	Incoming int `json:"incoming"`
	// Outgoing: local commits the remote branch does not have.
	Outgoing int `json:"outgoing"`
	// Shared: the target is a branch others usually build on (main, master, develop, ...).
	Shared bool `json:"shared"`
	// Message: git's (or the server's) own explanation.
	Message string `json:"message"`
}

// classifyPushMessage reads git's push error. It only recognizes what the message alone
// proves; "behind" vs "rewritten" needs the repository (see ExplainPushRejection).
func classifyPushMessage(msg string) string {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "stale info"):
		return PushStaleLease
	case strings.Contains(m, "protected branch"), strings.Contains(m, "gh006"),
		strings.Contains(m, "not allowed to push"), strings.Contains(m, "not allowed to force push"):
		return PushProtected
	case strings.Contains(m, "gh001"), strings.Contains(m, "large files detected"),
		strings.Contains(m, "exceeds") && strings.Contains(m, "file size limit"):
		return PushTooLarge
	case strings.Contains(m, "pre-receive hook declined"), strings.Contains(m, "hook declined"):
		return PushHookDeclined
	case strings.Contains(m, "non-fast-forward"), strings.Contains(m, "fetch first"),
		strings.Contains(m, "tip of your current branch is behind"):
		return PushBehind
	}
	return PushOther
}

// sharedBranchNames are branches a force push would hurt other people on.
var sharedBranchNames = map[string]bool{
	"main": true, "master": true, "develop": true, "dev": true, "trunk": true,
	"release": true, "production": true, "staging": true,
}

// ExplainPushRejection turns a failed push of branch to remote/targetBranch into a
// PushRejection. For non-fast-forward rejections it fetches the remote branch and tells apart
// "someone else pushed" (update first) from "you rewrote pushed commits" (every remote-only
// commit was once on your local branch, according to its reflog; force with lease is safe).
func (s *Service) ExplainPushRejection(repoRoot, branch, remote, targetBranch, message string) (*PushRejection, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	if strings.TrimSpace(remote) == "" {
		remote = "origin"
	}
	if strings.TrimSpace(branch) == "" {
		out, err := runGitOK(root, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			return nil, err
		}
		branch = strings.TrimSpace(out)
	}
	if strings.TrimSpace(targetBranch) == "" {
		targetBranch = branch
	}
	if err := rejectOptionLikeArgs(branch, remote, targetBranch); err != nil {
		return nil, err
	}
	r := &PushRejection{
		Kind:         classifyPushMessage(message),
		Branch:       branch,
		Remote:       remote,
		TargetBranch: targetBranch,
		Shared:       sharedBranchNames[strings.ToLower(targetBranch)],
		Message:      strings.TrimSpace(message),
	}
	if r.Kind != PushBehind {
		return r, nil
	}

	// Bring the remote branch in, so we can compare with what is really there now.
	remoteRef := "refs/remotes/" + remote + "/" + targetBranch
	if _, err := runGitOK(root, "fetch", "--quiet", remote, "+refs/heads/"+targetBranch+":"+remoteRef); err != nil {
		return r, nil // keep "behind": updating is still the right first step
	}
	local := "refs/heads/" + branch
	counts, err := runGitOK(root, "rev-list", "--left-right", "--count", local+"..."+remoteRef)
	if err == nil {
		if f := strings.Fields(counts); len(f) == 2 {
			r.Outgoing, _ = strconv.Atoi(f[0])
			r.Incoming, _ = strconv.Atoi(f[1])
		}
	}
	if r.Incoming > 0 && remoteCommitsWereOurs(root, branch, local, remoteRef) {
		r.Kind = PushRewritten
	}
	return r, nil
}

// remoteCommitsWereOurs reports whether every commit on remoteRef that local lacks was once the
// tip (or an ancestor of a tip) of the local branch, i.e. the remote only has old versions of
// commits we rewrote ourselves.
func remoteCommitsWereOurs(root, branch, local, remoteRef string) bool {
	out, err := runGitOK(root, "reflog", "show", "--format=%H", "refs/heads/"+branch)
	if err != nil {
		return false
	}
	tips := strings.Fields(out)
	if len(tips) == 0 {
		return false
	}
	// rev-list <remote-only commits> --not <all former local tips>: empty means each remote-only
	// commit is reachable from something the local branch used to point at.
	args := append([]string{"rev-list", "--count", remoteRef, "--not", local}, tips...)
	cnt, err := runGitOK(root, args...)
	if err != nil {
		return false
	}
	return strings.TrimSpace(cnt) == "0"
}

// pushForceArgs are the only force options Scarp uses: --force-with-lease refuses to overwrite
// remote commits you have not fetched, --force-if-includes also refuses when the remote tip was
// fetched but never integrated locally (e.g. a background fetch). A plain --force is never used.
func pushForceArgs() []string {
	return []string{"--force-with-lease", "--force-if-includes"}
}
