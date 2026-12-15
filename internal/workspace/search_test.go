package workspace

import (
	"context"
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
	resp, err := svc.SearchInWorkspace(context.Background(), root, "hello", false, false, "", 100)
	if err != nil {
		t.Fatalf("SearchInWorkspace failed: %v", err)
	}
	if resp.TotalMatches != 3 || len(resp.Files) != 2 {
		t.Fatalf("expected 3 matches across 2 files, got %+v", resp)
	}

	// Glob filter (*.go) + case-sensitive
	respGo, err := svc.SearchInWorkspace(context.Background(), root, "Hello", false, true, "*.go", 100)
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

// A search the frontend cancelled (the user typed a newer query) must stop instead of scanning
// the whole project, and answer nothing without an error: Wails reports a cancelled call that
// still fails as an unhandled rejection in the app log.
func TestSearchInWorkspaceStopsWhenCancelled(t *testing.T) {
	root := evalTempDir(t)
	svc := newServiceWithStatePath("")
	defer svc.Close()
	for i := 0; i < 50; i++ {
		name := filepath.Join(root, "f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt")
		if err := os.WriteFile(name, []byte("needle\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.OpenFolder(root); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	resp, err := svc.SearchInWorkspace(ctx, root, "needle", false, false, "", 100)
	if err != nil || resp != nil {
		t.Fatalf("cancelled search: got %+v, %v; want nil, nil", resp, err)
	}
}
