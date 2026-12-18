package git

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"
)

// referenceIncomingSet is getIncomingCommitSet as it was: a rev-list for every branch with
// an upstream. The faster one, which skips branches not behind, must give the same set.
func referenceIncomingSet(t *testing.T, root string) map[string]bool {
	t.Helper()
	res := map[string]bool{}
	if out, _, err := runGit(root, "", "rev-list", "HEAD..@{u}"); err == nil {
		addHashes(res, out)
	}
	refs := gitT(t, root, "for-each-ref", "--format=%(refname:short)\t%(upstream:short)", "refs/heads")
	for _, line := range strings.Split(refs, "\n") {
		cols := strings.Split(strings.TrimSpace(line), "\t")
		if len(cols) < 2 || cols[0] == "" || cols[1] == "" {
			continue
		}
		if out, _, err := runGit(root, "", "rev-list", cols[0]+".."+cols[1]); err == nil {
			addHashes(res, out)
		}
	}
	return res
}

func TestIncomingCommitSetMatchesPerBranchRevList(t *testing.T) {
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitT(t, filepath.Dir(origin), "init", "-q", "--bare", "-b", "main", origin)
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "remote", "add", "origin", origin)
	gitT(t, repo, "push", "-q", "-u", "origin", "main")
	for _, b := range []string{"behind", "diverged", "ahead", "even", "gone"} {
		gitT(t, repo, "branch", b)
		gitT(t, repo, "push", "-q", "-u", "origin", b)
	}

	// Another clone moves the remote branches forward.
	other := filepath.Join(t.TempDir(), "other")
	gitT(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitT(t, other, "config", "user.name", "Other")
	gitT(t, other, "config", "user.email", "other@scarp.dev")
	for _, b := range []string{"main", "behind", "diverged"} {
		gitT(t, other, "checkout", "-q", b)
		commitFile(t, other, b+".txt", "remote\n", "remote "+b)
		gitT(t, other, "push", "-q", "origin", b)
	}
	gitT(t, other, "push", "-q", "origin", "--delete", "gone")
	gitT(t, repo, "fetch", "-q", "--prune", "origin")

	gitT(t, repo, "checkout", "-q", "diverged")
	commitFile(t, repo, "local.txt", "local\n", "local diverged")
	gitT(t, repo, "checkout", "-q", "ahead")
	commitFile(t, repo, "ahead.txt", "ahead\n", "local ahead")

	for _, head := range []string{"ahead", "main", "--detach"} {
		gitT(t, repo, "checkout", "-q", head)
		got := getIncomingCommitSet(repo)
		want := referenceIncomingSet(t, repo)
		if len(want) != 3 || !maps.Equal(got, want) {
			t.Fatalf("HEAD %s: got %d incoming %v, want %d %v", head, len(got), got, len(want), want)
		}
	}
}
