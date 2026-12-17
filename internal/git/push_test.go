package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scarp/internal/trust"
)

// A rejected push must lead to the right next step: update when someone else pushed, force
// with lease only when the remote holds nothing but old versions of your own commits. A wrong
// answer here makes the user overwrite a teammate's work.

// pushedPair returns a clone that pushed "base" + "mine" to a bare remote, and a second clone
// of the same remote ("teammate").
func pushedPair(t *testing.T) (repo, teammate, bare string) {
	t.Helper()
	isolateGitConfig(t)
	bare = t.TempDir()
	gitT(t, bare, "init", "-q", "--bare", "-b", "main")
	repo = initTestRepo(t)
	gitT(t, repo, "remote", "add", "origin", bare)
	commitFile(t, repo, "a.txt", "base\n", "base")
	commitFile(t, repo, "mine.txt", "v1\n", "mine")
	gitT(t, repo, "push", "-q", "-u", "origin", "main")
	teammate = initTestRepo(t)
	gitT(t, teammate, "remote", "add", "origin", bare)
	gitT(t, teammate, "pull", "-q", "origin", "main")
	return repo, teammate, bare
}

func pushErr(t *testing.T, svc *Service, repo string, force bool) string {
	t.Helper()
	_, err := svc.PushBranch(repo, "main", "origin", "main", force, "")
	if err == nil {
		t.Fatal("push should have been rejected")
	}
	return err.Error()
}

func TestPushRejectedBecauseTeammatePushed(t *testing.T) {
	repo, teammate, _ := pushedPair(t)
	svc := NewService()
	commitFile(t, teammate, "theirs.txt", "t\n", "teammate work")
	gitT(t, teammate, "push", "-q", "origin", "main")
	commitFile(t, repo, "local.txt", "l\n", "local work")

	r, err := svc.ExplainPushRejection(repo, "main", "origin", "main", pushErr(t, svc, repo, false))
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != PushBehind || r.Incoming != 1 || r.Outgoing != 1 || !r.Shared {
		t.Fatalf("want behind 1/1 on a shared branch, got %+v", r)
	}
	if len(r.RemoteCommits) != 1 || r.RemoteCommits[0].Subject != "teammate work" {
		t.Fatalf("the teammate's commit must be listed: %+v", r.RemoteCommits)
	}

	// The explanation fetched the teammate's commit. A force push now must still be refused:
	// the commit was fetched but never integrated, so forcing would delete it.
	msg := pushErr(t, svc, repo, true)
	if !strings.Contains(msg, "rejected") {
		t.Fatalf("force with lease should be refused, got %q", msg)
	}
	if got := gitT(t, teammate, "ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(got, gitT(t, teammate, "rev-parse", "HEAD")) {
		t.Fatal("the teammate's commit was overwritten on the remote")
	}
}

// Igor's case: after a rebase the push is rejected, Scarp fetches the remote branch to explain
// why, and the force push must then go through. Before the fix the force push used
// --force-if-includes, which refuses whenever the remote-tracking branch was fetched after the
// local branch last changed, so there was no way to push at all. The clock is moved between
// the steps because git compares reflog times in whole seconds (in one second the bug hides).
func TestForcePushAfterOwnRebaseWorksAfterExplanationFetch(t *testing.T) {
	repo, _, bare := pushedPair(t)
	svc := NewService()
	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T10:00:00Z")
	// Rewrite the already pushed commit (amend), as after a rebase or squash.
	writeFile(t, repo, "mine.txt", "v2\n")
	gitT(t, repo, "commit", "-q", "-a", "--amend", "-m", "mine (reworded)")
	msg := pushErr(t, svc, repo, false)

	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T10:05:00Z")
	r, err := svc.ExplainPushRejection(repo, "main", "origin", "main", msg)
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != PushRewritten || r.Incoming != 1 || r.Outgoing != 1 {
		t.Fatalf("want rewritten 1/1, got %+v", r)
	}
	if len(r.RemoteCommits) != 1 || r.RemoteCommits[0].Subject != "mine" || r.RemoteSHA != r.RemoteCommits[0].Hash {
		t.Fatalf("the replaced remote commit must be listed: %+v", r.RemoteCommits)
	}

	t.Setenv("GIT_COMMITTER_DATE", "2026-01-01T10:06:00Z")
	if _, err := svc.ForcePushWithLease(repo, "main", "origin", "main", r.RemoteSHA, ""); err != nil {
		t.Fatalf("force push after the explanation: %v", err)
	}
	if got := gitT(t, bare, "log", "-1", "--format=%s", "main"); got != "mine (reworded)" {
		t.Fatalf("remote tip %q", got)
	}
}

// The lease is pinned to the commit the user saw: if someone pushes after that, the force push
// is refused and their commit stays.
func TestForcePushWithLeaseRefusesWhenRemoteMovedSinceExplanation(t *testing.T) {
	repo, teammate, _ := pushedPair(t)
	svc := NewService()
	gitT(t, repo, "commit", "-q", "--amend", "-m", "mine (reworded)")
	r, err := svc.ExplainPushRejection(repo, "main", "origin", "main", pushErr(t, svc, repo, false))
	if err != nil || r.RemoteSHA == "" {
		t.Fatalf("%+v %v", r, err)
	}
	commitFile(t, teammate, "theirs.txt", "t\n", "teammate work")
	gitT(t, teammate, "push", "-q", "origin", "main")

	if _, err := svc.ForcePushWithLease(repo, "main", "origin", "main", r.RemoteSHA, ""); err == nil {
		t.Fatal("force push must be refused: the remote moved after the user looked")
	}
	if got := gitT(t, teammate, "ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(got, gitT(t, teammate, "rev-parse", "HEAD")) {
		t.Fatal("the teammate's commit was overwritten on the remote")
	}
	if _, err := svc.ForcePushWithLease(repo, "main", "origin", "main", "", ""); err == nil {
		t.Fatal("a force push without the expected remote commit must be refused")
	}
}

