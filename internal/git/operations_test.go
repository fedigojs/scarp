package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Situations where a pull, rebase, cherry-pick or conflict resolution stops half-way. Each test
// runs real git and checks what the user would see: the reported result, HEAD, the files and
// the stash, because a wrong "success" here hides conflicts or loses work.

// isolateGitConfig hides the developer's global/system git config, so settings such as
// pull.rebase come only from the test repository.
func isolateGitConfig(t *testing.T) {
	t.Helper()
	empty := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// divergedClone returns a clone whose main and origin/main both have a commit the other lacks
// (no overlapping files, so no conflict).
func divergedClone(t *testing.T) string {
	t.Helper()
	bare := t.TempDir()
	gitT(t, bare, "init", "-q", "--bare", "-b", "main")
	repo := initTestRepo(t)
	gitT(t, repo, "remote", "add", "origin", bare)
	commitFile(t, repo, "base.txt", "base\n", "base")
	gitT(t, repo, "push", "-q", "-u", "origin", "main")

	other := initTestRepo(t)
	gitT(t, other, "remote", "add", "origin", bare)
	gitT(t, other, "pull", "-q", "origin", "main")
	commitFile(t, other, "remote.txt", "r\n", "remote work")
	gitT(t, other, "push", "-q", "origin", "main")

	commitFile(t, repo, "local.txt", "l\n", "local work")
	gitT(t, repo, "fetch", "-q")
	return repo
}

func parentCount(t *testing.T, repo string) int {
	t.Helper()
	return len(strings.Fields(gitT(t, repo, "log", "-1", "--format=%P")))
}

func TestPullArgsAlwaysNameTheStrategy(t *testing.T) {
	if got := PullArgs("merge", false); !slices.Equal(got, []string{"pull", "--no-rebase", "--ff"}) {
		t.Fatalf("merge: %v", got)
	}
	if got := PullArgs("rebase", true); !slices.Equal(got, []string{"pull", "--rebase", "--autostash"}) {
		t.Fatalf("rebase: %v", got)
	}
	if got := PullArgs("ff-only", true); !slices.Equal(got, []string{"pull", "--no-rebase", "--ff-only", "--autostash"}) {
		t.Fatalf("ff-only: %v", got)
	}
	if got := PullArgs("", false); !slices.Equal(got, []string{"pull", "--rebase"}) {
		t.Fatalf("default must be rebase: %v", got)
	}
}

// The merge strategy chosen in Scarp must merge whatever the user's git config says.
// Before the fix a bare `git pull` either rebased (pull.rebase=true), refused
// (pull.ff=only) or failed with "Need to specify how to reconcile divergent branches".
func TestUpdateMergeStrategyMergesRegardlessOfGitConfig(t *testing.T) {
	for name, cfg := range map[string][]string{
		"no pull config":   nil,
		"pull.rebase=true": {"pull.rebase", "true"},
		"pull.ff=only":     {"pull.ff", "only"},
	} {
		t.Run(name, func(t *testing.T) {
			isolateGitConfig(t)
			repo := divergedClone(t)
			if cfg != nil {
				gitT(t, repo, "config", cfg[0], cfg[1])
			}
			svc := NewService()
			if _, err := svc.UpdateBranch(repo, "", "merge", true); err != nil {
				t.Fatal(err)
			}
			if n := parentCount(t, repo); n != 2 {
				t.Fatalf("want a merge commit, HEAD has %d parent(s): %v", n, subjects(t, repo))
			}
			assertFile(t, repo, "remote.txt", "r\n")
			assertFile(t, repo, "local.txt", "l\n")
		})
	}
}

func TestUpdateRebaseStrategyRebasesRegardlessOfGitConfig(t *testing.T) {
	isolateGitConfig(t)
	repo := divergedClone(t)
	gitT(t, repo, "config", "pull.rebase", "false")
	if _, err := NewService().UpdateBranch(repo, "", "rebase", true); err != nil {
		t.Fatal(err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"local work", "remote work", "base"}) {
		t.Fatalf("want linear history, got %v", got)
	}
}

// Fast-forward Only must refuse on diverged branches and leave everything as it was: HEAD, the
// committed files, the uncommitted edit (with autostash on) and the stash list. It reports
// ResultDiverged so the UI can offer Merge / Rebase, whatever the repository's pull config says.
func TestUpdateFastForwardOnlyRefusesOnDivergedAndChangesNothing(t *testing.T) {
	for name, cfg := range map[string][]string{
		"no pull config":   nil,
		"pull.rebase=true": {"pull.rebase", "true"},
		"pull.ff=false":    {"pull.ff", "false"},
	} {
		t.Run(name, func(t *testing.T) {
			isolateGitConfig(t)
			repo := divergedClone(t)
			if cfg != nil {
				gitT(t, repo, "config", cfg[0], cfg[1])
			}
			head := gitT(t, repo, "rev-parse", "HEAD")
			writeFile(t, repo, "local.txt", "uncommitted\n")

			res, err := NewService().UpdateBranch(repo, "", StrategyFFOnly, true)
			if err != nil {
				t.Fatal(err)
			}
			if res != ResultDiverged {
				t.Fatalf("want %q, got %q", ResultDiverged, res)
			}
			if got := gitT(t, repo, "rev-parse", "HEAD"); got != head {
				t.Fatalf("HEAD moved: %s -> %s (%v)", head, got, subjects(t, repo))
			}
			if st := detectRepoState(repo); st != "normal" && st != "" {
				t.Fatalf("left an operation in progress: %q", st)
			}
			assertFile(t, repo, "local.txt", "uncommitted\n")
			assertNoFile(t, repo, "remote.txt")
			if stash := gitT(t, repo, "stash", "list"); stash != "" {
				t.Fatalf("autostash left behind: %s", stash)
			}
		})
	}
}

// When the user has no commits of their own, Fast-forward Only moves the branch to the remote
// tip without a merge commit, even with pull.ff=false, and keeps the uncommitted edit.
func TestUpdateFastForwardOnlyFastForwards(t *testing.T) {
	isolateGitConfig(t)
	repo := divergedClone(t)
	gitT(t, repo, "reset", "-q", "--hard", "HEAD~1") // drop "local work": now only behind
	gitT(t, repo, "config", "pull.ff", "false")
	writeFile(t, repo, "base.txt", "edited\n")

	res, err := NewService().UpdateBranch(repo, "", StrategyFFOnly, true)
	if err != nil {
		t.Fatal(err)
	}
	if res == ResultDiverged || res == ResultConflicts || res == ResultAutostashConflicts {
		t.Fatalf("unexpected result %q", res)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != gitT(t, repo, "rev-parse", "origin/main") {
		t.Fatalf("not fast-forwarded: %v", subjects(t, repo))
	}
	if n := parentCount(t, repo); n != 1 {
		t.Fatalf("fast-forward must not create a merge commit (HEAD has %d parents)", n)
	}
	assertFile(t, repo, "remote.txt", "r\n")
	assertFile(t, repo, "base.txt", "edited\n")
}

// autostashConflictRepo: branch feat is behind main, and the uncommitted edit of s.txt clashes
// with main's change to it.
func autostashConflictRepo(t *testing.T) string {
	t.Helper()
	repo := initTestRepo(t)
	commitFile(t, repo, "s.txt", "base\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "f.txt", "f\n", "feat work")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "s.txt", "main\n", "main change")
	gitT(t, repo, "checkout", "-q", "feat")
	writeFile(t, repo, "s.txt", "my uncommitted edit\n")
	return repo
}

// Git exits 0 when re-applying the autostash conflicts, so the rebase looked successful while
// s.txt held conflict markers and the edit sat in the stash.
func TestRebaseReportsAutostashConflict(t *testing.T) {
	repo := autostashConflictRepo(t)
	res, err := NewService().RebaseOnto(repo, "main")
	if err != nil {
		t.Fatal(err)
	}
	if res != ResultAutostashConflicts {
		t.Fatalf("want %q, got %q", ResultAutostashConflicts, res)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"feat work", "main change", "base"}) {
		t.Fatalf("the rebase itself should be done: %v", got)
	}
	if !strings.Contains(gitT(t, repo, "stash", "list"), "autostash") {
		t.Fatal("the uncommitted edit must still be in the stash")
	}
	// Git versions differ in whether they also leave the clash in the file; the stash entry
	// always keeps the edit.
	if !strings.Contains(gitT(t, repo, "stash", "show", "-p"), "my uncommitted edit") {
		t.Fatal("the edit must be kept in the stash entry")
	}
}

// The messages git prints when the autostash does not apply, as seen from different commands
// and versions (the fast-forward merge path wraps its message over several lines).
func TestHasAutostashConflictWordings(t *testing.T) {
	for _, msg := range []string{
		"Applying autostash resulted in conflicts.\nYour changes are safe in the stash.",
		"Your local changes are stashed, however applying them\nresulted in conflicts. You can either resolve the conflicts",
	} {
		if !hasAutostashConflict(msg) {
			t.Errorf("missed: %q", msg)
		}
	}
	if hasAutostashConflict("Created autostash: fa409b2\nApplied autostash.\nSuccessfully rebased") {
		t.Error("a clean re-apply is not a conflict")
	}
}

func TestUpdateReportsAutostashConflict(t *testing.T) {
	isolateGitConfig(t)
	bare := t.TempDir()
	gitT(t, bare, "init", "-q", "--bare", "-b", "main")
	repo := initTestRepo(t)
	gitT(t, repo, "remote", "add", "origin", bare)
	commitFile(t, repo, "s.txt", "base\n", "base")
	gitT(t, repo, "push", "-q", "-u", "origin", "main")
	other := initTestRepo(t)
	gitT(t, other, "remote", "add", "origin", bare)
	gitT(t, other, "pull", "-q", "origin", "main")
	commitFile(t, other, "s.txt", "remote\n", "remote change")
	gitT(t, other, "push", "-q", "origin", "main")
	writeFile(t, repo, "s.txt", "my uncommitted edit\n")

	for _, strategy := range []string{"rebase", "merge"} {
		res, err := NewService().UpdateBranch(repo, "", strategy, true)
		if err != nil {
			t.Fatalf("%s: %v", strategy, err)
		}
		if res != ResultAutostashConflicts {
			t.Fatalf("%s: want %q, got %q", strategy, ResultAutostashConflicts, res)
		}
		// Back to the starting point for the next strategy.
		gitT(t, repo, "reset", "-q", "--hard", "HEAD~1")
		gitT(t, repo, "stash", "pop")
	}
}

// rebaseStoppedOnConflict: rebasing feat (two commits) onto main stops on the first one.
func rebaseStoppedOnConflict(t *testing.T) string {
	t.Helper()
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "base\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "a.txt", "feat\n", "feat edit")
	commitFile(t, repo, "new.txt", "from feat\n", "feat adds new.txt")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "a.txt", "main\n", "main edit")
	gitT(t, repo, "checkout", "-q", "feat")
	if res, err := NewService().RebaseOnto(repo, "main"); err != nil || res != ResultConflicts {
		t.Fatalf("setup: want conflicts, got %q %v", res, err)
	}
	return repo
}

// When Continue fails for a reason other than conflicts, the user must see that reason.
// Before the fix every failure while still rebasing was reported as "conflicts" although the
// conflict list was empty, and the user was stuck in a loop.
func TestContinueReportsNonConflictStop(t *testing.T) {
	repo := rebaseStoppedOnConflict(t)
	svc := NewService()
	if err := svc.ResolveConflict(repo, "a.txt", "main\nfeat\n", true); err != nil {
		t.Fatal(err)
	}
	// An untracked file in the way of the next commit.
	writeFile(t, repo, "new.txt", "my scratch file\n")

	res, err := svc.ContinueOperation(repo)
	if err == nil {
		t.Fatalf("want git's error, got result %q", res)
	}
	if !strings.Contains(err.Error(), "new.txt") {
		t.Fatalf("error should name the file in the way: %v", err)
	}
	assertFile(t, repo, "new.txt", "my scratch file\n")

	// Once the file is out of the way, Continue finishes.
	if err := os.Remove(filepath.Join(repo, "new.txt")); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.ContinueOperation(repo); err != nil || res != "ok" {
		t.Fatalf("want ok, got %q %v", res, err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"feat adds new.txt", "feat edit", "main edit", "base"}) {
		t.Fatalf("history: %v", got)
	}
}

func TestContinueWithUnresolvedFilesReportsConflicts(t *testing.T) {
	repo := rebaseStoppedOnConflict(t)
	head := gitT(t, repo, "rev-parse", "HEAD")
	res, err := NewService().ContinueOperation(repo)
	if err != nil || res != ResultConflicts {
		t.Fatalf("want conflicts, got %q %v", res, err)
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head || detectRepoState(repo) != "rebasing" {
		t.Fatal("Continue with unresolved files must not move the rebase")
	}
}

// cherryPickSeries cherry-picks two commits from feat onto main; the first one conflicts.
func cherryPickSeries(t *testing.T) (repo string, svc *Service) {
	t.Helper()
	repo = initTestRepo(t)
	svc = NewService()
	commitFile(t, repo, "a.txt", "base\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	c1 := commitFile(t, repo, "a.txt", "feat\n", "feat edit")
	c2 := commitFile(t, repo, "b.txt", "b\n", "feat adds b")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "a.txt", "main\n", "main edit")
	if res, err := svc.CherryPickCommits(repo, []string{c2, c1}); err != nil || res != "CONFLICT" {
		t.Fatalf("setup: want CONFLICT, got %q %v", res, err)
	}
	return repo, svc
}

// Before the fix there was no way to continue a cherry-pick: committing from the Commit panel
// replaced the original message and the remaining commits were never applied.
func TestCherryPickContinueAppliesTheRestWithOriginalMessages(t *testing.T) {
	repo, svc := cherryPickSeries(t)
	if err := svc.ResolveConflict(repo, "a.txt", "main\nfeat\n", true); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.ContinueOperation(repo); err != nil || res != "ok" {
		t.Fatalf("want ok, got %q %v", res, err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"feat adds b", "feat edit", "main edit", "base"}) {
		t.Fatalf("history: %v", got)
	}
	assertFile(t, repo, "b.txt", "b\n")
	if st := detectRepoState(repo); st != "normal" {
		t.Fatalf("state %q", st)
	}
}

// Resolving the conflict by keeping the current version leaves nothing to commit: the user
// gets "empty" (not "conflicts" or an error) and can skip that commit.
func TestCherryPickEmptyAfterResolutionCanBeSkipped(t *testing.T) {
	repo, svc := cherryPickSeries(t)
	if err := svc.AcceptConflictSide(repo, "a.txt", "ours"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.ContinueOperation(repo)
	if err != nil || res != ResultEmpty {
		t.Fatalf("want %q, got %q %v", ResultEmpty, res, err)
	}
	if res, err := svc.SkipOperation(repo); err != nil || res != "ok" {
		t.Fatalf("skip: want ok, got %q %v", res, err)
	}
	if got := subjects(t, repo); !slices.Equal(got, []string{"feat adds b", "main edit", "base"}) {
		t.Fatalf("history: %v", got)
	}
	assertFile(t, repo, "a.txt", "main\n")
}

func TestRevertConflictContinue(t *testing.T) {
	repo := initTestRepo(t)
	svc := NewService()
	commitFile(t, repo, "a.txt", "one\n", "base")
	bad := commitFile(t, repo, "a.txt", "two\n", "bad change")
	commitFile(t, repo, "a.txt", "three\n", "later change")
	if res, err := svc.RevertCommit(repo, bad); err != nil || res != "conflicts" {
		t.Fatalf("setup: want conflicts, got %q %v", res, err)
	}
	if err := svc.ResolveConflict(repo, "a.txt", "one\nthree\n", true); err != nil {
		t.Fatal(err)
	}
	if res, err := svc.ContinueOperation(repo); err != nil || res != "ok" {
		t.Fatalf("want ok, got %q %v", res, err)
	}
	if got := subjects(t, repo)[0]; !strings.HasPrefix(got, `Revert "bad change"`) {
		t.Fatalf("revert commit should keep git's message, got %q", got)
	}
}

func TestSkipRefusesMerge(t *testing.T) {
	repo, svc, head := conflictingMerge(t)
	if _, err := svc.SkipOperation(repo); err == nil {
		t.Fatal("a merge cannot be skipped")
	}
	if gitT(t, repo, "rev-parse", "HEAD") != head || detectRepoState(repo) != "merging" {
		t.Fatal("refused skip changed the merge")
	}
}

// Before the fix, "Accept Yours" on a file that is not in conflict ran `git checkout --ours`,
// which silently replaced the user's uncommitted edits with the staged version.
func TestAcceptConflictSideRefusesFileNotInConflict(t *testing.T) {
	repo, svc, _ := conflictingMerge(t)
	writeFile(t, repo, "keep.txt", "my unsaved work\n")
	if err := svc.AcceptConflictSide(repo, "keep.txt", "ours"); err == nil {
		t.Fatal("want an error for a file without a conflict")
	}
	assertFile(t, repo, "keep.txt", "my unsaved work\n")
}

// modifyDeleteConflict: main deletes run.sh (an executable), feat changes it, feat is merged.
func modifyDeleteConflict(t *testing.T) (repo string, svc *Service) {
	t.Helper()
	repo = initTestRepo(t)
	svc = NewService()
	writeFile(t, repo, "run.sh", "#!/bin/sh\necho v1\n")
	if err := os.Chmod(filepath.Join(repo, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "add", "run.sh")
	gitT(t, repo, "commit", "-q", "-m", "script")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "run.sh", "#!/bin/sh\necho v2\n", "feat edits script")
	gitT(t, repo, "checkout", "-q", "main")
	gitT(t, repo, "rm", "-q", "run.sh")
	gitT(t, repo, "commit", "-q", "-m", "main deletes script")
	if res, err := svc.MergeBranch(repo, "feat"); err != nil || res != "conflicts" {
		t.Fatalf("setup: want conflicts, got %q %v", res, err)
	}
	return repo, svc
}

func TestAcceptConflictSideModifyDelete(t *testing.T) {
	t.Run("theirs keeps the modified file", func(t *testing.T) {
		repo, svc := modifyDeleteConflict(t)
		if err := svc.AcceptConflictSide(repo, "run.sh", "theirs"); err != nil {
			t.Fatal(err)
		}
		assertFile(t, repo, "run.sh", "#!/bin/sh\necho v2\n")
		if hasUnmergedFiles(repo) {
			t.Fatal("conflict should be resolved")
		}
	})
	t.Run("ours accepts the deletion", func(t *testing.T) {
		repo, svc := modifyDeleteConflict(t)
		// The UI asks for confirmation when the accepted side deleted the file; it reads
		// that from the status letters ("D" on our side).
		st, err := svc.GetStatus(repo)
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(st.Changes, func(c FileChange) bool { return c.Path == "run.sh" }); i < 0 ||
			!st.Changes[i].Conflicted || st.Changes[i].IndexStatus != "D" || st.Changes[i].WorkStatus != "U" {
			t.Fatalf("want run.sh conflicted as DU, got %+v", st.Changes)
		}
		if err := svc.AcceptConflictSide(repo, "run.sh", "ours"); err != nil {
			t.Fatal(err)
		}
		assertNoFile(t, repo, "run.sh")
		if hasUnmergedFiles(repo) {
			t.Fatal("conflict should be resolved")
		}
	})
}

// Before the fix a resolved file that had to be recreated was always written 0644, so a
// conflicted shell script stopped being executable.
func TestResolveConflictRecreatedScriptStaysExecutable(t *testing.T) {
	repo, svc := modifyDeleteConflict(t)
	p := filepath.Join(repo, "run.sh")
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := svc.ResolveConflict(repo, "run.sh", "#!/bin/sh\necho merged\n", true); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm()&0o111 == 0 {
		t.Fatalf("script lost its executable bit: %v", st.Mode().Perm())
	}
	if mode := strings.Fields(gitT(t, repo, "ls-files", "-s", "run.sh"))[0]; mode != "100755" {
		t.Fatalf("staged mode %s, want 100755", mode)
	}
}

// A Markdown heading underline ("=======") is not a conflict marker. Before the fix such a
// resolution was refused as "still contains unresolved conflict markers".
func TestResolveConflictAcceptsMarkdownUnderline(t *testing.T) {
	repo, svc, _ := conflictingMerge(t)
	resolved := "Title\n=======\n\nours and theirs\n"
	if err := svc.ResolveConflict(repo, "a.txt", resolved, true); err != nil {
		t.Fatalf("resolution refused: %v", err)
	}
	assertFile(t, repo, "a.txt", resolved)

	for _, leftover := range []string{
		"<<<<<<< HEAD\nours\n",
		"ours\n>>>>>>> feat\n",
		"x\r\n<<<<<<<\r\n",
	} {
		if !hasUnresolvedConflictMarkers(leftover) {
			t.Fatalf("missed leftover marker in %q", leftover)
		}
	}
}
