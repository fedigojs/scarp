package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitRepo(t *testing.T) string {
	t.Helper()
	top := t.TempDir()
	if r, err := filepath.EvalSymlinks(top); err == nil {
		top = r
	}
	run := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = top
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	run("init", "-q")
	if err := os.MkdirAll(filepath.Join(top, "backend"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"README.md", "backend/README.md"} {
		if err := os.WriteFile(filepath.Join(top, f), []byte("original\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("commit", "-qm", "init")
	return top
}

// Rollback on an SSH project: new files used to make `git checkout --` fail, and then nothing
// was rolled back at all, although the dialog says new files are deleted. With the project
// opened at a sub-folder of the repository, the status paths (relative to the repository top)
// were resolved against the sub-folder and every call failed.
func TestRemoteGitDiscardTrackedAndNewFilesInSubfolderProject(t *testing.T) {
	s := withFakeSSH(t)
	top := gitRepo(t)
	project := filepath.Join(top, "backend")
	if err := os.WriteFile(filepath.Join(project, "README.md"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "README.md"), []byte("root edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := s.RemoteGitStatus("prod", project)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range st.Changes {
		if strings.HasPrefix(c.Path, "backend/") {
			paths = append(paths, c.Path)
		}
	}
	if len(paths) != 2 {
		t.Fatalf("status paths = %v", st.Changes)
	}

	if err := s.RemoteGitDiscard("prod", project, paths); err != nil {
		t.Fatalf("discard: %v", err)
	}
	if got := readFile(t, filepath.Join(project, "README.md")); got != "original\n" {
		t.Fatalf("tracked file not rolled back: %q", got)
	}
	if _, err := os.Stat(filepath.Join(project, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("new file not deleted: %v", err)
	}
	if got := readFile(t, filepath.Join(top, "README.md")); got != "root edit\n" {
		t.Fatalf("a file that wasn't selected changed: %q", got)
	}
}

func TestRemoteGitStageAndDiffInSubfolderProject(t *testing.T) {
	s := withFakeSSH(t)
	top := gitRepo(t)
	project := filepath.Join(top, "backend")
	if err := os.WriteFile(filepath.Join(project, "README.md"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := s.RemoteGitWorkingDiff("prod", project, "backend/README.md", false)
	if err != nil {
		t.Fatal(err)
	}
	if d.OldContent != "original\n" || d.NewContent != "edited\n" {
		t.Fatalf("diff = %q -> %q", d.OldContent, d.NewContent)
	}
	if err := s.RemoteGitStage("prod", project, []string{"backend/README.md"}); err != nil {
		t.Fatalf("stage: %v", err)
	}
	out, err := exec.Command("git", "-C", top, "diff", "--cached", "--name-only").Output()
	if err != nil || strings.TrimSpace(string(out)) != "backend/README.md" {
		t.Fatalf("staged = %q %v", out, err)
	}
	if err := s.RemoteGitUnstage("prod", project, []string{"backend/README.md"}); err != nil {
		t.Fatalf("unstage: %v", err)
	}
}
