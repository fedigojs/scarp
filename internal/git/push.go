package git

import (
	"errors"
	"fmt"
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
	// PushNetwork: the server could not be reached or the connection broke mid-push. Nothing
	// was refused: try again when the network is back.
	PushNetwork = "network"
	// PushLocalHook: a pre-push hook in this repository failed, so git never contacted the
	// server. The hook's own output says what to fix.
	PushLocalHook = "local-hook"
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
	// RemoteSHA: the remote branch tip that was examined. A force push pins its lease to it,
	// so it only replaces exactly what the user was shown.
	RemoteSHA string `json:"remoteSha"`
	// RemoteCommits: the commits only the remote has (newest first, at most 20): what a force
	// push would remove from the remote branch.
	RemoteCommits []CommitEntry `json:"remoteCommits"`
}

// classifyPushMessage reads git's push error. It only recognizes what the message alone
// proves; "behind" vs "rewritten" needs the repository (see ExplainPushRejection).
func classifyPushMessage(msg string) string {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "stale info"):
		return PushStaleLease
	case strings.Contains(m, "remote ref updated since checkout"):
		// --force-if-includes: the remote-tracking ref moved (e.g. a fetch) after the local
		// branch last changed. Look at the remote again, like a non-fast-forward.
		return PushBehind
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
	case isNetworkFailure(m):
		return PushNetwork
	case strings.Contains(m, "failed to push some refs") && !strings.Contains(m, "[rejected]") &&
		!strings.Contains(m, "[remote rejected]"):
		// git refused before any ref was sent: no "[rejected]" line from the server means the
		// local pre-push hook stopped it.
		return PushLocalHook
	}
	return PushOther
}

// networkFailureMarkers are git/curl/ssh messages for a server that was not reached or a
// connection that broke. msg must be lower-case.
var networkFailureMarkers = []string{
	"unable to access",
	"could not resolve host",
	"couldn't resolve host",
	"failed to connect",
	"couldn't connect to server",
	"connection timed out",
	"operation timed out",
	"connection refused",
	"connection reset",
	"rpc failed",
	"the remote end hung up unexpectedly",
	"unexpected disconnect",
	"early eof",
	"network is unreachable",
}

func isNetworkFailure(lowerMsg string) bool {
	// The server answered (HTTP status, refused credentials): not a network problem.
	if strings.Contains(lowerMsg, "returned error:") || strings.Contains(lowerMsg, "authentication failed") ||
		strings.Contains(lowerMsg, "permission denied") {
		return false
	}
	for _, mk := range networkFailureMarkers {
		if strings.Contains(lowerMsg, mk) {
			return true
		}
	}
	return false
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
	if r.Kind != PushBehind && r.Kind != PushStaleLease {
		return r, nil
	}
	r.RemoteCommits = []CommitEntry{}

	// Bring the remote branch in, so we can compare with what is really there now.
	remoteRef := "refs/remotes/" + remote + "/" + targetBranch
	if _, err := runGitOK(root, "fetch", "--quiet", remote, "+refs/heads/"+targetBranch+":"+remoteRef); err != nil {
		return r, nil // keep "behind": updating is still the right first step
	}
	if sha, err := runGitOK(root, "rev-parse", "--verify", remoteRef); err == nil {
		r.RemoteSHA = strings.TrimSpace(sha)
	}
	local := "refs/heads/" + branch
	r.RemoteCommits = parseSimpleCommitLog(root, local+".."+remoteRef, 20)
	counts, err := runGitOK(root, "rev-list", "--left-right", "--count", local+"..."+remoteRef)
	if err == nil {
		if f := strings.Fields(counts); len(f) == 2 {
			r.Outgoing, _ = strconv.Atoi(f[0])
			r.Incoming, _ = strconv.Atoi(f[1])
		}
	}
	switch {
	case r.Incoming > 0 && remoteCommitsWereOurs(root, branch, local, remoteRef):
		r.Kind = PushRewritten
	case r.Incoming > 0:
		// A stale lease means someone pushed after our last look: same advice as "behind".
		r.Kind = PushBehind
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

// ForcePushWithLease replaces remote/targetBranch with the local branch, but only if the remote
// tip is still expectedSHA, the tip the user was shown (ExplainPushRejection.RemoteSHA) together
// with the commits that get replaced. Pinning the lease to that exact commit keeps it safe
// without --force-if-includes, which refuses after any fetch of the branch (including the one
// that looked at the remote) until the local branch changes again. A plain --force is never used.
func (s *Service) ForcePushWithLease(repoRoot, branch, remote, targetBranch, expectedSHA, pushTags string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if strings.TrimSpace(remote) == "" {
		remote = "origin"
	}
	if strings.TrimSpace(targetBranch) == "" {
		targetBranch = branch
	}
	if err := rejectOptionLikeArgs(branch, remote, targetBranch); err != nil {
		return "", err
	}
	expectedSHA = strings.TrimSpace(expectedSHA)
	if len(expectedSHA) < 40 || !isHexString(expectedSHA) {
		return "", errors.New("force push needs the exact remote commit it replaces")
	}
	args := []string{
		"push", "-u",
		fmt.Sprintf("--force-with-lease=refs/heads/%s:%s", targetBranch, expectedSHA),
	}
	switch pushTags {
	case "all":
		args = append(args, "--tags")
	case "current":
		args = append(args, "--follow-tags")
	}
	args = append(args, remote, fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, targetBranch))
	out, errOut, err := runGit(root, "", args...)
	if err != nil {
		return "", errors.New(strings.TrimSpace(errOut + "\n" + out))
	}
	combined := strings.TrimSpace(out + "\n" + errOut)
	if combined == "" {
		combined = fmt.Sprintf("Force-pushed %s to %s/%s", branch, remote, targetBranch)
	}
	return combined, nil
}

// pushForceArgs are the only force options Scarp uses: --force-with-lease refuses to overwrite
// remote commits you have not fetched, --force-if-includes also refuses when the remote tip was
// fetched but never integrated locally (e.g. a background fetch). A plain --force is never used.
func pushForceArgs() []string {
	return []string{"--force-with-lease", "--force-if-includes"}
}
