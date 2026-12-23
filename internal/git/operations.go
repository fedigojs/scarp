package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Results of operations that can stop half-way (rebase, merge, pull, cherry-pick, revert).
// The UI switches on these exact strings.
const (
	// ResultConflicts: the operation stopped on conflicts and is still in progress.
	ResultConflicts = "conflicts"
	// ResultEmpty: after the conflicts were resolved the current commit has no changes left
	// (the target already contains them). The operation is still in progress: skip the commit
	// or abort.
	ResultEmpty = "empty"
	// ResultAutostashConflicts: the operation itself finished, but putting the user's
	// uncommitted changes back (autostash) conflicted. The files now hold conflict markers and
	// git keeps a copy of the changes in the stash list.
	ResultAutostashConflicts = "autostash-conflicts"
	// ResultPaused: git stopped without conflicts and the operation is still in progress
	// (e.g. a rebase "edit"/"break" step). Continue when ready.
	ResultPaused = "paused"
	// ResultUnstaged: nothing was run, because git refuses to continue a rebase while tracked
	// files have unstaged changes. GetContinueBlockers names them.
	ResultUnstaged = "unstaged"
	// ResultUpToDate: a merge found nothing to merge (the branch already contains it): nothing
	// changed.
	ResultUpToDate = "up-to-date"
	// ResultAlreadyApplied: every commit to cherry-pick is already on the branch: nothing
	// changed.
	ResultAlreadyApplied = "already-applied"
	// ResultDiverged: a fast-forward-only update was refused because the branch and its
	// upstream both have commits the other lacks. Nothing changed; merge or rebase instead.
	ResultDiverged = "diverged"
)

// Update (pull) strategies.
const (
	StrategyRebase = "rebase"
	StrategyMerge  = "merge"
	// StrategyFFOnly only moves the branch forward to its upstream and refuses when the user
	// has commits of their own, so it never creates a merge commit or rewrites anything.
	StrategyFFOnly = "ff-only"
)

// PullArgs builds `git pull` arguments for the chosen update strategy. The strategy is always
// spelled out, so the user's pull.rebase / pull.ff settings cannot silently turn a merge into a
// rebase (or the other way round), and diverged branches never fail with "Need to specify how
// to reconcile divergent branches".
func PullArgs(strategy string, autoStash bool) []string {
	args := []string{"pull"}
	switch strategy {
	case StrategyMerge:
		// --ff: fast-forward when possible, otherwise create a merge commit (overrides pull.ff=only).
		args = append(args, "--no-rebase", "--ff")
	case StrategyFFOnly:
		// --no-rebase so pull.rebase=true cannot turn it into a rebase.
		args = append(args, "--no-rebase", "--ff-only")
	default:
		args = append(args, "--rebase")
	}
	if autoStash {
		args = append(args, "--autostash")
	}
	return args
}

// hasAutostashConflict reports git's message for a failed autostash re-apply. Git still exits
// with 0 in that case, so the exit code alone reports success. The wording differs between
// commands and git versions (and is wrapped over lines), so whitespace is normalized and
// several phrasings are accepted; autostashGuard also checks the repository state.
func hasAutostashConflict(output string) bool {
	o := strings.ToLower(strings.Join(strings.Fields(output), " "))
	return strings.Contains(o, "applying autostash resulted in conflicts") ||
		strings.Contains(o, "applying them resulted in conflicts") ||
		(strings.Contains(o, "autostash") && strings.Contains(o, "resulted in conflicts"))
}

