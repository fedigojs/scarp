package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A file opened from Finder goes to the deepest open project that holds it: in a monorepo with
// both the repo and a sub-project open, the sub-project's tab.
func TestOpenExternalFileGoesToDeepestOpenProject(t *testing.T) {
	mono := evalTempDir(t)
	backend := filepath.Join(mono, "fem.backend")
	file := filepath.Join(backend, "config.json")
	writeTestFile(t, file, "{}")
	svc := newServiceWithStatePath(filepath.Join(evalTempDir(t), "projects.json"))
	defer svc.Close()
	if _, err := svc.OpenFolder(backend); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenFolder(mono); err != nil {
		t.Fatal(err)
	}

	got, err := svc.OpenExternalFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != backend || got.Path != file {
		t.Fatalf("target = %+v, want root %s", got, backend)
	}
	if svc.GetWorkspace().Root != backend {
		t.Fatalf("active project = %s, want %s", svc.GetWorkspace().Root, backend)
	}
	// A sibling folder whose name starts the same is not inside the project.
	other := filepath.Join(mono+"-other", "a.json")
	writeTestFile(t, other, "{}")
	got, err = svc.OpenExternalFile(other)
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != LooseFilesRoot {
		t.Fatalf("file next to the project went to %s", got.Root)
	}
}

// A file in a recently used Git repository opens that project; a recent folder without Git
// (say the home folder opened once) must not swallow every file under it.
func TestOpenExternalFileReopensRecentGitRepoOnly(t *testing.T) {
	repo := evalTempDir(t)
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	inRepo := filepath.Join(repo, "src", "main.go")
	writeTestFile(t, inRepo, "package main\n")
	plain := evalTempDir(t)
	inPlain := filepath.Join(plain, "notes.txt")
	writeTestFile(t, inPlain, "hi")

	svc := newServiceWithStatePath(filepath.Join(evalTempDir(t), "projects.json"))
	defer svc.Close()
	for _, root := range []string{repo, plain} {
		if _, err := svc.OpenFolder(root); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CloseWorkspace(root); err != nil {
			t.Fatal(err)
		}
	}

	got, err := svc.OpenExternalFile(inRepo)
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != repo || !svc.HasOpenWorkspace(repo) {
		t.Fatalf("file in a recent repo: target %+v, repo open %v", got, svc.HasOpenWorkspace(repo))
	}
	got, err = svc.OpenExternalFile(inPlain)
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != LooseFilesRoot || svc.HasOpenWorkspace(plain) {
		t.Fatalf("file in a recent non-Git folder: target %+v, folder reopened %v", got, svc.HasOpenWorkspace(plain))
	}
}

// The "Files" tab reads and saves only the files the system asked to open: not their
// neighbours, not a path that climbs out of the folder, not a link pointing elsewhere.
func TestLooseFilesReadOnlyWhatWasOpened(t *testing.T) {
	dir := evalTempDir(t)
	opened := filepath.Join(dir, "hosts")
	secret := filepath.Join(dir, "secret.env")
	writeTestFile(t, opened, "127.0.0.1 localhost\n")
	writeTestFile(t, secret, "TOKEN=x\n")
	svc := newServiceWithStatePath(filepath.Join(evalTempDir(t), "projects.json"))
	defer svc.Close()

	if _, err := svc.ReadFile(LooseFilesRoot, opened); err == nil {
		t.Fatal("read a file that was never opened")
	}
	got, err := svc.OpenExternalFile(opened)
	if err != nil || got.Root != LooseFilesRoot {
		t.Fatalf("OpenExternalFile = %+v, %v", got, err)
	}
	if _, isLoose, err := svc.ResolveLooseFile(LooseFilesRoot, opened); !isLoose || err != nil {
		t.Fatalf("preview of an opened file: loose %v, %v", isLoose, err)
	}
	if _, isLoose, err := svc.ResolveLooseFile(LooseFilesRoot, secret); !isLoose || err == nil {
		t.Fatal("preview of a neighbour was allowed")
	}
	fc, err := svc.ReadFile(LooseFilesRoot, opened)
	if err != nil || fc.Content != "127.0.0.1 localhost\n" {
		t.Fatalf("read opened file: %+v, %v", fc, err)
	}
	if _, err := svc.WriteFile(LooseFilesRoot, opened, "::1 localhost\n"); err != nil {
		t.Fatalf("save opened file: %v", err)
	}
	if b, _ := os.ReadFile(opened); string(b) != "::1 localhost\n" {
		t.Fatalf("saved content = %q", b)
	}

	link := filepath.Join(evalTempDir(t), "link")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{secret, filepath.Join(dir, "x", "..", "secret.env"), link, dir} {
		if _, err := svc.ReadFile(LooseFilesRoot, p); err == nil {
			t.Errorf("read %s through the Files tab", p)
		}
		if _, err := svc.WriteFile(LooseFilesRoot, p, "pwned"); err == nil {
			t.Errorf("wrote %s through the Files tab", p)
		}
	}
	if b, _ := os.ReadFile(secret); string(b) != "TOKEN=x\n" {
		t.Fatalf("neighbour changed: %q", b)
	}
}

// A file in the "Files" tab changed by another program must tell the tab, else it shows (and
// later saves over) stale text.
func TestLooseFileExternalChangeReachesFilesTab(t *testing.T) {
	dir := evalTempDir(t)
	file := filepath.Join(dir, "data.json")
	writeTestFile(t, file, "{}")
	svc := newServiceWithStatePath(filepath.Join(evalTempDir(t), "projects.json"))
	defer svc.Close()
	events := make(chan FileChangeEvent, 16)
	svc.setEmitter(func(ev FileChangeEvent) { events <- ev })

	if _, err := svc.OpenExternalFile(file); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReadFile(LooseFilesRoot, file); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, file, `{"a":1}`)

	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.WorkspaceRoot == LooseFilesRoot && ev.Path == file {
				if !strings.HasSuffix(ev.RelPath, "data.json") {
					t.Fatalf("relPath = %q", ev.RelPath)
				}
				return
			}
		case <-deadline:
			t.Fatal("no change notice for the Files tab")
		}
	}
}
