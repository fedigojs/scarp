package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"scarp/internal/gitaccounts"
)

// Setting up Git for a project that has none yet: git init with a starter .gitignore, the
// author name/email, a remote, and the first commit. Also finds the repositories of a monorepo
// whose sub-projects each have their own.

// InitPreview is what the Initialize Git dialog shows before anything is written.
type InitPreview struct {
	Dir string `json:"dir"`
	// AlreadyRepo: dir is the top folder of a repository already.
	AlreadyRepo bool `json:"alreadyRepo"`
	// OuterRepo: dir sits inside this repository; a new one would be nested in it.
	OuterRepo string `json:"outerRepo"`
	// NestedRepos: repositories inside dir (relative paths), e.g. sub-projects of a monorepo.
	NestedRepos   []string `json:"nestedRepos"`
	HasGitignore  bool     `json:"hasGitignore"`
	Gitignore     string   `json:"gitignore"` // suggested content when there is none
	Stacks        []string `json:"stacks"`    // detected: Go, Node.js, Python, Rust, Java
	DefaultBranch string   `json:"defaultBranch"`
	UserName      string   `json:"userName"` // the author git would use now ("" when unset)
	UserEmail     string   `json:"userEmail"`
	// IsHome: dir is the user's home folder (never suggest putting it under Git).
	IsHome bool `json:"isHome"`
}

// InitOptions are the choices made in the Initialize Git dialog.
type InitOptions struct {
	Branch string `json:"branch"`
	// Gitignore is written as .gitignore when the folder has none ("" = don't create one).
	Gitignore string `json:"gitignore"`
	UserName  string `json:"userName"`
	UserEmail string `json:"userEmail"`
	// IdentityGlobal saves the name/email for all repositories (git config --global).
	IdentityGlobal bool   `json:"identityGlobal"`
	RemoteName     string `json:"remoteName"`
	RemoteURL      string `json:"remoteURL"`
	// AllowNested must be set to create a repository inside another one.
	AllowNested bool `json:"allowNested"`
}

// InitResult is the new repository; Warnings list the steps after git init that failed (the
// repository exists anyway).
type InitResult struct {
	Root     string   `json:"root"`
	Warnings []string `json:"warnings"`
}

// RepoLocation is one repository of a project: the project folder's own or a sub-project's.
type RepoLocation struct {
	Root string `json:"root"`
	// Rel is the path from the project folder ("" for the repository containing the project).
	Rel string `json:"rel"`
	// Name is what the UI shows: the project name for Rel "", else Rel.
	Name string `json:"name"`
}

const (
	scanMaxDepth   = 4
	scanMaxEntries = 50_000
)

// scanSkipDirs are never walked when looking for sub-projects and repositories.
var scanSkipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"out": true, "coverage": true, "__pycache__": true, "site-packages": true,
	"bower_components": true, "jspm_packages": true, "Pods": true, "DerivedData": true,
}

type projectScan struct {
	repos  []string // relative paths of folders holding a .git (dir or file), not dir itself
	venvs  []string // relative paths of Python virtual environments
	stacks map[string]bool
}

var stackMarkers = map[string]string{
	"go.mod": "Go", "package.json": "Node.js", "Cargo.toml": "Rust",
	"pyproject.toml": "Python", "setup.py": "Python", "setup.cfg": "Python", "Pipfile": "Python",
	"requirements.txt": "Python", "manage.py": "Python",
	"pom.xml": "Java", "build.gradle": "Gradle", "build.gradle.kts": "Gradle",
}

