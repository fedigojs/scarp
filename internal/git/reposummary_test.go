package git

import (
	"os"
	"path/filepath"
	"testing"
)

// subRepoWithRemote makes project/<name> a clone of a new bare repository with one pushed
// commit on main.
func subRepoWithRemote(t *testing.T, project, name string) string {
	t.Helper()
	bare := plainDir(t)
	gitT(t, bare, "init", "-q", "--bare", "-b", "main")
	sub := filepath.Join(project, name)
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, sub, "init", "-q", "-b", "main")
	commitFile(t, sub, "README.md", name, "first")
	gitT(t, sub, "remote", "add", "origin", bare)
	gitT(t, sub, "push", "-q", "-u", "origin", "main")
	return sub
}

func TestRepoSummariesShowWhatEachSubRepoWouldPush(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	svc := NewService()
	project := plainDir(t)
	backend := subRepoWithRemote(t, project, "backend")
	frontend := subRepoWithRemote(t, project, "frontend")

	// An agent committed twice in backend and left a new file in frontend.
	commitFile(t, backend, "a.go", "a", "a")
	commitFile(t, backend, "b.go", "b", "b")
	writeFile(t, frontend, "draft.ts", "x")

	got := svc.GetRepoSummaries([]string{backend, frontend})
	if len(got) != 2 {
		t.Fatalf("got %d summaries", len(got))
	}
	if b := got[0]; b.Error != "" || b.Branch != "main" || b.Outgoing != 2 || b.Changes != 0 ||
		!b.HasRemote || b.Upstream != "origin/main" {
		t.Fatalf("backend: %+v", b)
	}
	if f := got[1]; f.Error != "" || f.Outgoing != 0 || f.Changes != 1 {
		t.Fatalf("frontend: %+v", f)
	}
}

// A branch an agent created locally has no upstream, so `git status` reports nothing ahead.
// Its commits must still count as outgoing, or the repository looks like it has nothing to push.
func TestRepoSummaryCountsCommitsOfBranchWithoutUpstream(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	svc := NewService()
	project := plainDir(t)
	api := subRepoWithRemote(t, project, "api")
	gitT(t, api, "switch", "-q", "-c", "feat/agent")
	commitFile(t, api, "x.go", "x", "agent work")

	s := svc.GetRepoSummaries([]string{api})[0]
	if s.Branch != "feat/agent" || s.Upstream != "" || s.Outgoing != 1 {
		t.Fatalf("branch without upstream: %+v", s)
	}
}

// A repository removed since it was found must not hide the others.
func TestRepoSummariesKeepGoingPastAGoneRepository(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	svc := NewService()
	project := plainDir(t)
	a := subRepoWithRemote(t, project, "a")
	gone := filepath.Join(project, "gone")

	got := svc.GetRepoSummaries([]string{gone, a})
	if got[0].Error == "" || got[0].Root != gone {
		t.Fatalf("gone repository: %+v", got[0])
	}
	if got[1].Error != "" || got[1].Branch != "main" {
		t.Fatalf("other repository: %+v", got[1])
	}
}
