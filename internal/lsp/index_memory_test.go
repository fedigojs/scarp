package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIndexDoesNotKeepFileContent(t *testing.T) {
	dir := t.TempDir()
	body := "package demo\n\nfunc Hello() {}\n" + strings.Repeat("// filler line\n", 20000)
	if err := os.WriteFile(filepath.Join(dir, "demo.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	syms := indexSingleFile(dir, filepath.Join(dir, "demo.go"))
	if len(syms) == 0 {
		t.Fatal("expected symbols")
	}
	for _, sym := range syms {
		if len(sym.Preview) > maxIndexedTextLen || len(sym.Detail) > maxIndexedTextLen {
			t.Fatalf("preview/detail not capped: %d/%d", len(sym.Preview), len(sym.Detail))
		}
	}
}

func TestOwnedTextCutsOnRuneBoundary(t *testing.T) {
	s := strings.Repeat("ж", maxIndexedTextLen)
	got := ownedText(s)
	if len(got) > maxIndexedTextLen || !strings.HasPrefix(s, got) {
		t.Fatalf("bad cut: %d bytes", len(got))
	}
}

func TestDropIdleIndexes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\nfunc A() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewService()
	if _, err := s.IndexWorkspace(dir); err != nil {
		t.Fatal(err)
	}
	if n := s.dropIdleIndexes(time.Now().Add(-time.Hour)); n != 0 {
		t.Fatalf("fresh index dropped: %d", n)
	}
	if n := s.dropIdleIndexes(time.Now().Add(time.Second)); n != 1 {
		t.Fatalf("idle index kept: %d", n)
	}
	// A lookup rebuilds it on demand.
	res, _ := s.SearchWorkspaceSymbols(dir, "A", 10)
	if len(res) == 0 {
		t.Fatal("index was not rebuilt on demand")
	}
}