// scanProject walks dir (a few levels deep, skipping dependencies and build output) for
// sub-project markers, virtual environments and nested repositories.
func scanProject(dir string) projectScan {
	res := projectScan{stacks: map[string]bool{}}
	root := filepath.Clean(dir)
	entries := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err
			}
			return nil
		}
		entries++
		if entries > scanMaxEntries {
			return fs.SkipAll
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if !d.IsDir() {
			if s, ok := stackMarkers[d.Name()]; ok {
				res.stacks[s] = true
			} else if strings.HasPrefix(d.Name(), "requirements") && strings.HasSuffix(d.Name(), ".txt") {
				res.stacks["Python"] = true
			}
			return nil
		}
		if path == root {
			return nil
		}
		name := d.Name()
		if name == ".git" {
			return fs.SkipDir
		}
		if fileExists(filepath.Join(path, "pyvenv.cfg")) {
			res.venvs = append(res.venvs, rel)
			return fs.SkipDir
		}
		if scanSkipDirs[name] || strings.HasPrefix(name, ".") {
			return fs.SkipDir
		}
		// A sub-project with its own repository (.git is a file for worktrees and submodules).
		if _, err := os.Lstat(filepath.Join(path, ".git")); err == nil {
			res.repos = append(res.repos, rel)
		}
		if strings.Count(rel, "/") >= scanMaxDepth-1 {
			return fs.SkipDir
		}
		return nil
	})
	sort.Strings(res.repos)
	res.repos = slices.Compact(res.repos)
	sort.Strings(res.venvs)
	return res
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// stackOrder is the order of the sections in a generated .gitignore.
var stackOrder = []string{"Go", "Node.js", "Python", "Rust", "Java", "Gradle"}

