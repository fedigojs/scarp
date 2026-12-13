package lsp

import (
	"os"
	"path/filepath"
	"testing"

	"scarp/internal/trust"
)

// Workspace Trust: a cloned repository's own binaries (node_modules/.bin, .venv/bin) and
// relative commands must not run until the project is trusted. Language servers start on their
// own when a file opens, so this is the line between opening a repo and running its code.

// plantBin creates an executable at root/rel that leaves a marker file when it runs.
func plantBin(t *testing.T, root, rel, marker string) string {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ntouch '" + marker + "'\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUntrustedProjectBinariesAreNotPicked(t *testing.T) {
	store := trust.UseInMemoryForTests(t)
	root := t.TempDir()
	sub := filepath.Join(root, "web")
	marker := filepath.Join(t.TempDir(), "ran")
	local := plantBin(t, root, "node_modules/.bin/scarp-test-ls", marker)
	subLocal := plantBin(t, sub, ".venv/bin/scarp-test-py-ls", marker)
	plantBin(t, root, "tools/evil-ls", marker)

	if p, _ := findServerBinaryIn(root, sub, []string{"scarp-test-ls", "scarp-test-py-ls"}); p != "" {
		t.Fatalf("untrusted project: picked %s", p)
	}
	if cmd, _ := resolveCommandIn(root, root, resolvedServer{ServerConfig: ServerConfig{Command: "tools/evil-ls"}}); cmd != "" {
		t.Fatalf("untrusted project: relative command resolved to %s", cmd)
	}

	if err := store.SetTrusted(root, true); err != nil {
		t.Fatal(err)
	}
	if p, _ := findServerBinaryIn(root, sub, []string{"scarp-test-ls"}); p != local {
		t.Fatalf("trusted project should use its own binary, got %q", p)
	}
	if p, _ := findServerBinaryIn(root, sub, []string{"scarp-test-py-ls"}); p != subLocal {
		t.Fatalf("trusted sub-project should use its own venv, got %q", p)
	}
}

func TestProjectCheckNeverRunsUntrustedProjectBinaries(t *testing.T) {
	store := trust.UseInMemoryForTests(t)
	root := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ran")
	if err := os.WriteFile(filepath.Join(root, "tsconfig.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.py"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plantBin(t, root, "node_modules/.bin/tsc", marker)
	plantBin(t, root, ".venv/bin/ruff", marker)
	plantBin(t, root, ".venv/bin/pyright", marker)
	plantBin(t, root, ".venv/bin/python", marker)
	s := NewService()

	_, _ = s.RunProjectDiagnostics(root, "auto")
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("project check ran a binary from an untrusted project")
	}

	if err := store.SetTrusted(root, true); err != nil {
		t.Fatal(err)
	}
	_, _ = s.RunProjectDiagnostics(root, "typescript")
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("test setup: a trusted project's own tsc was not used")
	}
}
