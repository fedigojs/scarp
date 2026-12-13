package pyenv

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

// A monorepo: each sub-project must get its own .venv, a folder without one the root's, and
// nothing above the workspace root may leak in.
func TestFindVenvMonorepo(t *testing.T) {
	outer := t.TempDir()
	write(t, filepath.Join(outer, ".venv", "bin", "python"), "", 0o755) // above the project
	root := filepath.Join(outer, "repo")
	write(t, filepath.Join(root, ".venv", "bin", "python"), "", 0o755)
	write(t, filepath.Join(root, "backend", ".venv", "bin", "python"), "", 0o755)
	_ = os.MkdirAll(filepath.Join(root, "backend", "src", "app"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "docs"), 0o755)

	if got := FindVenv(filepath.Join(root, "backend", "src", "app"), root); got != filepath.Join(root, "backend", ".venv") {
		t.Fatalf("nested folder: %q", got)
	}
	if got := FindVenv(filepath.Join(root, "docs"), root); got != filepath.Join(root, ".venv") {
		t.Fatalf("folder without its own venv: %q", got)
	}
	_ = os.RemoveAll(filepath.Join(root, ".venv"))
	if got := FindVenv(filepath.Join(root, "docs"), root); got != "" {
		t.Fatalf("a venv above the workspace root must not be used, got %q", got)
	}
}

// A venv folder whose python is missing or not executable (half-deleted, wrong platform) is
// not a virtualenv.
func TestFindVenvIgnoresBrokenVenv(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "sub", ".venv", "bin", "python"), "", 0o644)
	write(t, filepath.Join(root, "venv", "bin", "python"), "", 0o755)
	if got := FindVenv(filepath.Join(root, "sub"), root); got != filepath.Join(root, "venv") {
		t.Fatalf("got %q", got)
	}
}

// Poetry keeps environments outside the project under a name derived from the package name
// and a hash of the project path. The expected name was computed with Poetry's algorithm
// (urlsafe base64 of sha256 of the path, first 8 chars).
func TestPoetryEnvOutsideProject(t *testing.T) {
	if got := poetryEnvPrefix("My_App.core", "/Users/igor/dev/my app"); got != "my-app-core-3ApTXNO8-py" {
		t.Fatalf("prefix %q", got)
	}

	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	proj := filepath.Join(root, "svc")
	write(t, filepath.Join(proj, "pyproject.toml"), "[project]\nname = \"other\"\n\n[tool.poetry]\nname = \"Svc_API\"\n", 0o644)
	write(t, filepath.Join(proj, "poetry.lock"), "", 0o644)
	cache := t.TempDir()
	t.Setenv("POETRY_VIRTUALENVS_PATH", cache)
	t.Setenv("POETRY_CACHE_DIR", "")
	prefix := poetryEnvPrefix("Svc_API", proj)
	write(t, filepath.Join(cache, prefix+"3.11", "bin", "python"), "", 0o755)
	write(t, filepath.Join(cache, prefix+"3.12", "bin", "python"), "", 0o755)
	write(t, filepath.Join(cache, "svc-api-XXXXXXXX-py3.13", "bin", "python"), "", 0o755) // another clone

	want := filepath.Join(cache, prefix+"3.12", "bin", "python")
	if got := ProjectPython(filepath.Join(proj, "pkg"), root); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// An in-project .venv wins over the cache.
	write(t, filepath.Join(proj, ".venv", "bin", "python"), "", 0o755)
	if got := ProjectPython(proj, root); got != filepath.Join(proj, ".venv", "bin", "python") {
		t.Fatalf("in-project venv: %q", got)
	}
}

func TestPyenvPinnedVersion(t *testing.T) {
	root := t.TempDir()
	pr := t.TempDir()
	t.Setenv("PYENV_ROOT", pr)
	write(t, filepath.Join(root, "api", ".python-version"), "# pinned\n3.12.4\n", 0o644)
	write(t, filepath.Join(pr, "versions", "3.12.4", "bin", "python"), "", 0o755)
	if got := ProjectPython(filepath.Join(root, "api"), root); got != filepath.Join(pr, "versions", "3.12.4", "bin", "python") {
		t.Fatalf("got %q", got)
	}
	write(t, filepath.Join(root, "evil", ".python-version"), "../../../usr\n", 0o644)
	if got := ProjectPython(filepath.Join(root, "evil"), root); got != "" {
		t.Fatalf("a path in .python-version must be ignored, got %q", got)
	}
}

func TestDetectOrderAndVersion(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".venv", "bin", "python"), "", 0o755)
	write(t, filepath.Join(root, ".venv", "pyvenv.cfg"), "home = /x\nversion = 3.13\nversion_info = 3.13.6\n", 0o644)
	write(t, filepath.Join(root, "api", "venv", "bin", "python"), "", 0o755)
	got := Detect(filepath.Join(root, "api"), root)
	if len(got) < 2 || got[0].Path != filepath.Join(root, "api", "venv", "bin", "python") || got[1].Version != "3.13.6" {
		t.Fatalf("got %+v", got)
	}
}