// suggestGitignore builds a starter .gitignore from what the project contains. Patterns have no
// leading slash so they cover every sub-project of a monorepo. Secrets (.env) and dependency
// folders are always left out: committing them is the mistake that can't be taken back once
// pushed.
func suggestGitignore(sc projectScan) (string, []string) {
	var b strings.Builder
	b.WriteString("# OS files\n.DS_Store\nThumbs.db\n\n")
	b.WriteString("# Local secrets\n.env\n.env.*\n!.env.example\n!.env.sample\n\n")
	var stacks []string
	for _, s := range stackOrder {
		if !sc.stacks[s] {
			continue
		}
		stacks = append(stacks, s)
		switch s {
		case "Go":
			b.WriteString("# Go\n*.test\n*.prof\n\n")
		case "Node.js":
			b.WriteString("# Node.js\nnode_modules/\nnpm-debug.log*\nyarn-debug.log*\nyarn-error.log*\n.pnpm-store/\n\n")
		case "Python":
			b.WriteString("# Python\n__pycache__/\n*.py[cod]\n.venv/\nvenv/\n*.egg-info/\n.pytest_cache/\n.mypy_cache/\n.ruff_cache/\n\n")
		case "Rust":
			b.WriteString("# Rust\ntarget/\n\n")
		case "Java":
			if !strings.Contains(b.String(), "\ntarget/\n") {
				b.WriteString("# Java\ntarget/\n\n")
			}
		case "Gradle":
			b.WriteString("# Gradle\n.gradle/\nbuild/\n\n")
		}
	}
	// Virtual environments under other names (env/, .py312/...) wherever they are.
	var extra []string
	for _, v := range sc.venvs {
		base := filepath.Base(v)
		if base == ".venv" || base == "venv" {
			continue
		}
		extra = append(extra, "/"+v+"/")
	}
	if len(extra) > 0 {
		if !sc.stacks["Python"] {
			stacks = append(stacks, "Python")
		}
		b.WriteString("# Virtual environments\n" + strings.Join(extra, "\n") + "\n\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n", stacks
}

// gitConfigValue reads a config value as git would use it in dir ("" when unset).
func gitConfigValue(dir, key string) string {
	out, _, err := runGit(dir, "", "config", "--get", key)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// PreviewInit reports what Initialize Git would do in dir, without changing anything.
func (s *Service) PreviewInit(dir string) (*InitPreview, error) {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("folder not found: %s", dir)
	}
	p := &InitPreview{Dir: dir, NestedRepos: []string{}, Stacks: []string{}}
	if top, ok := resolveGitRoot(dir); ok {
		if samePath(top, dir) {
			p.AlreadyRepo = true
		} else {
			p.OuterRepo = top
		}
	}
	sc := scanProject(dir)
	p.NestedRepos = append(p.NestedRepos, sc.repos...)
	p.HasGitignore = fileExists(filepath.Join(dir, ".gitignore"))
	p.Gitignore, p.Stacks = suggestGitignore(sc)
	if p.Stacks == nil {
		p.Stacks = []string{}
	}
	p.DefaultBranch = gitConfigValue(dir, "init.defaultBranch")
	if p.DefaultBranch == "" {
		p.DefaultBranch = "main"
	}
	p.UserName = gitConfigValue(dir, "user.name")
	p.UserEmail = gitConfigValue(dir, "user.email")
	if home, err := os.UserHomeDir(); err == nil && samePath(home, dir) {
		p.IsHome = true
	}
	return p, nil
}

// InitRepository runs git init in dir and the setup chosen in the dialog. It refuses a folder
// that already is a repository, and one inside another repository unless AllowNested is set.
func (s *Service) InitRepository(dir string, opts InitOptions) (*InitResult, error) {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("folder not found: %s", dir)
	}
	if top, ok := resolveGitRoot(dir); ok {
		if samePath(top, dir) {
			return nil, errors.New("this folder is already a Git repository")
		}
		if !opts.AllowNested {
			return nil, fmt.Errorf("this folder is inside the Git repository at %s", top)
		}
	}
	branch := strings.TrimSpace(opts.Branch)
	if branch == "" {
		branch = "main"
	}
	if err := rejectOptionLikeArgs(branch, opts.RemoteName, opts.RemoteURL); err != nil {
		return nil, err
	}
	if _, err := runGitOK(dir, "check-ref-format", "--branch", branch); err != nil {
		return nil, fmt.Errorf("invalid branch name %q", branch)
	}
	remoteName := strings.TrimSpace(opts.RemoteName)
	remoteURL := strings.TrimSpace(opts.RemoteURL)
	if remoteURL != "" && remoteName == "" {
		remoteName = "origin"
	}
	if remoteURL != "" {
		if _, err := runGitOK(dir, "check-ref-format", "refs/remotes/"+remoteName+"/x"); err != nil {
			return nil, fmt.Errorf("invalid remote name %q", remoteName)
		}
	}

	if _, err := runGitOK(dir, "init", "-q"); err != nil {
		return nil, err
	}
	// The repository location changed for dir (and maybe for folders under it).
	gitaccounts.ForgetTopLevels()
	res := &InitResult{Root: dir, Warnings: []string{}}
	if top, ok := resolveGitRoot(dir); ok {
		res.Root = top
	}
	// Set on HEAD (not `init -b`) so it works with every git version.
	if _, err := runGitOK(dir, "symbolic-ref", "HEAD", "refs/heads/"+branch); err != nil {
		res.Warnings = append(res.Warnings, "Could not name the branch "+branch+": "+err.Error())
	}
	if gi := opts.Gitignore; strings.TrimSpace(gi) != "" {
		if !strings.HasSuffix(gi, "\n") {
			gi += "\n"
		}
		// O_EXCL: an existing .gitignore is never replaced.
		f, err := os.OpenFile(filepath.Join(dir, ".gitignore"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		switch {
		case errors.Is(err, fs.ErrExist):
			res.Warnings = append(res.Warnings, "A .gitignore already exists, so it was kept as it is.")
		case err != nil:
			res.Warnings = append(res.Warnings, "Could not create .gitignore: "+err.Error())
		default:
			_, werr := f.WriteString(gi)
			if cerr := f.Close(); werr == nil {
				werr = cerr
			}
			if werr != nil {
				res.Warnings = append(res.Warnings, "Could not write .gitignore: "+werr.Error())
			}
		}
	}
	if w := setIdentity(dir, opts); w != "" {
		res.Warnings = append(res.Warnings, w)
	}
	if remoteURL != "" {
		if _, err := runGitOK(dir, "remote", "add", remoteName, remoteURL); err != nil {
			res.Warnings = append(res.Warnings, "Could not add the remote: "+err.Error())
		}
	}
	return res, nil
}

func setIdentity(dir string, opts InitOptions) string {
	name := strings.TrimSpace(opts.UserName)
	email := strings.TrimSpace(opts.UserEmail)
	if name == "" && email == "" {
		return ""
	}
	scope := []string{"config"}
	if opts.IdentityGlobal {
		scope = append(scope, "--global")
	}
	for _, kv := range [][2]string{{"user.name", name}, {"user.email", email}} {
		if kv[1] == "" {
			continue
		}
		if _, err := runGitOK(dir, append(scope, kv[0], kv[1])...); err != nil {
			return "Could not save the author " + kv[0] + ": " + err.Error()
		}
	}
	return ""
}

const (
	// initialCommitMaxFiles: more files than this in a first commit almost always means a
	// dependency or build folder that .gitignore misses.
	initialCommitMaxFiles = 20_000
	// initialCommitMaxFileSize: GitHub refuses files over 100 MB; past 50 MB it warns.
	initialCommitMaxFileSize = 50 << 20
)

// InitialCommit commits every file that isn't ignored as the repository's first commit. It
// refuses a repository that already has commits, and stops before committing when the files
// look like a mistake (too many, or too large to push), naming them so .gitignore can be fixed.
func (s *Service) InitialCommit(repoRoot, message string) (string, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return "", errors.New("not a git repository")
	}
	if _, _, err := runGit(root, "", "rev-parse", "--verify", "-q", "HEAD"); err == nil {
		return "", errors.New("this repository already has commits")
	}
	message = strings.TrimSpace(message)
	if message == "" {
		message = "Initial commit"
	}
	out, err := runGitOK(root, "ls-files", "-z", "--others", "--cached", "--exclude-standard")
	if err != nil {
		return "", err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return "", errors.New("there are no files to commit")
	}
	if len(files) > initialCommitMaxFiles {
		return "", fmt.Errorf("%d files would be committed: probably a dependency or build folder is not in .gitignore (largest folders: %s)",
			len(files), strings.Join(topFolders(files, 3), ", "))
	}
	var large []string
	for _, f := range files {
		if st, err := os.Lstat(filepath.Join(root, filepath.FromSlash(f))); err == nil && st.Mode().IsRegular() && st.Size() > initialCommitMaxFileSize {
			large = append(large, fmt.Sprintf("%s (%d MB)", f, st.Size()>>20))
		}
	}
	if len(large) > 0 {
		return "", fmt.Errorf("files over 50 MB can't be pushed to most hosts; add them to .gitignore first: %s", strings.Join(large, ", "))
	}
	if _, err := runGitOK(root, "add", "-A"); err != nil {
		return "", err
	}
	if _, err := runGitOK(root, "commit", "-q", "-m", message); err != nil {
		return "", err
	}
	return fmt.Sprintf("Committed %d files", len(files)), nil
}

// topFolders names the n top-level folders holding the most files.
func topFolders(files []string, n int) []string {
	counts := map[string]int{}
	for _, f := range files {
		top, _, found := strings.Cut(f, "/")
		if !found {
			continue
		}
		counts[top+"/"]++
	}
	names := make([]string, 0, len(counts))
	for k := range counts {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	if len(names) > n {
		names = names[:n]
	}
	out := make([]string, len(names))
	for i, k := range names {
		out[i] = fmt.Sprintf("%s %d", k, counts[k])
	}
	return out
}

// RemoteTest is the result of Test Connection for a remote.
type RemoteTest struct {
	OK       bool   `json:"ok"`
	Branches int    `json:"branches"`
	Empty    bool   `json:"empty"` // reachable, but has no branches yet (new repository)
	Error    string `json:"error"`
}

const remoteTestTimeout = 30 * time.Second

// TestRemote checks that a remote (by name or URL) is reachable with the project's credentials.
func (s *Service) TestRemote(repoRoot, remote string) (*RemoteTest, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return nil, errors.New("remote name or URL is required")
	}
	if err := rejectOptionLikeArgs(remote); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteTestTimeout)
	defer cancel()
	out, errOut, err := runGitCtx(ctx, root, "", []string{"GIT_TERMINAL_PROMPT=0"}, "ls-remote", "--heads", remote)
	if err != nil {
		msg := strings.TrimSpace(errOut)
		if msg == "" {
			msg = err.Error()
		}
		return &RemoteTest{Error: msg}, nil
	}
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return &RemoteTest{OK: true, Branches: n, Empty: n == 0}, nil
}

// FindRepositories lists the repositories of a project: the one containing the project folder
// (if any) and those of its sub-projects, so a monorepo whose parts each have their own
// repository can work with all of them.
func (s *Service) FindRepositories(projectRoot string) ([]RepoLocation, error) {
	dir := filepath.Clean(strings.TrimSpace(projectRoot))
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("folder not found: %s", dir)
	}
	name := filepath.Base(dir)
	res := []RepoLocation{}
	if top, ok := resolveGitRoot(dir); ok {
		res = append(res, RepoLocation{Root: top, Rel: "", Name: name})
	}
	for _, rel := range scanProject(dir).repos {
		if rel == "" || rel == "." {
			continue
		}
		sub := filepath.Join(dir, filepath.FromSlash(rel))
		top, ok := resolveGitRoot(sub)
		if !ok || !samePath(top, sub) {
			continue // a stray or broken .git
		}
		res = append(res, RepoLocation{Root: sub, Rel: rel, Name: rel})
	}
	return res, nil
}
