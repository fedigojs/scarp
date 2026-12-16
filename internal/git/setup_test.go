package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// isolatedGitConfig points git's global config at a temp file (so tests never read or write the
// user's ~/.gitconfig) and returns its path.
func isolatedGitConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", p)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return p
}

const testIdentity = "[user]\n\tname = Scarp Tester\n\temail = tester@scarp.dev\n[commit]\n\tgpgsign = false\n"

func plainDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	return dir
}

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The whole first-run path on a monorepo: the suggested .gitignore must keep secrets,
// dependencies and virtual environments (under any name, in any sub-project) out of the first
// commit, which can't be taken back once pushed.
func TestInitMonorepoFirstCommitLeavesOutSecretsAndDependencies(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	dir := plainDir(t)
	writeTree(t, dir, map[string]string{
		".env":                            "SECRET=1\n",
		".env.example":                    "SECRET=\n",
		"api/pyproject.toml":              "[project]\nname='api'\n",
		"api/app.py":                      "print(1)\n",
		"api/env/pyvenv.cfg":              "home = /usr/bin\n",
		"api/env/lib/site.py":             "x = 1\n",
		"api/.env.local":                  "TOKEN=2\n",
		"api/__pycache__/app.cpython.pyc": "x",
		"web/package.json":                "{}\n",
		"web/index.js":                    "1\n",
		"web/node_modules/left/index.js":  "1\n",
	})
	svc := NewService()
	p, err := svc.PreviewInit(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.AlreadyRepo || p.OuterRepo != "" || p.HasGitignore {
		t.Fatalf("unexpected preview: %+v", p)
	}
	for _, s := range []string{"Node.js", "Python"} {
		if !slices.Contains(p.Stacks, s) {
			t.Fatalf("stack %s not detected: %v", s, p.Stacks)
		}
	}
	res, err := svc.InitRepository(dir, InitOptions{Branch: "main", Gitignore: p.Gitignore})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 || !samePath(res.Root, dir) {
		t.Fatalf("init result: %+v", res)
	}
	if _, err := svc.InitialCommit(dir, ""); err != nil {
		t.Fatal(err)
	}
	files := strings.Split(gitT(t, dir, "ls-files"), "\n")
	for _, want := range []string{".env.example", ".gitignore", "api/app.py", "api/pyproject.toml", "web/index.js", "web/package.json"} {
		if !slices.Contains(files, want) {
			t.Errorf("%s missing from the first commit: %v", want, files)
		}
	}
	for _, f := range files {
		if f == ".env" || strings.Contains(f, ".env.local") || strings.Contains(f, "node_modules") ||
			strings.HasPrefix(f, "api/env/") || strings.Contains(f, "__pycache__") {
			t.Errorf("%s must not be committed", f)
		}
	}
	if got := gitT(t, dir, "log", "--format=%s"); got != "Initial commit" {
		t.Fatalf("commit subject %q", got)
	}
}

func TestInitKeepsExistingGitignore(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	dir := plainDir(t)
	writeTree(t, dir, map[string]string{".gitignore": "mine\n", "package.json": "{}"})
	p, _ := NewService().PreviewInit(dir)
	if !p.HasGitignore {
		t.Fatal("existing .gitignore not reported")
	}
	res, err := NewService().InitRepository(dir, InitOptions{Gitignore: p.Gitignore})
	if err != nil {
		t.Fatal(err)
	}
	assertFile(t, dir, ".gitignore", "mine\n")
	if len(res.Warnings) != 1 {
		t.Fatalf("expected a warning about the kept .gitignore: %v", res.Warnings)
	}
}

func TestInitRefusesExistingAndNestedRepositories(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	svc := NewService()
	repo := initTestRepo(t)
	if _, err := svc.InitRepository(repo, InitOptions{}); err == nil {
		t.Fatal("init in an existing repository must be refused")
	}
	sub := filepath.Join(repo, "service")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	p, _ := svc.PreviewInit(sub)
	if !samePath(p.OuterRepo, repo) {
		t.Fatalf("outer repository not reported: %+v", p)
	}
	if _, err := svc.InitRepository(sub, InitOptions{}); err == nil {
		t.Fatal("a nested repository must need AllowNested")
	}
	if _, err := os.Stat(filepath.Join(sub, ".git")); !os.IsNotExist(err) {
		t.Fatal("refused init still created .git")
	}
	res, err := svc.InitRepository(sub, InitOptions{AllowNested: true})
	if err != nil {
		t.Fatal(err)
	}
	if !samePath(res.Root, sub) {
		t.Fatalf("nested root %q", res.Root)
	}
}

// The branch is the one chosen in the dialog, whatever init.defaultBranch says, and the remote
// is added; option-like values never reach git as options.
func TestInitBranchRemoteAndIdentity(t *testing.T) {
	global := isolatedGitConfig(t, "[init]\n\tdefaultBranch = master\n")
	svc := NewService()
	dir := plainDir(t)
	p, _ := svc.PreviewInit(dir)
	if p.DefaultBranch != "master" || p.UserName != "" {
		t.Fatalf("preview: %+v", p)
	}
	if _, err := svc.InitRepository(dir, InitOptions{Branch: "--orphan"}); err == nil {
		t.Fatal("option-like branch accepted")
	}
	if _, err := svc.InitRepository(dir, InitOptions{Branch: "main", RemoteURL: "-uhack"}); err == nil {
		t.Fatal("option-like remote URL accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		t.Fatal("refused init still created .git")
	}
	res, err := svc.InitRepository(dir, InitOptions{
		Branch: "trunk", RemoteURL: "https://example.com/a/b.git",
		UserName: "Repo Author", UserEmail: "repo@example.com",
	})
	if err != nil || len(res.Warnings) != 0 {
		t.Fatalf("init: %v %+v", err, res)
	}
	if got := gitT(t, dir, "symbolic-ref", "--short", "HEAD"); got != "trunk" {
		t.Fatalf("branch %q", got)
	}
	if got := gitT(t, dir, "remote", "get-url", "origin"); got != "https://example.com/a/b.git" {
		t.Fatalf("remote %q", got)
	}
	if got := gitT(t, dir, "config", "--local", "user.email"); got != "repo@example.com" {
		t.Fatalf("repo identity %q", got)
	}
	if b, _ := os.ReadFile(global); strings.Contains(string(b), "repo@example.com") {
		t.Fatal("repository identity leaked into the global config")
	}

	other := plainDir(t)
	if _, err := svc.InitRepository(other, InitOptions{UserName: "Everywhere", UserEmail: "all@example.com", IdentityGlobal: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(global); !strings.Contains(string(b), "all@example.com") {
		t.Fatalf("global identity not saved: %s", b)
	}
}

func TestInitialCommitGuards(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	svc := NewService()

	repo := initTestRepo(t)
	commitFile(t, repo, "a.txt", "a", "first")
	writeFile(t, repo, "b.txt", "b")
	if _, err := svc.InitialCommit(repo, "x"); err == nil {
		t.Fatal("InitialCommit must refuse a repository with commits (it would commit everything)")
	}

	dir := plainDir(t)
	writeTree(t, dir, map[string]string{"small.txt": "ok"})
	big := filepath.Join(dir, "dump.bin")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(initialCommitMaxFileSize + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := svc.InitRepository(dir, InitOptions{}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.InitialCommit(dir, "")
	if err == nil || !strings.Contains(err.Error(), "dump.bin") {
		t.Fatalf("large file not refused by name: %v", err)
	}
	if staged := gitT(t, dir, "ls-files"); staged != "" {
		t.Fatalf("refused commit left files staged: %q", staged)
	}
}

func TestFindRepositoriesInMonorepo(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	svc := NewService()
	dir := plainDir(t)
	writeTree(t, dir, map[string]string{
		"README.md":                         "x",
		"web/node_modules/pkg/package.json": "{}",
		"tools/deep/a/b/c/x.txt":            "x",
	})
	for _, rel := range []string{"api", "web", "web/node_modules/pkg", "libs/shared"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		gitT(t, p, "init", "-q")
	}
	got, err := svc.FindRepositories(dir)
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, r := range got {
		rels = append(rels, r.Rel)
	}
	if want := []string{"api", "libs/shared", "web"}; !slices.Equal(rels, want) {
		t.Fatalf("repositories %v, want %v (dependencies must be skipped)", rels, want)
	}

	// The project folder is a repository itself: it comes first, named after the folder.
	gitT(t, dir, "init", "-q")
	got, _ = svc.FindRepositories(dir)
	if len(got) != 4 || got[0].Rel != "" || got[0].Name != filepath.Base(dir) {
		t.Fatalf("with a root repository: %+v", got)
	}
}

func TestStatusHasRemote(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	svc := NewService()
	repo := initTestRepo(t)
	st, err := svc.GetStatus(repo)
	if err != nil || st.HasRemote {
		t.Fatalf("no remote yet: %v %+v", err, st)
	}
	gitT(t, repo, "remote", "add", "origin", "https://example.com/x.git")
	st, _ = svc.GetStatus(repo)
	if !st.HasRemote {
		t.Fatal("remote not reported")
	}
}

func TestTestRemote(t *testing.T) {
	isolatedGitConfig(t, testIdentity)
	svc := NewService()
	repo := initTestRepo(t)
	bare := plainDir(t)
	gitT(t, bare, "init", "-q", "--bare")
	res, err := svc.TestRemote(repo, bare)
	if err != nil || !res.OK || !res.Empty {
		t.Fatalf("empty bare remote: %v %+v", err, res)
	}
	commitFile(t, repo, "a.txt", "a", "first")
	gitT(t, repo, "remote", "add", "origin", bare)
	gitT(t, repo, "push", "-q", "origin", "HEAD:refs/heads/main")
	res, _ = svc.TestRemote(repo, "origin")
	if !res.OK || res.Branches != 1 {
		t.Fatalf("remote with a branch: %+v", res)
	}
	res, _ = svc.TestRemote(repo, filepath.Join(bare, "missing"))
	if res.OK || res.Error == "" {
		t.Fatalf("missing remote reported reachable: %+v", res)
	}
	if _, err := svc.TestRemote(repo, "--upload-pack=touch /tmp/x"); err == nil {
		t.Fatal("option-like remote accepted")
	}
}
