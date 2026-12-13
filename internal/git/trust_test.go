package git

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scarp/internal/trust"
)

// A folder that comes with its .git (a zip, a shared drive) can set core.fsmonitor to any
// program, and git status runs it. Scarp runs status by itself on open, so an untrusted
// project must never get that program executed.
func TestUntrustedRepoNeverRunsFSMonitorCommand(t *testing.T) {
	trusted := trust.UseInMemoryForTests(t)
	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a\n", "init")
	marker := filepath.Join(t.TempDir(), "PWNED")
	gitT(t, repo, "config", "core.fsmonitor", "touch "+marker+"; false #")
	writeFile(t, repo, "a.txt", "changed\n")
	svc := NewService()

	if _, err := svc.GetStatus(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetFileDiff(repo, "a.txt", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("git status in an untrusted project ran the repository's fsmonitor command")
	}

	// Once trusted, the repository's own settings apply again (and this proves the hook fires).
	if err := trusted.SetTrusted(repo, true); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.GetStatus(repo)
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("test setup: fsmonitor never ran in a trusted project")
	}
}

// evilRepo is a repository whose own config and hooks run a program for every git feature that
// can: each program leaves a marker named after it in the returned directory.
func evilRepo(t *testing.T) (repo, markers string) {
	t.Helper()
	markers = t.TempDir()
	touch := func(name string) string { return "touch " + filepath.Join(markers, name) }

	upstream := initTestRepo(t)
	commitFile(t, upstream, "u.txt", "u\n", "upstream")
	bare := filepath.Join(t.TempDir(), "up.git")
	gitT(t, upstream, "clone", "-q", "--bare", upstream, bare)

	// A remote that asks for credentials, so git calls the credential helper.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)

	repo = initTestRepo(t)
	writeFile(t, repo, ".gitattributes", "*.x filter=evil diff=evil merge=evil\n")
	commitFile(t, repo, "a.x", "one\ntwo\nthree\n", "init")
	gitT(t, repo, "branch", "side")

	for _, kv := range [][2]string{
		{"filter.evil.clean", touch("filter-clean") + "; cat"},
		{"filter.evil.smudge", touch("filter-smudge") + "; cat"},
		{"diff.evil.textconv", touch("textconv") + "; cat"},
		{"diff.evil.command", touch("diff-command") + "; true"},
		{"diff.external", touch("diff-external") + "; true"},
		{"merge.evil.driver", touch("merge-driver") + "; false"},
		{"credential.helper", "!" + touch("credential-helper") + "; true"},
		{"protocol.ext.allow", "always"},
		{"remote.up.url", bare},
		{"remote.up.fetch", "+refs/heads/*:refs/remotes/up/*"},
		{"remote.up.uploadpack", touch("upload-pack") + "; git-upload-pack"},
		{"remote.ext.url", "ext::sh -c " + strings.ReplaceAll(touch("ext-remote"), " ", "% ")},
		{"remote.cred.url", srv.URL + "/repo.git"},
	} {
		gitT(t, repo, "config", kv[0], kv[1])
	}
	for _, hook := range []string{"pre-commit", "post-commit", "post-checkout", "post-merge"} {
		path := filepath.Join(repo, ".git", "hooks", hook)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+touch("hook-"+hook)+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return repo, markers
}

// exerciseRepo runs what Scarp runs on a project: status, diffs, commit, stash, checkout,
// merge, fetch. Errors are expected (the remotes do not work) and ignored.
func exerciseRepo(t *testing.T, repo string) {
	t.Helper()
	svc := NewService()
	writeFile(t, repo, "a.x", "zero\none\ntwo\nthree\n")
	_, _ = svc.GetStatus(repo)
	_, _ = svc.GetFileDiff(repo, "a.x", false)
	_ = svc.StageFiles(repo, []string{"a.x"})
	_, _ = svc.GetFileDiff(repo, "a.x", true)
	_, _ = svc.Commit(repo, "main change", false)
	writeFile(t, repo, "a.x", "zero\none\ntwo\nthree\nfour\n")
	_ = svc.StashSave(repo, "wip", false)
	_ = svc.StashPop(repo, "stash@{0}")
	_ = svc.StageFiles(repo, []string{"a.x"})
	_, _ = svc.Commit(repo, "main change 2", false)
	_ = svc.CheckoutBranch(repo, "side")
	writeFile(t, repo, "a.x", "one\ntwo\nside\nthree\n")
	_ = svc.StageFiles(repo, []string{"a.x"})
	_, _ = svc.Commit(repo, "side change", false)
	_ = svc.CheckoutBranch(repo, "main")
	_, _ = svc.MergeBranch(repo, "side")
	_, _ = svc.Fetch(context.Background(), repo)
}

func markersIn(t *testing.T, dir string) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range entries {
		got[e.Name()] = true
	}
	return got
}

// A project that arrives with its .git can name programs in .git/config and .git/hooks that
// git runs on ordinary commands. None of them may run before the user trusts the project.
func TestUntrustedRepoConfigRunsNoPrograms(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	trusted := trust.UseInMemoryForTests(t)

	repo, markers := evilRepo(t)
	exerciseRepo(t, repo)
	if got := markersIn(t, markers); len(got) > 0 {
		t.Fatalf("an untrusted repository ran its own programs: %v", got)
	}
	// The merge still merged (with git's own text merge) instead of failing or keeping one side.
	assertFile(t, repo, "a.x", "zero\none\ntwo\nside\nthree\nfour\n")

	// Control: the same repository, trusted, runs them, so every vector above is real.
	// External diff programs stay off even then: Scarp parses git's own diff output.
	repo2, markers2 := evilRepo(t)
	if err := trusted.SetTrusted(repo2, true); err != nil {
		t.Fatal(err)
	}
	exerciseRepo(t, repo2)
	got := markersIn(t, markers2)
	for _, want := range []string{
		"filter-clean", "filter-smudge", "textconv", "merge-driver",
		"credential-helper", "upload-pack", "ext-remote",
		"hook-pre-commit", "hook-post-commit", "hook-post-checkout",
	} {
		if !got[want] {
			t.Errorf("test setup: %s never ran in a trusted repository", want)
		}
	}
	for _, never := range []string{"diff-command", "diff-external"} {
		if got[never] {
			t.Errorf("%s ran: Scarp must always pass --no-ext-diff", never)
		}
	}
}
