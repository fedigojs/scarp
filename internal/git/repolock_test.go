package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// Every UI call runs in its own goroutine, so several git commands that write the index can
// start at once (staging from the tree while a commit runs, a merge while a pull merges). Git
// itself fails all but one with "index.lock: File exists"; Scarp must queue them instead.
func TestConcurrentIndexWritesDoNotCollide(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "base.txt", "base\n", "base")

	const n = 12
	for round := 0; round < 5; round++ {
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("f%d-%d.txt", round, i)
			writeFile(t, repo, name, name)
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, errOut, err := runGit(repo, "", "add", "--", name); err != nil {
					errs <- fmt.Errorf("git add %s: %w: %s", name, err, errOut)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
	}
}

// A slow network command (a fetch stuck on a dead remote) must not hold up local work, and
// read-only commands never wait behind a write.
func TestRepoLockQueuesOnlyWhatConflicts(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "base.txt", "base\n", "base")

	unlockRemote, err := lockRepo(context.Background(), repo, lockRemote)
	if err != nil {
		t.Fatal(err)
	}
	defer unlockRemote()
	writeFile(t, repo, "local.txt", "x\n")
	done := make(chan error, 1)
	go func() {
		_, err := runGitOK(repo, "add", "--", "local.txt")
		if err == nil {
			_, err = runGitOK(repo, "commit", "-q", "-m", "local")
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("commit waited for a running fetch")
	}

	unlockWT, err := lockRepo(context.Background(), repo, lockWorktree)
	if err != nil {
		t.Fatal(err)
	}
	defer unlockWT()
	go func() { _, err := runGitOK(repo, "status", "--porcelain"); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("git status waited behind a write")
	}
}

func TestRepoLockFor(t *testing.T) {
	cases := map[string]repoLockKind{
		"status --porcelain":        lockNone,
		"log --oneline":             lockNone,
		"stash list":                lockNone,
		"stash push -m x":           lockWorktree,
		"-c a=b commit -m x":        lockWorktree,
		"fetch --all":               lockRemote,
		"push origin main":          lockRemote,
		"pull --rebase":             lockRemote | lockWorktree,
		"remote add origin x":       lockNone,
		"remote update":             lockRemote,
		"rebase --continue":         lockWorktree,
		"checkout -b feature":       lockWorktree,
		"rev-parse --show-toplevel": lockNone,
		"cherry-pick --abort":       lockWorktree,
	}
	for args, want := range cases {
		if got := repoLockFor(strings.Fields(args)); got != want {
			t.Errorf("%q: got %v, want %v", args, got, want)
		}
	}
}

// Closing a project cancels its background fetch. Before, a fetch stuck on a remote that never
// answers kept git and ssh running for up to five minutes.
func TestFetchStopsWhenCancelled(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "base.txt", "base\n", "base")
	gitT(t, repo, "remote", "add", "origin", "ssh://git@example.invalid/x.git")
	t.Setenv("GIT_SSH_COMMAND", "sleep 60; true")

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	start := time.Now()
	_, err := NewService().Fetch(ctx, repo)
	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("cancelled fetch took %s", took)
	}
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("want a cancelled error, got %v", err)
	}
}

// A call cancelled while it waits for its turn never runs.
func TestCancelWhileWaitingForRepoLock(t *testing.T) {
	repo := initTestRepo(t)
	unlock, err := lockRepo(context.Background(), repo, lockRemote)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, _, err = runGitCtx(ctx, repo, "", nil, "fetch", "--all")
	if err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("fetch did not give up while waiting: %v", err)
	}
}
