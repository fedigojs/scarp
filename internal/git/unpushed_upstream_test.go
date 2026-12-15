package git

import "testing"

// A commit that already sits on another remote branch (pushed under a fix branch)
// still has to go out with the current branch's push, so the Git Log must mark it
// unpushed, the same way the ahead count against the upstream counts it.
func TestUnpushedCountsAgainstTheUpstreamNotAnyRemote(t *testing.T) {
	bare := t.TempDir()
	gitT(t, bare, "init", "-q", "--bare", "-b", "main")

	repo := initTestRepo(t)
	gitT(t, repo, "remote", "add", "origin", bare)
	commitFile(t, repo, "app.txt", "v1\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "dev")
	gitT(t, repo, "push", "-q", "-u", "origin", "dev")

	onFix := commitFile(t, repo, "app.txt", "v2\n", "pushed on a fix branch")
	gitT(t, repo, "push", "-q", "origin", "HEAD:refs/heads/fix/audit")
	onlyLocal := commitFile(t, repo, "app.txt", "v3\n", "local only")

	svc := NewService()
	branches, err := svc.GetBranches(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range branches {
		if !b.IsRemote && b.Name == "dev" && b.Ahead != 2 {
			t.Fatalf("dev should be 2 ahead of origin/dev, got %d", b.Ahead)
		}
	}

	entries, err := svc.GetLog(repo, "ALL", "", false, false, "", "", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	unpushed := map[string]bool{}
	for _, e := range entries {
		unpushed[e.Hash] = e.Unpushed
	}
	if !unpushed[onlyLocal] {
		t.Fatalf("local-only commit must be unpushed")
	}
	if !unpushed[onFix] {
		t.Fatalf("commit on origin/fix/audit but not on origin/dev must be unpushed for dev")
	}
}
