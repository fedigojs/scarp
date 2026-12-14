package git

import (
	"os"
	"slices"
	"testing"
)

// A squash whose commits conflict while being replayed stops the rebase. After the user
// resolves and continues, the message typed in the dialog must still be used: it used to be
// lost (the temp files were gone and Continue ran with GIT_EDITOR=true), so the squashed
// commit silently got git's combined default message.
func TestInteractiveRebaseKeepsTypedSquashMessageAcrossConflicts(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	base := commitFile(t, repo, "f.txt", "a\n", "base")
	c1 := commitFile(t, repo, "f.txt", "b\n", "to b")
	c2 := commitFile(t, repo, "f.txt", "c\n", "to c")

	// Reordered: c2 first conflicts with base, then squashing c1 onto it conflicts again.
	items := []RebaseTodoItem{
		{Action: "pick", Hash: c2, Subject: "to c"},
		{Action: "squash", Hash: c1, Subject: "to b", NewMessage: "Typed squash message"},
	}
	res, err := svc.ExecuteInteractiveRebase(repo, base, items)
	if err != nil || res != ResultConflicts {
		t.Fatalf("first step: %q %v", res, err)
	}
	// Resolve the pick, then the squash (with a real change, so git commits the squash).
	for _, resolution := range []string{"c\n", "d\n"} {
		if detectRepoState(repo) != "rebasing" {
			t.Fatal("rebase stopped too early")
		}
		writeFile(t, repo, "f.txt", resolution)
		gitT(t, repo, "add", "f.txt")
		if res, err = svc.ContinueOperation(repo); err != nil {
			t.Fatalf("continue: %v", err)
		}
	}
	if res != "ok" || detectRepoState(repo) != "normal" {
		t.Fatalf("rebase did not finish: %q, state %s", res, detectRepoState(repo))
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"Typed squash message", "base"}) {
		t.Fatalf("history: %v", got)
	}
	if dir, err := gitPath(repo, rebaseMsgDirName); err != nil {
		t.Fatal(err)
	} else if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("stored messages not cleaned up: %v", err)
	}
}

// Continuing after a plain conflicting pick must keep that commit's own message, not take a
// message typed for another commit.
func TestInteractiveRebaseResolvedPickKeepsItsMessage(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	base := commitFile(t, repo, "f.txt", "a\n", "base")
	c1 := commitFile(t, repo, "f.txt", "b\n", "to b")
	c2 := commitFile(t, repo, "f.txt", "c\n", "to c")
	c3 := commitFile(t, repo, "g.txt", "g\n", "add g")
	items := []RebaseTodoItem{
		{Action: "pick", Hash: c2, Subject: "to c"},
		{Action: "drop", Hash: c1, Subject: "to b"},
		{Action: "reword", Hash: c3, Subject: "add g", NewMessage: "Add g (reworded)"},
	}
	res, err := svc.ExecuteInteractiveRebase(repo, base, items)
	if err != nil || res != ResultConflicts {
		t.Fatalf("first step: %q %v", res, err)
	}
	writeFile(t, repo, "f.txt", "c\n")
	gitT(t, repo, "add", "f.txt")
	if res, err = svc.ContinueOperation(repo); err != nil || res != "ok" {
		t.Fatalf("continue: %q %v", res, err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"Add g (reworded)", "to c", "base"}) {
		t.Fatalf("history: %v", got)
	}
}