// stashTop is the current refs/stash commit, "" when the stash list is empty.
func stashTop(root string) string {
	out, _, err := runGit(root, "", "rev-parse", "-q", "--verify", "refs/stash")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// autostashGuard is taken before an operation that may autostash. The returned check tells,
// after the operation reported success, whether putting the uncommitted changes back failed:
// git's message, a new "autostash" entry left in the stash list, or conflicted files while no
// operation is in progress. Checking the state, not only the text, keeps this working when a
// git version words the message differently.
func autostashGuard(root string) func(output string) bool {
	before := stashTop(root)
	return func(output string) bool {
		if hasAutostashConflict(output) {
			return true
		}
		if after := stashTop(root); after != "" && after != before {
			subj, _, err := runGit(root, "", "log", "-1", "--format=%s", "refs/stash")
			if err == nil && strings.Contains(strings.ToLower(subj), "autostash") {
				return true
			}
		}
		return detectRepoState(root) == "normal" && hasUnmergedFiles(root)
	}
}

// hasUnmergedFiles reports whether the index still holds conflicted (unmerged) paths.
func hasUnmergedFiles(root string) bool {
	out, _, err := runGit(root, "", "ls-files", "--unmerged")
	return err == nil && strings.TrimSpace(out) != ""
}

// isEmptyCommitStop reports git's messages for "the commit being applied has no changes left".
func isEmptyCommitStop(output string) bool {
	for _, m := range []string{
		"is now empty",
		"nothing to commit",
		"No changes - did you forget to use 'git add'?",
	} {
		if strings.Contains(output, m) {
			return true
		}
	}
	return false
}

// sequencerCommand maps a repository state to the git command that drives it.
func sequencerCommand(state string) string {
	switch state {
	case "rebasing":
		return "rebase"
	case "cherry-picking":
		return "cherry-pick"
	case "reverting":
		return "revert"
	}
	return ""
}

// amInProgress reports whether the "rebasing" state is really `git am` applying patches: both
// keep their state in .git/rebase-apply, and only am writes the "applying" marker there. Its
// steps must be driven with `git am`, since `git rebase --abort` refuses ("It looks like
// 'git am' is in progress").
func amInProgress(root string) bool {
	out, _, err := runGit(root, "", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(strings.TrimSpace(out), "rebase-apply", "applying"))
	return err == nil
}

// stepCommand is sequencerCommand for this repository: `git am` when patches are being applied.
func stepCommand(root, state string) string {
	if state == "rebasing" && amInProgress(root) {
		return "am"
	}
	return sequencerCommand(state)
}

// stoppedResult classifies a failed --continue / --skip. While conflicts remain it reports
// ResultConflicts; if the commit became empty, ResultEmpty; anything else (a failing hook,
// untracked files in the way, ...) is returned as git's own message instead of being passed
// off as conflicts.
func stoppedResult(root string, output string) (string, error) {
	if hasUnmergedFiles(root) {
		return ResultConflicts, nil
	}
	if isEmptyCommitStop(output) {
		return ResultEmpty, nil
	}
	msg := strings.TrimSpace(output)
	if msg == "" {
		msg = "git stopped without a message"
	}
	return "", errors.New(msg)
}

// ContinueOperation finishes the current step of whatever is in progress (rebase, merge,
// cherry-pick, revert) after the conflicts were resolved, keeping the original commit message.
// Returns "ok", ResultConflicts (the next step conflicts, or conflicts remain), ResultEmpty,
// ResultUnstaged or ResultAutostashConflicts.
func (s *Service) ContinueOperation(repoRoot string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	defer func() {
		if err == nil {
			opStepDone(root, res)
		}
	}()
	state := detectRepoState(root)
	if state == "normal" {
		return "", errors.New("no rebase, merge, cherry-pick or revert is in progress")
	}
	if hasUnmergedFiles(root) {
		return ResultConflicts, nil
	}
	args := []string{"commit", "--no-edit"}
	if cmd := stepCommand(root, state); cmd != "" {
		args = []string{cmd, "--continue"}
		// Checked before running git, not guessed from its failure: a commit hook that fails
		// may leave changed files behind too, and then its own message must be shown.
		if cmd == "rebase" {
			if files, err := unstagedFiles(root); err == nil && len(files) > 0 {
				return ResultUnstaged, nil
			}
		}
	}
	autostashFailed := autostashGuard(root)
	// Never open an editor: keep the message git prepared, or the one typed for Reword /
	// Squash when this is a rebase Scarp started (rebase_messages.go).
	defer cleanupRebaseMessages(root)
	out, errOut, err := runGitEnv(root, "", []string{"GIT_EDITOR=" + rebaseEditor(root)}, args...)
	combined := out + "\n" + errOut
	if err != nil {
		if detectRepoState(root) != "normal" {
			return stoppedResult(root, combined)
		}
		return "", errors.New(strings.TrimSpace(combined))
	}
	if autostashFailed(combined) {
		return ResultAutostashConflicts, nil
	}
	if detectRepoState(root) != "normal" {
		if hasUnmergedFiles(root) {
			return ResultConflicts, nil
		}
		return ResultPaused, nil
	}
	return "ok", nil
}

// SkipOperation drops the commit currently being applied by a rebase, cherry-pick or revert and
// goes on with the next one. A merge cannot be skipped, only aborted.
func (s *Service) SkipOperation(repoRoot string) (res string, err error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	defer func() {
		if err == nil {
			opStepDone(root, res)
		}
	}()
	state := detectRepoState(root)
	cmd := stepCommand(root, state)
	if cmd == "" {
		return "", fmt.Errorf("nothing to skip (state: %s)", state)
	}
	autostashFailed := autostashGuard(root)
	defer cleanupRebaseMessages(root)
	out, errOut, err := runGitEnv(root, "", []string{"GIT_EDITOR=" + rebaseEditor(root)}, cmd, "--skip")
	combined := out + "\n" + errOut
	if err != nil {
		if detectRepoState(root) != "normal" {
			return stoppedResult(root, combined)
		}
		return "", errors.New(strings.TrimSpace(combined))
	}
	if autostashFailed(combined) {
		return ResultAutostashConflicts, nil
	}
	if detectRepoState(root) != "normal" {
		if hasUnmergedFiles(root) {
			return ResultConflicts, nil
		}
		return ResultPaused, nil
	}
	return "ok", nil
}
