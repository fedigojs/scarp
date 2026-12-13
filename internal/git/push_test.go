package git

import (
	"strings"
	"testing"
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

func TestPushRejectedAfterOwnRebaseOffersForce(t *testing.T) {
	repo, _, bare := pushedPair(t)
	svc := NewService()
	// Rewrite the already pushed commit (amend), as after a rebase or squash.
	writeFile(t, repo, "mine.txt", "v2\n")
	gitT(t, repo, "commit", "-q", "-a", "--amend", "-m", "mine (reworded)")

	r, err := svc.ExplainPushRejection(repo, "main", "origin", "main", pushErr(t, svc, repo, false))
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != PushRewritten || r.Incoming != 1 || r.Outgoing != 1 {
		t.Fatalf("want rewritten 1/1, got %+v", r)
	}

	// Force with lease goes through and the remote now has the rewritten commit.
	if _, err := svc.PushBranch(repo, "main", "origin", "main", true, ""); err != nil {
		t.Fatalf("force with lease: %v", err)
	}
	if got := gitT(t, bare, "log", "-1", "--format=%s", "main"); got != "mine (reworded)" {
		t.Fatalf("remote tip %q", got)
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

func TestForcePushWithStaleLeaseIsRefused(t *testing.T) {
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
	if r.Kind != PushStaleLease {
		t.Fatalf("want stale-lease, got %+v (message %q)", r, msg)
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
		"fatal: unable to access 'https://example.com/r.git/': Could not resolve host: example.com":    PushOther,
	} {
		if got := classifyPushMessage(msg); got != want {
			t.Errorf("%q: got %s, want %s", msg, got, want)
		}
	}
}
