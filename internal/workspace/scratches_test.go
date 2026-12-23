package workspace

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// scratchService is a service with scratches turned on in an empty folder, everything in temp
// folders. It returns the folder scratches live in.
func scratchService(t *testing.T) (*Service, string) {
	t.Helper()
	t.Setenv("HOME", evalTempDir(t))
	svc := newServiceWithStatePath(filepath.Join(evalTempDir(t), "scarp", "projects.json"))
	t.Cleanup(svc.Close)
	svc.moveToTrash = func(string) error {
		t.Error("the Trash was used")
		return errors.New("unexpected")
	}
	root := filepath.Join(evalTempDir(t), "Scratches")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetScratchesFolder(root, false); err != nil {
		t.Fatal(err)
	}
	return svc, root
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newProject(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(evalTempDir(t), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func scratchesOf(t *testing.T, svc *Service, project string) *ScratchesInfo {
	t.Helper()
	info, err := svc.GetScratches(project)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// Neither "..", an absolute path nor a link may lead any operation out of the scratch folder.
func TestScratchesStayInsideTheirFolder(t *testing.T) {
	svc, root := scratchService(t)
	outside := evalTempDir(t)
	secret := filepath.Join(outside, "secret.txt")
	writeTestFile(t, secret, "secret")
	writeTestFile(t, filepath.Join(root, "in.txt"), "in")
	links := map[string]string{
		"link.txt":    secret,
		"linkdir":     outside,
		"dangling":    filepath.Join(outside, "created.txt"),
		"danglingdir": filepath.Join(outside, "no-such-dir"),
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Skip("no symlinks here")
		}
	}

	files := []string{
		secret, "../" + filepath.Base(outside) + "/secret.txt",
		filepath.Join(root, "link.txt"), filepath.Join(root, "linkdir", "secret.txt"),
		filepath.Join(root, "dangling"), filepath.Join(root, "danglingdir", "x.txt"),
	}
	for _, p := range files {
		if fc, err := svc.ReadFile(ScratchesRoot, p); err == nil {
			t.Errorf("read %s: %q", p, fc.Content)
		}
		if _, err := svc.WriteFile(ScratchesRoot, p, "hacked"); err == nil {
			t.Errorf("wrote %s", p)
		}
	}
	for _, dir := range []string{outside, "..", filepath.Join(root, "linkdir")} {
		if _, err := svc.ListScratches(dir, true); err == nil {
			t.Errorf("listed %s", dir)
		}
		if _, err := svc.CreateScratch(NewScratchRequest{Dir: dir, Name: "a.txt"}); err == nil {
			t.Errorf("created a file in %s", dir)
		}
		if _, err := svc.CreateScratchFolder(dir, "sub"); err == nil {
			t.Errorf("created a folder in %s", dir)
		}
		if _, err := svc.MoveScratch(filepath.Join(root, "in.txt"), dir); err == nil {
			t.Errorf("moved a file to %s", dir)
		}
	}
	for _, p := range []string{secret, filepath.Join(root, "linkdir", "secret.txt"), root, ""} {
		if _, err := svc.MoveScratch(p, ""); err == nil {
			t.Errorf("moved %q", p)
		}
		if err := svc.TrashScratch(p); err == nil {
			t.Errorf("trashed %q", p)
		}
		if _, err := svc.RenameScratch(p, "b.txt"); err == nil {
			t.Errorf("renamed %q", p)
		}
	}
	for _, name := range []string{"../a.txt", "a/b.txt", "..", ".", "", "a\x00b"} {
		if _, err := svc.CreateScratch(NewScratchRequest{Shared: true, Name: name}); err == nil {
			t.Errorf("created %q", name)
		}
	}
	if got := mustRead(t, secret); got != "secret" {
		t.Errorf("the outside file is now %q", got)
	}
	if left, _ := os.ReadDir(outside); len(left) != 1 {
		t.Errorf("files appeared outside: %v", left)
	}
}

// A link among the scratches is trashed itself; what it points to is not touched.
func TestTrashScratchTakesTheLinkNotItsTarget(t *testing.T) {
	svc, root := scratchService(t)
	target := filepath.Join(evalTempDir(t), "keep.txt")
	writeTestFile(t, target, "keep")
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks here")
	}
	var trashed string
	svc.moveToTrash = func(p string) error { trashed = p; return nil }
	if err := svc.TrashScratch(link); err != nil {
		t.Fatal(err)
	}
	if trashed != link {
		t.Fatalf("trashed %s, want the link %s", trashed, link)
	}
}

// Without a working Trash the scratch stays: there is no permanent delete to fall back to.
func TestTrashFailureKeepsTheScratch(t *testing.T) {
	svc, root := scratchService(t)
	p := filepath.Join(root, "dir", "note.md")
	writeTestFile(t, p, "note")
	svc.moveToTrash = func(string) error { return errors.New("no Trash on this disk") }
	for _, target := range []string{p, filepath.Dir(p)} {
		if err := svc.TrashScratch(target); err == nil || !strings.Contains(err.Error(), "no Trash") {
			t.Errorf("error = %v, want the Trash's own", err)
		}
	}
	if mustRead(t, p) != "note" {
		t.Error("the scratch changed")
	}
	// The project tree's delete is permanent and must not reach scratches at all.
	if err := svc.DeletePath(ScratchesRoot, p); err == nil {
		t.Error("DeletePath accepted a scratch")
	}
}

func TestCreateScratchNeverReplacesAFile(t *testing.T) {
	svc, root := scratchService(t)
	writeTestFile(t, filepath.Join(root, "scratch.py"), "mine")
	writeTestFile(t, filepath.Join(root, "scratch_1.py", "dir.txt"), "a folder has the next name")
	entry, err := svc.CreateScratch(NewScratchRequest{Shared: true, Name: "scratch.py", Content: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Name != "scratch_2.py" || mustRead(t, entry.Path) != "new" {
		t.Errorf("created %s", entry.Name)
	}
	if mustRead(t, filepath.Join(root, "scratch.py")) != "mine" {
		t.Error("the existing scratch was replaced")
	}
	writeTestFile(t, filepath.Join(root, ".env"), "A=1")
	if entry, err = svc.CreateScratch(NewScratchRequest{Shared: true, Name: ".env"}); err != nil || entry.Name != ".env_1" {
		t.Errorf("second .env: %+v, %v", entry, err)
	}
}

func TestMoveScratchRefusesToLoseFiles(t *testing.T) {
	svc, root := scratchService(t)
	writeTestFile(t, filepath.Join(root, "a.txt"), "root")
	writeTestFile(t, filepath.Join(root, "P", "a.txt"), "project")
	writeTestFile(t, filepath.Join(root, "P", "deep", "b.txt"), "b")

	if _, err := svc.MoveScratch(filepath.Join(root, "a.txt"), filepath.Join(root, "P")); err == nil {
		t.Error("a move replaced a file")
	}
	if mustRead(t, filepath.Join(root, "P", "a.txt")) != "project" || mustRead(t, filepath.Join(root, "a.txt")) != "root" {
		t.Error("a refused move changed the files")
	}
	for _, dir := range []string{"P", filepath.Join("P", "deep")} {
		if _, err := svc.MoveScratch(filepath.Join(root, "P"), filepath.Join(root, dir)); err == nil {
			t.Errorf("a folder moved into %s inside itself", dir)
		}
	}
	if _, err := svc.RenameScratch(filepath.Join(root, "P", "deep"), "a.txt"); err == nil {
		t.Error("a rename replaced a file")
	}
	entry, err := svc.MoveScratch(filepath.Join(root, "P", "deep"), "")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Path != filepath.Join(root, "deep") || mustRead(t, filepath.Join(root, "deep", "b.txt")) != "b" {
		t.Errorf("moved to %s", entry.Path)
	}
}

// A folder on a disconnected disk must not come back as an empty one, whatever is called.
func TestMissingScratchFolderIsReportedAndNotRecreated(t *testing.T) {
	svc, root := scratchService(t)
	project := newProject(t, "acta")
	if err := os.Rename(root, root+"-away"); err != nil {
		t.Fatal(err)
	}
	info := scratchesOf(t, svc, project)
	if info.Status != scratchesMissing || !strings.Contains(info.Error, "does not exist") {
		t.Errorf("status %s, error %q", info.Status, info.Error)
	}
	if _, err := svc.CreateScratch(NewScratchRequest{ProjectRoot: project, Name: "a.txt"}); err == nil {
		t.Error("a scratch was created")
	}
	if _, err := svc.WriteFile(ScratchesRoot, filepath.Join(root, "a.txt"), "x"); err == nil {
		t.Error("a scratch was saved")
	}
	if _, err := svc.SetScratchesFolder(root, false); err == nil {
		t.Error("a missing folder was accepted")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("the folder came back: %v", err)
	}
	cfg, _ := svc.GetSettings()
	if cfg.ScratchesFolder != root {
		t.Errorf("the setting changed to %q", cfg.ScratchesFolder)
	}
}

func TestScratchesOffAndWithoutAFolder(t *testing.T) {
	t.Setenv("HOME", evalTempDir(t))
	svc := newServiceWithStatePath(filepath.Join(evalTempDir(t), "projects.json"))
	defer svc.Close()
	if got := scratchesOf(t, svc, "").Status; got != scratchesOff {
		t.Errorf("a new install has status %s", got)
	}
	if _, err := svc.PatchSettings(`{"scratchesEnabled":true}`, ""); err != nil {
		t.Fatal(err)
	}
	if got := scratchesOf(t, svc, "").Status; got != scratchesUnset {
		t.Errorf("status without a folder: %s", got)
	}
	if _, err := svc.CreateScratch(NewScratchRequest{Shared: true, Name: "a.txt"}); err == nil {
		t.Error("a scratch was created with no folder chosen")
	}
}

func TestScratchFolderChoice(t *testing.T) {
	svc, root := scratchService(t)
	writeTestFile(t, filepath.Join(root, "old.txt"), "old")
	home, _ := os.UserHomeDir()
	config := filepath.Dir(svc.statePath)
	file := filepath.Join(evalTempDir(t), "file.txt")
	writeTestFile(t, file, "")
	for _, bad := range []string{
		"", "relative", home, "~", filepath.Dir(home), string(filepath.Separator), config,
		filepath.Join(config, "scratches"), file,
	} {
		if _, err := svc.SetScratchesFolder(bad, true); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(config, "scratches")); err == nil {
		t.Error("a refused folder was created")
	}
	cfg, err := svc.SetScratchesFolder("~/Scratches", true)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ScratchesFolder != "~/Scratches" || scratchesOf(t, svc, "").Root != filepath.Join(home, "Scratches") {
		t.Errorf("folder = %q", cfg.ScratchesFolder)
	}
	if mustRead(t, filepath.Join(root, "old.txt")) != "old" {
		t.Error("changing the folder touched the old one")
	}
	if left, _ := os.ReadDir(filepath.Join(home, "Scratches")); len(left) != 0 {
		t.Errorf("Scarp put its own files there: %v", left)
	}
}

func TestProjectScratchesMatchByNameAndAreCreatedOnce(t *testing.T) {
	svc, root := scratchService(t)
	writeTestFile(t, filepath.Join(root, "ACTA", "notes.md"), "")
	acta, other := newProject(t, "acta"), newProject(t, "other")

	info := scratchesOf(t, svc, acta)
	if info.ProjectPath != filepath.Join(root, "ACTA") || info.Bound {
		t.Errorf("acta got %+v", info)
	}
	info = scratchesOf(t, svc, other)
	if info.ProjectPath != "" || info.ProjectFolder != "other" {
		t.Errorf("other got %+v", info)
	}
	if _, err := os.Stat(filepath.Join(root, "other")); err == nil {
		t.Error("looking at a project created its folder")
	}
	entry, err := svc.CreateScratch(NewScratchRequest{ProjectRoot: other, Name: "a.go"})
	if err != nil {
		t.Fatal(err)
	}
	if entry.Path != filepath.Join(root, "other", "a.go") {
		t.Errorf("created %s", entry.Path)
	}
}

// Two projects with one name: the folder stays with the first, until the user says otherwise
// or that project is gone.
func TestProjectsWithTheSameName(t *testing.T) {
	svc, root := scratchService(t)
	first, second := newProject(t, "frontend"), newProject(t, "frontend")
	if _, err := svc.CreateScratch(NewScratchRequest{ProjectRoot: first, Name: "a.ts"}); err != nil {
		t.Fatal(err)
	}
	info := scratchesOf(t, svc, second)
	want := filepath.Base(filepath.Dir(second)) + "-frontend"
	if info.ProjectPath != "" || info.ProjectFolder != want {
		t.Errorf("the second project got %+v, want a new folder %s", info, want)
	}
	info, err := svc.BindScratches(second, "frontend")
	if err != nil {
		t.Fatal(err)
	}
	if info.ProjectPath != filepath.Join(root, "frontend") || !info.Bound {
		t.Errorf("after binding: %+v", info)
	}
	if _, err := svc.BindScratches(second, "../.."); err == nil {
		t.Error("bound a path outside")
	}
	if _, err := svc.BindScratches(second, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(first); err != nil {
		t.Fatal(err)
	}
	if info = scratchesOf(t, svc, second); info.ProjectPath != filepath.Join(root, "frontend") {
		t.Errorf("a deleted project still holds the folder: %+v", info)
	}
}

func TestRenamedProjectFolderStaysBound(t *testing.T) {
	svc, root := scratchService(t)
	project := newProject(t, "acta")
	if _, err := svc.CreateScratch(NewScratchRequest{ProjectRoot: project, Name: "a.txt"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RenameScratch(filepath.Join(root, "acta"), "Notes"); err != nil {
		t.Fatal(err)
	}
	if info := scratchesOf(t, svc, project); info.ProjectPath != filepath.Join(root, "Notes") {
		t.Errorf("after the rename: %+v", info)
	}
}

// Linked worktrees use the main checkout's scratches; a sub-project keeps its own, and it is the
// same one in every worktree.
func TestWorktreesShareScratchesAndSubProjectsHaveTheirOwn(t *testing.T) {
	svc, root := scratchService(t)
	repo := newProject(t, "scarp")
	writeTestFile(t, filepath.Join(repo, "backend", "main.go"), "package main")
	tree := filepath.Join(filepath.Dir(repo), "scarp-feature")
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "x"},
		{"worktree", "add", "-q", tree},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	cases := map[string]string{
		repo: "scarp", tree: "scarp",
		filepath.Join(repo, "backend"): "backend", filepath.Join(tree, "backend"): "backend",
	}
	for project, want := range cases {
		if _, err := svc.CreateScratch(NewScratchRequest{ProjectRoot: project, Name: "a.txt"}); err != nil {
			t.Fatal(err)
		}
		if got := scratchesOf(t, svc, project).ProjectPath; got != filepath.Join(root, want) {
			t.Errorf("%s uses %s, want %s", project, got, want)
		}
	}
	if folders, _ := scratchSubfolders(root); len(folders) != 2 {
		t.Errorf("folders %v, want one per project", folders)
	}
}

func TestRemoteProjectAndFilesTabScratches(t *testing.T) {
	svc, root := scratchService(t)
	if _, err := svc.CreateScratch(NewScratchRequest{ProjectRoot: "ssh://host/srv/app", Name: "a.txt"}); err != nil {
		t.Fatal(err)
	}
	if got := scratchesOf(t, svc, "ssh://host/srv/app/").ProjectPath; got != filepath.Join(root, "app") {
		t.Errorf("remote project uses %s", got)
	}
	if info := scratchesOf(t, svc, LooseFilesRoot); info.Status != scratchesReady || info.ProjectFolder != "" {
		t.Errorf("Files tab: %+v", info)
	}
	if _, err := svc.CreateScratch(NewScratchRequest{ProjectRoot: LooseFilesRoot, Name: "a.txt"}); err == nil {
		t.Error("the Files tab got a project folder")
	}
}

type fakeRecorder struct{ root, rel, content string }

func (r *fakeRecorder) RecordSnapshot(root, rel, content, _ string) error {
	r.root, r.rel, r.content = root, rel, content
	return nil
}

// A scratch opens and saves with no project open, keeps Local History and reports changes made
// by another program.
func TestScratchReadSaveHistoryAndWatch(t *testing.T) {
	svc, root := scratchService(t)
	rec := &fakeRecorder{}
	svc.recorder = rec
	events := make(chan FileChangeEvent, 32)
	svc.setEmitter(func(ev FileChangeEvent) { events <- ev })
	p := filepath.Join(root, "ACTA", "deploy.md")
	writeTestFile(t, p, "v1")

	fc, err := svc.ReadFile(ScratchesRoot, p)
	if err != nil {
		t.Fatal(err)
	}
	if fc.Content != "v1" || fc.Language != "markdown" || !strings.HasSuffix(fc.RelPath, "Scratches/ACTA/deploy.md") {
		t.Errorf("read %+v", fc)
	}
	if _, err := svc.WriteFile(ScratchesRoot, p, "v2"); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, p) != "v2" || *rec != (fakeRecorder{root, "ACTA/deploy.md", "v2"}) {
		t.Errorf("saved %q, recorded %+v", mustRead(t, p), *rec)
	}

	time.Sleep(selfWriteGrace + 50*time.Millisecond)
	if err := os.WriteFile(p, []byte("v3"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.WorkspaceRoot == ScratchesRoot && ev.Path == p {
				return
			}
		case <-deadline:
			t.Fatal("no notice about the outside change")
		}
	}
}
