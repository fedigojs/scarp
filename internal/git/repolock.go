package git

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
)

// Scarp runs every UI call in its own goroutine, so two git commands that write to the same
// repository could start at once: a commit while a pull is merging, or a background fetch
// while the user's pull updates the same refs. Git then fails one of them with
// "Unable to create '.git/index.lock': File exists". Commands that write are queued per
// repository instead. Read-only commands (status, log, diff, show...) never wait.
//
// There are two queues per repository so a slow network command does not hold up local work:
//   - worktree: commands that change the index, the working tree or HEAD;
//   - remote: commands that talk to a remote and update remote-tracking refs.
//
// `git pull` uses both. Locks are always taken in the order remote, then worktree.

type repoLockKind int

const (
	lockNone     repoLockKind = 0
	lockWorktree repoLockKind = 1 << iota
	lockRemote
)

var worktreeWriters = map[string]bool{
	"add": true, "rm": true, "mv": true, "restore": true, "reset": true, "commit": true,
	"checkout": true, "switch": true, "merge": true, "rebase": true, "cherry-pick": true,
	"revert": true, "stash": true, "am": true, "apply": true, "clean": true,
	"update-index": true, "read-tree": true, "notes": true,
}

// repoLockFor says which queues a git command must wait in.
func repoLockFor(args []string) repoLockKind {
	switch sub := firstGitSubcommand(args); sub {
	case "pull":
		return lockRemote | lockWorktree
	case "fetch", "push":
		return lockRemote
	case "remote":
		if talksToRemote(args) {
			return lockRemote
		}
		return lockNone
	case "stash":
		// `stash list` / `stash show` only read.
		for i, a := range args {
			if a == "stash" && i+1 < len(args) {
				switch args[i+1] {
				case "list", "show":
					return lockNone
				}
				break
			}
		}
		return lockWorktree
	default:
		if worktreeWriters[sub] {
			return lockWorktree
		}
		return lockNone
	}
}

type repoLocks struct {
	worktree chan struct{}
	remote   chan struct{}
}

var (
	repoLocksMu sync.Mutex
	repoLockMap = map[string]*repoLocks{}
)

func locksFor(repoRoot string) *repoLocks {
	key := filepath.Clean(strings.TrimSpace(repoRoot))
	repoLocksMu.Lock()
	defer repoLocksMu.Unlock()
	l := repoLockMap[key]
	if l == nil {
		l = &repoLocks{worktree: make(chan struct{}, 1), remote: make(chan struct{}, 1)}
		repoLockMap[key] = l
	}
	return l
}

// lockRepo waits until the command may run and returns the function that lets the next one
// go. Waiting ends early with ctx.Err() (the call was cancelled or timed out).
func lockRepo(ctx context.Context, repoRoot string, kind repoLockKind) (func(), error) {
	if kind == lockNone {
		return func() {}, nil
	}
	l := locksFor(repoRoot)
	var held []chan struct{}
	release := func() {
		for i := len(held) - 1; i >= 0; i-- {
			<-held[i]
		}
	}
	for _, q := range []struct {
		need bool
		ch   chan struct{}
	}{
		{kind&lockRemote != 0, l.remote},
		{kind&lockWorktree != 0, l.worktree},
	} {
		if !q.need {
			continue
		}
		select {
		case q.ch <- struct{}{}:
			held = append(held, q.ch)
		case <-ctx.Done():
			release()
			return nil, ctx.Err()
		}
	}
	return release, nil
}
