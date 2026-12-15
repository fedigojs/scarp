package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func refNames(refs []CommitRef) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.Kind + ":" + r.Name
	}
	return out
}

// sameSet compares ref lists ignoring order (git prints decorations in ref order).
func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// branchRepo builds main <- feat/x, with origin/main, origin/feat/x and the
// origin/HEAD symref, and returns the repo plus the two commits.
func branchRepo(t *testing.T) (repo, base, feat string) {
	t.Helper()
	repo = initTestRepo(t)
	base = commitFile(t, repo, "a.txt", "1\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat/x")
	feat = commitFile(t, repo, "b.txt", "1\n", "feat")
	gitT(t, repo, "checkout", "-q", "main")
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", base)
	gitT(t, repo, "update-ref", "refs/remotes/origin/feat/x", feat)
	gitT(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	return repo, base, feat
}

func TestGetCommitBranches(t *testing.T) {
	repo, base, feat := branchRepo(t)
	svc := NewService()
	ctx := context.Background()

	got, err := svc.GetCommitBranches(ctx, repo, base)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"head:main", "local:feat/x", "remote:origin/feat/x", "remote:origin/main"}
	if !slices.Equal(refNames(got), want) {
		t.Fatalf("base: got %v, want %v", refNames(got), want)
	}

	got, err = svc.GetCommitBranches(ctx, repo, feat[:7])
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"local:feat/x", "remote:origin/feat/x"}
	if !slices.Equal(refNames(got), want) {
		t.Fatalf("feat: got %v, want %v", refNames(got), want)
	}

	// A sub-project folder of a monorepo resolves to the same repository.
	sub := filepath.Join(repo, "backend")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err = svc.GetCommitBranches(ctx, sub, feat); err != nil || len(got) != 2 {
		t.Fatalf("from sub-project: %v, %v", refNames(got), err)
	}

	// In a linked worktree the branch checked out there is the current one.
	wt := filepath.Join(t.TempDir(), "wt")
	gitT(t, repo, "worktree", "add", "-q", wt, "feat/x")
	got, err = svc.GetCommitBranches(ctx, wt, base)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"head:feat/x", "local:main", "remote:origin/feat/x", "remote:origin/main"}
	if !slices.Equal(refNames(got), want) {
		t.Fatalf("worktree: got %v, want %v", refNames(got), want)
	}
}

func TestGetCommitBranchesRejectsNonHash(t *testing.T) {
	repo, _, _ := branchRepo(t)
	for _, bad := range []string{"--all", "main", "", "abc"} {
		if _, err := NewService().GetCommitBranches(context.Background(), repo, bad); err == nil {
			t.Fatalf("%q: want an error", bad)
		}
	}
}

// Selecting another commit cancels the lookup. Wails reports a cancelled call that still
// fails as an unhandled rejection (it was logged as "RuntimeError: git for-each-ref
// cancelled"), so a cancelled lookup must answer nothing, without an error.
func TestGetCommitBranchesCancelledIsQuiet(t *testing.T) {
	repo, base, _ := branchRepo(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := NewService().GetCommitBranches(ctx, repo, base)
	if err != nil || got != nil {
		t.Fatalf("cancelled lookup: got %v, %v; want nil, nil", refNames(got), err)
	}
}

// A local branch with a slash ("feat/x") used to be labelled as a remote branch
// in the log, origin/HEAD showed up as a branch, and a stash showed as "stash".
func TestLogDecorationsTellLocalFromRemote(t *testing.T) {
	repo, base, feat := branchRepo(t)
	writeFile(t, repo, "a.txt", "dirty\n")
	gitT(t, repo, "stash", "-q")
	gitT(t, repo, "tag", "v1", base)

	entries, err := NewService().GetLog(repo, "ALL", "", false, false, "", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string][]string{}
	for _, e := range entries {
		refs[e.Hash] = refNames(e.Refs)
	}
	if want := []string{"local:feat/x", "remote:origin/feat/x"}; !sameSet(refs[feat], want) {
		t.Fatalf("feat: got %v, want %v", refs[feat], want)
	}
	if want := []string{"head:main", "tag:v1", "remote:origin/main"}; !sameSet(refs[base], want) {
		t.Fatalf("base: got %v, want %v", refs[base], want)
	}

	detail, err := NewService().GetCommitDetail(repo, feat)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"local:feat/x", "remote:origin/feat/x"}; !sameSet(refNames(detail.Refs), want) {
		t.Fatalf("detail: got %v, want %v", refNames(detail.Refs), want)
	}
}