// Own rewrite plus a teammate's commit on top of the old version: not "rewritten", because
// forcing would delete the teammate's commit.
func TestPushRewrittenButTeammateAddedIsBehind(t *testing.T) {
	repo, teammate, _ := pushedPair(t)
	svc := NewService()
	commitFile(t, teammate, "theirs.txt", "t\n", "teammate work")
	gitT(t, teammate, "push", "-q", "origin", "main")
	gitT(t, repo, "commit", "-q", "--amend", "-m", "mine (reworded)")

	r, err := svc.ExplainPushRejection(repo, "main", "origin", "main", pushErr(t, svc, repo, false))
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != PushBehind {
		t.Fatalf("want behind, got %+v", r)
	}
}

func TestForcePushWithStaleLeaseIsExplained(t *testing.T) {
	repo, teammate, _ := pushedPair(t)
	svc := NewService()
	gitT(t, repo, "commit", "-q", "--amend", "-m", "mine (reworded)")
	// The teammate pushes after our last fetch: our lease is stale.
	commitFile(t, teammate, "theirs.txt", "t\n", "teammate work")
	gitT(t, teammate, "push", "-q", "origin", "main")

	msg := pushErr(t, svc, repo, true)
	r, err := svc.ExplainPushRejection(repo, "main", "origin", "main", msg)
	if err != nil {
		t.Fatal(err)
	}
	// Someone pushed after our last look: treat it like "behind" and show their commit.
	if r.Kind != PushBehind || len(r.RemoteCommits) == 0 || r.RemoteCommits[0].Subject != "teammate work" {
		t.Fatalf("want behind with the teammate's commit, got %+v (message %q)", r, msg)
	}
}

func TestClassifyServerRejections(t *testing.T) {
	for msg, want := range map[string]string{
		"remote: error: GH006: Protected branch update failed for refs/heads/main.":                    PushProtected,
		"remote: GitLab: You are not allowed to push code to protected branches on this project.":      PushProtected,
		"remote: error: GH001: Large files detected. You may want to try Git Large File Storage":       PushTooLarge,
		"remote: error: File big.bin is 120.00 MB; this exceeds GitHub's file size limit of 100.00 MB": PushTooLarge,
		"! [remote rejected] main -> main (pre-receive hook declined)":                                 PushHookDeclined,
		"! [rejected]        main -> main (fetch first)\nerror: failed to push some refs":              PushBehind,
		"fatal: unable to access 'https://example.com/r.git/': Could not resolve host: example.com":    PushNetwork,
		"fatal: unable to access 'https://github.com/o/r.git/': The requested URL returned error: 403": PushOther,
		// Igor's log (1.12.4): the upload broke mid-push; lefthook's output follows git's.
		"Delta compression using up to 12 threads\nTotal 27 (delta 21)\nerror: RPC failed; curl 16 Error in the HTTP2 framing layer\nsend-pack: unexpected disconnect while reading sideband packet\nfatal: the remote end hung up unexpectedly\nEverything up-to-date\n› lefthook v2.3.2 · pre-push": PushNetwork,
	} {
		if got := classifyPushMessage(msg); got != want {
			t.Errorf("%q: got %s, want %s", msg, got, want)
		}
	}
}

// A push that never reached the server must not be reported as "rejected" by it.
func TestPushFailuresThatAreNotRejections(t *testing.T) {
	svc := NewService()

	t.Run("server unreachable", func(t *testing.T) {
		repo, _, _ := pushedPair(t)
		commitFile(t, repo, "local.txt", "l\n", "local work")
		gitT(t, repo, "remote", "set-url", "origin", "http://127.0.0.1:1/r.git")
		msg := pushErr(t, svc, repo, false)
		r, err := svc.ExplainPushRejection(repo, "main", "origin", "main", msg)
		if err != nil {
			t.Fatal(err)
		}
		if r.Kind != PushNetwork {
			t.Fatalf("want network, got %s for %q", r.Kind, msg)
		}
	})

	t.Run("local pre-push hook failed", func(t *testing.T) {
		repo, _, bare := pushedPair(t)
		// Hooks only run in trusted projects (Igor's own repository is one).
		if err := trust.UseInMemoryForTests(t).SetTrusted(repo, true); err != nil {
			t.Fatal(err)
		}
		commitFile(t, repo, "local.txt", "l\n", "local work")
		hook := filepath.Join(repo, ".git", "hooks", "pre-push")
		if err := os.WriteFile(hook, []byte("#!/bin/sh\necho 'vitest: 1 test failed'\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		msg := pushErr(t, svc, repo, false)
		if !strings.Contains(msg, "1 test failed") {
			t.Fatalf("the hook's output must reach the user: %q", msg)
		}
		r, err := svc.ExplainPushRejection(repo, "main", "origin", "main", msg)
		if err != nil {
			t.Fatal(err)
		}
		if r.Kind != PushLocalHook {
			t.Fatalf("want local-hook, got %s for %q", r.Kind, msg)
		}
		if got := gitT(t, repo, "ls-remote", bare, "refs/heads/main"); strings.HasPrefix(got, gitT(t, repo, "rev-parse", "HEAD")) {
			t.Fatal("the hook should have stopped the push")
		}
	})
}
