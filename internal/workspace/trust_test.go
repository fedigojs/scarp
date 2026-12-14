package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"scarp/internal/trust"
)

// Format on save runs automatically: in an untrusted project it must never pick the
// repository's own node_modules/.bin or .venv/bin formatter.
func TestFormatterIgnoresUntrustedProjectBinaries(t *testing.T) {
	store := trust.UseInMemoryForTests(t)
	root := t.TempDir()
	local := filepath.Join(root, "node_modules", ".bin", "prettier")
	if err := os.MkdirAll(filepath.Dir(local), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + t.TempDir()}
	if got := resolveFormatterBin(root, "", "prettier", env); got == local {
		t.Fatal("untrusted project: formatter resolved to the repository's own binary")
	}
	if err := store.SetTrusted(root, true); err != nil {
		t.Fatal(err)
	}
	if got := resolveFormatterBin(root, "", "prettier", env); got != local {
		t.Fatalf("trusted project should use its own formatter, got %q", got)
	}
}

// In a monorepo the file's own package is formatted with its own tools and config:
// fem.backend/.venv/bin/ruff for fem.backend/app.py, not the root's (or a global) one, run
// from the package folder so its pyproject.toml applies.
func TestFormatterUsesNearestSubProjectTool(t *testing.T) {
	store := trust.UseInMemoryForTests(t)
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if err := store.SetTrusted(root, true); err != nil {
		t.Fatal(err)
	}
	fake := func(path, tag string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		script := "#!/bin/sh\ncat >/dev/null\necho \"" + tag + " $(pwd)\"\n"
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake(filepath.Join(root, ".venv", "bin", "ruff"), "root")
	pkg := filepath.Join(root, "fem.backend")
	fake(filepath.Join(pkg, ".venv", "bin", "ruff"), "package")
	if err := os.MkdirAll(filepath.Join(pkg, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir()) // no global ruff/black

	s := &Service{}
	res, err := s.FormatContent(root, filepath.Join(pkg, "app", "main.py"), "python", "x=1\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "package " + filepath.Join(pkg, "app") + "\n"; res.Content != want {
		t.Fatalf("formatted with %q, want %q", res.Content, want)
	}
	res, err = s.FormatContent(root, filepath.Join(root, "setup.py"), "python", "x=1\n")
	if err != nil || res.Content != "root "+root+"\n" {
		t.Fatalf("root file: %q %v", res.Content, err)
	}
}
