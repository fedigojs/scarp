package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSearchAndReplaceInWorkspace(t *testing.T) {
	root := evalTempDir(t)
	svc := newServiceWithStatePath("")
	defer svc.Close()

	if err := os.WriteFile(filepath.Join(root, "alpha.go"), []byte("package main\n\nfunc HelloWorld() {}\nfunc helloAgain() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "beta.ts"), []byte("export const hello = 'world';\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenFolder(root); err != nil {
		t.Fatal(err)
	}

	// Case-insensitive search across all files
	resp, err := svc.SearchInWorkspace(root, "hello", false, false, "", 100)
	if err != nil {
		t.Fatalf("SearchInWorkspace failed: %v", err)
	}
	if resp.TotalMatches != 3 || len(resp.Files) != 2 {
		t.Fatalf("expected 3 matches across 2 files, got %+v", resp)
	}

	// Glob filter (*.go) + case-sensitive
	respGo, err := svc.SearchInWorkspace(root, "Hello", false, true, "*.go", 100)
	if err != nil {
		t.Fatal(err)
	}
	if respGo.TotalMatches != 1 || respGo.Files[0].Name != "alpha.go" {
		t.Fatalf("unexpected filtered search result: %+v", respGo)
	}

	// Replace across alpha.go
	rep, err := svc.ReplaceInWorkspace(root, "HelloWorld", "GreetWorld", false, true, []string{"alpha.go"})
	if err != nil {
		t.Fatalf("ReplaceInWorkspace failed: %v", err)
	}
	if rep.FilesChanged != 1 || rep.Replacements != 1 {
		t.Fatalf("unexpected replace result: %+v", rep)
	}

	fc, err := svc.ReadFile(root, "alpha.go")
	if err != nil {
		t.Fatal(err)
	}
	if fc.Content != "package main\n\nfunc GreetWorld() {}\nfunc helloAgain() {}\n" {
		t.Fatalf("unexpected content after replace: %q", fc.Content)
	}
}
