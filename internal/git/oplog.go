package git

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// LastOperation is the most recent history-changing operation Scarp ran in a repository
// (rebase, merge, pull, reset, cherry-pick, revert, drop, squash, ...): where the branch was
// before it and where the operation left it. "Undo Last Operation" moves the branch back.
type LastOperation struct {
	Name    string `json:"name"`
	Branch  string `json:"branch"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Time    int64  `json:"time"`
	CanUndo bool   `json:"canUndo"`
	// Reason explains why it can't be undone any more (e.g. new commits since).
	Reason string `json:"reason"`
}

var (
	lastOpsMu sync.Mutex
	lastOps   = map[string]*LastOperation{} // by repository root
)

// beginOp records the branch position before an operation. Call the returned function with the
// operation's result when it returns. Operations on a detached HEAD are not recorded.
func beginOp(root, name string) func(result string, err error) {
	branch, err := runGitOK(root, "symbolic-ref", "--short", "-q", "HEAD")
	before, err2 := runGitOK(root, "rev-parse", "HEAD")
	if err != nil || err2 != nil || strings.TrimSpace(branch) == "" {
		return func(string, error) {}
	}
	op := &LastOperation{
		Name:   name,
		Branch: strings.TrimSpace(branch),
		Before: strings.TrimSpace(before),
		Time:   time.Now().Unix(),
	}
	return func(result string, err error) {
		after, _ := runGitOK(root, "rev-parse", "HEAD")
		logOperation(root, name, op.Before, strings.TrimSpace(after), result, err)
		if err != nil {
			return
		}
		switch result {
		case ResultConflicts, "CONFLICT", ResultEmpty, ResultPaused:
			// Still in progress: Continue/Skip fill in After, Abort drops it.
			lastOpsMu.Lock()
			lastOps[root] = op
			lastOpsMu.Unlock()
			return
		}
		finishOp(root, op)
	}
}

// finishOp stores op with After = the current HEAD, unless the operation changed nothing.
func finishOp(root string, op *LastOperation) {
	after, err := runGitOK(root, "rev-parse", "HEAD")
	if err != nil {
		return
	}
	op.After = strings.TrimSpace(after)
	lastOpsMu.Lock()
	defer lastOpsMu.Unlock()
	if op.After == op.Before {
		// Nothing moved (already up to date): keep the previous record.
		if cur := lastOps[root]; cur == op {
			delete(lastOps, root)
		}
		return
	}
	lastOps[root] = op
}

// opStepDone is called after Continue/Skip: an operation that was waiting on conflicts is now
// finished.
func opStepDone(root string, result string) {
	if result == ResultConflicts || result == ResultEmpty || result == ResultPaused || result == ResultUnstaged {
		return
	}
	lastOpsMu.Lock()
	op := lastOps[root]
	lastOpsMu.Unlock()
	if op != nil && op.After == "" {
		finishOp(root, op)
	}
}

// opAborted forgets an operation that was aborted half-way: the branch is back where it was.
func opAborted(root string) {
	lastOpsMu.Lock()
	defer lastOpsMu.Unlock()
	if op := lastOps[root]; op != nil && op.After == "" {
		delete(lastOps, root)
	}
}

// GetLastOperation returns the last recorded operation in the repository and whether it can
// still be undone, or nil when there is none.
func (s *Service) GetLastOperation(repoRoot string) (*LastOperation, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	lastOpsMu.Lock()
	rec := lastOps[root]
	lastOpsMu.Unlock()
	if rec == nil {
		return nil, nil
	}
	op := *rec
	op.CanUndo, op.Reason = undoable(root, &op)
	return &op, nil
}

func undoable(root string, op *LastOperation) (bool, string) {
	if op.After == "" {
		return false, fmt.Sprintf("The %s is still in progress: abort it instead", strings.ToLower(op.Name))
	}
	if st := detectRepoState(root); st != "normal" {
		return false, "Another operation is in progress"
	}
	branch, _ := runGitOK(root, "symbolic-ref", "--short", "-q", "HEAD")
	if strings.TrimSpace(branch) != op.Branch {
		return false, fmt.Sprintf("Switch back to '%s' to undo it", op.Branch)
	}
	head, _ := runGitOK(root, "rev-parse", "HEAD")
	if strings.TrimSpace(head) != op.After {
		return false, fmt.Sprintf("'%s' has changed since (new commits?). Use Reflog to go back further", op.Branch)
	}
	return true, ""
}

// UndoLastOperation moves the branch back to where it was before the last recorded operation.
// It uses `git reset --keep`, so uncommitted changes are kept (git refuses if they touch the
// same files). The undo itself becomes the last operation, so it can be undone again.
func (s *Service) UndoLastOperation(repoRoot string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	lastOpsMu.Lock()
	rec := lastOps[root]
	lastOpsMu.Unlock()
	if rec == nil {
		return "", errors.New("there is no operation to undo")
	}
	op := *rec
	if ok, why := undoable(root, &op); !ok {
		return "", errors.New(why)
	}
	if _, err := runGitOK(root, "reset", "--keep", op.Before); err != nil {
		return "", err
	}
	name := "Undo " + op.Name
	if strings.HasPrefix(op.Name, "Undo ") {
		name = strings.TrimPrefix(op.Name, "Undo ")
	}
	undo := &LastOperation{
		Name:   name,
		Branch: op.Branch,
		Before: op.After,
		After:  op.Before,
		Time:   time.Now().Unix(),
	}
	lastOpsMu.Lock()
	lastOps[root] = undo
	lastOpsMu.Unlock()
	return fmt.Sprintf("'%s' is back where it was before the %s", op.Branch, strings.ToLower(op.Name)), nil
}
