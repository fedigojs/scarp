package tools

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDetectProjectLanguagesInMonorepo(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{
		"backend/pyproject.toml",
		"services/ai/requirements.txt",
		"web/package.json",
		"web/tsconfig.json",
		"web/node_modules/x/go.mod", // skipped folder
		"a/b/c/Cargo.toml",          // too deep
		"go.mod",
	} {
		p := filepath.Join(root, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string][]string{}
	for _, l := range DetectProjectLanguages(root) {
		got[l.Language] = l.Folders
	}
	if !slices.Equal(got["python"], []string{"backend", "services/ai"}) {
		t.Fatalf("python = %v", got["python"])
	}
	if !slices.Equal(got["go"], []string{"."}) || got["rust"] != nil {
		t.Fatalf("go = %v, rust = %v", got["go"], got["rust"])
	}
	if !slices.Equal(got["typescript"], []string{"web"}) {
		t.Fatalf("typescript = %v", got["typescript"])
	}

	installed := map[string]bool{"go-lsp": true}
	tools := projectTools(DetectProjectLanguages(root), func(sp toolSpec) ToolInfo {
		return ToolInfo{ID: sp.id, Installed: installed[sp.id]}
	})
	status := map[string]bool{}
	for _, pt := range tools {
		status[pt.Tool.ID] = pt.Tool.Installed
	}
	for _, want := range []string{
		"go-lsp", "go-format", "go-debug", "python-lsp", "python-format", "python-debug",
		"ts-lsp", "prettier",
	} {
		if _, ok := status[want]; !ok {
			t.Fatalf("missing %s in %v", want, status)
		}
	}
	if !status["go-lsp"] || status["ts-lsp"] {
		t.Fatalf("wrong install status in %v", status)
	}
	if _, ok := status["rust-lsp"]; ok {
		t.Fatalf("rust-lsp listed for a project without Rust: %v", status)
	}
}
