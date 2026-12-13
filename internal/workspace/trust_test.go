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
	if got := resolveFormatterBin(root, "prettier", env); got == local {
		t.Fatal("untrusted project: formatter resolved to the repository's own binary")
	}
	if err := store.SetTrusted(root, true); err != nil {
		t.Fatal(err)
	}
	if got := resolveFormatterBin(root, "prettier", env); got != local {
		t.Fatalf("trusted project should use its own formatter, got %q", got)
	}
}
