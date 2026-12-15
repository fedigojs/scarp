package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"scarp/internal/trust"
)

// Git settings from Settings > Git change what every command does. Each test runs real git and
// checks the effect the user relies on: a skipped hook really does not run, "Never sign" really
// commits without a key, prune really removes (or keeps) deleted remote branches.

func usePreferences(t *testing.T, p Preferences) {
	t.Helper()
	SetPreferences(p)
	t.Cleanup(func() { SetPreferences(DefaultPreferences()) })
}

func failingHook(t *testing.T, gitDir, name string) {
	t.Helper()
	hooks := filepath.Join(gitDir, "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho hook " + name + " refused >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(hooks, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A failing pre-commit / pre-push hook blocks commit and push by default; with "Skip Git
// Hooks" on, both go through.
func TestSkipHooksBypassesCommitAndPushHooks(t *testing.T) {
	isolateGitConfig(t)
	bare := t.TempDir()
	gitT(t, bare, "init", "-q", "--bare", "-b", "main")
	repo := initTestRepo(t)
	// Hooks run only in trusted repositories.
	if err := trust.UseInMemoryForTests(t).SetTrusted(repo, true); err != nil {
		t.Fatal(err)
	}
	gitT(t, repo, "remote", "add", "origin", bare)
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "push", "-q", "-u", "origin", "main")
	failingHook(t, filepath.Join(repo, ".git"), "pre-commit")
	failingHook(t, filepath.Join(repo, ".git"), "pre-push")
	svc := NewService()

	writeFile(t, repo, "a.txt", "b\n")
	gitT(t, repo, "add", "a.txt")
	if _, err := svc.Commit(repo, "blocked", false); err == nil {
		t.Fatal("hooks on: the failing pre-commit hook must block the commit")
	}

	usePreferences(t, Preferences{PruneOnFetch: true, SkipHooks: true})
	if _, err := svc.Commit(repo, "with hooks skipped", false); err != nil {
		t.Fatalf("hooks skipped: commit failed: %v", err)
	}
	if _, err := svc.Push(repo); err != nil {
		t.Fatalf("hooks skipped: push failed: %v", err)
	}
	if gitT(t, bare, "rev-parse", "main") != gitT(t, repo, "rev-parse", "HEAD") {
		t.Fatal("the commit did not reach the remote")
	}
}

func TestWithNoVerifyOnlyTouchesCommitAndPush(t *testing.T) {
	on := Preferences{SkipHooks: true}
	if got := withNoVerify(on, []string{"commit", "-m", "x"}); !slices.Equal(got, []string{"commit", "--no-verify", "-m", "x"}) {
		t.Fatalf("commit: %v", got)
	}
	if got := withNoVerify(on, []string{"-c", "a=b", "push", "-u", "origin"}); !slices.Equal(got, []string{"-c", "a=b", "push", "--no-verify", "-u", "origin"}) {
		t.Fatalf("push: %v", got)
	}
	for _, args := range [][]string{{"commit-tree", "x"}, {"log", "--", "commit"}, {"rebase", "main"}} {
		if got := withNoVerify(on, args); !slices.Equal(got, args) {
			t.Fatalf("%v changed to %v", args, got)
		}
	}
	if got := withNoVerify(Preferences{}, []string{"commit", "-m", "x"}); slices.Contains(got, "--no-verify") {
		t.Fatal("hooks must run when the setting is off")
	}
}

// commit.gpgSign=true with no usable key fails every commit. "Never" must commit anyway;
// "Always" must try to sign even when the repository says not to.
func TestSigningSettingOverridesGitConfig(t *testing.T) {
	isolateGitConfig(t)
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "config", "commit.gpgsign", "true")
	gitT(t, repo, "config", "user.signingkey", "SCARP-TEST-NO-SUCH-KEY")
	t.Setenv("GNUPGHOME", t.TempDir())
	svc := NewService()

	writeFile(t, repo, "a.txt", "b\n")
	gitT(t, repo, "add", "a.txt")
	if _, err := svc.Commit(repo, "follows config", false); err == nil {
		t.Fatal("follow git config: signing with a missing key should fail")
	}

	usePreferences(t, Preferences{Signing: "never"})
	if _, err := svc.Commit(repo, "unsigned", false); err != nil {
		t.Fatalf("never sign: commit failed: %v", err)
	}

	gitT(t, repo, "config", "commit.gpgsign", "false")
	usePreferences(t, Preferences{Signing: "always"})
	writeFile(t, repo, "a.txt", "c\n")
	gitT(t, repo, "add", "a.txt")
	if _, err := svc.Commit(repo, "must be signed", false); err == nil {
		t.Fatal("always sign: the commit was made without trying to sign")
	}
}

// With prune on (the default), a branch deleted on the server disappears from Remote after
// Fetch; with it off, the remote-tracking branch stays.
func TestFetchPruneSetting(t *testing.T) {
	for _, prune := range []bool{true, false} {
		isolateGitConfig(t)
		bare := t.TempDir()
		gitT(t, bare, "init", "-q", "--bare", "-b", "main")
		repo := initTestRepo(t)
		gitT(t, repo, "remote", "add", "origin", bare)
		commitFile(t, repo, "a.txt", "a\n", "base")
		gitT(t, repo, "push", "-q", "-u", "origin", "main", "main:gone")
		gitT(t, repo, "fetch", "-q")
		gitT(t, bare, "branch", "-D", "gone")

		usePreferences(t, Preferences{PruneOnFetch: prune})
		if _, err := NewService().Fetch(context.Background(), repo); err != nil {
			t.Fatal(err)
		}
		refs := gitT(t, repo, "branch", "-r")
		if kept := strings.Contains(refs, "origin/gone"); kept == prune {
			t.Fatalf("prune=%v: origin/gone kept=%v (%s)", prune, kept, refs)
		}
	}
}

// First-parent history hides the commits a merge brought in, so the log shows the main line.
func TestFirstParentLogHidesMergedInCommits(t *testing.T) {
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "base")
	gitT(t, repo, "checkout", "-q", "-b", "feat")
	commitFile(t, repo, "f.txt", "f\n", "feature work")
	gitT(t, repo, "checkout", "-q", "main")
	commitFile(t, repo, "m.txt", "m\n", "main work")
	gitT(t, repo, "merge", "-q", "--no-ff", "-m", "merge feat", "feat")
	gitT(t, repo, "branch", "-D", "feat")

	subjectsOf := func() []string {
		entries, err := NewService().GetLog(repo, "", "", false, false, "", "", "", 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range entries {
			out = append(out, e.Subject)
		}
		return out
	}
	if got := subjectsOf(); !slices.Contains(got, "feature work") {
		t.Fatalf("full history must include the merged-in commit: %v", got)
	}
	usePreferences(t, Preferences{FirstParentLog: true})
	if got := subjectsOf(); slices.Contains(got, "feature work") || !slices.Contains(got, "main work") {
		t.Fatalf("first-parent history: %v", got)
	}
}
