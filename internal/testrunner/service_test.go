package testrunner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverFileTestsGoAndPython(t *testing.T) {
	svc := NewService()

	goSrc := "package foo\nimport \"testing\"\nfunc TestAlpha(t *testing.T) {}\nfunc helper() {}\nfunc TestBeta(t *testing.T) {}\n"
	goItems := svc.DiscoverFileTests("/tmp/foo_test.go", "go", goSrc)
	if len(goItems) != 2 || goItems[0].Name != "TestAlpha" || goItems[0].Line != 3 || goItems[1].Name != "TestBeta" {
		t.Fatalf("unexpected go tests: %+v", goItems)
	}

	pySrc := "class TestCart:\n    def test_add(self):\n        pass\n    async def test_remove(self):\n        pass\n\ndef test_standalone():\n    assert True\n"
	pyItems := svc.DiscoverFileTests("/tmp/test_cart.py", "python", pySrc)
	if len(pyItems) != 4 {
		t.Fatalf("expected 4 python test items (1 class + 3 funcs), got %+v", pyItems)
	}
	if pyItems[1].Suite != "TestCart" || pyItems[1].Name != "test_add" {
		t.Fatalf("unexpected method item: %+v", pyItems[1])
	}
	if pyItems[3].Suite != "" || pyItems[3].Name != "test_standalone" {
		t.Fatalf("unexpected standalone item: %+v", pyItems[3])
	}
}

func TestRunGoTestsEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/sample\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	testFile := filepath.Join(tmp, "math_test.go")
	code := `package sample

import "testing"

func TestPassCase(t *testing.T) {}

func TestFailCase(t *testing.T) {
	t.Fatal("boom expected")
}
`
	if err := os.WriteFile(testFile, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	summary, err := svc.RunTests(TestRunRequest{
		WorkspaceRoot: tmp,
		FilePath:      testFile,
		Language:      "go",
	})
	if err != nil {
		t.Fatalf("RunTests failed: %v", err)
	}
	if summary.Passed != 1 || summary.Failed != 1 || summary.Status != "failed" {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

// In a monorepo, tests of a sub-project must run with that sub-project's .venv, not the
// root's (which may not exist or lack the sub-project's packages).
func TestFindPytestUsesSubprojectVenv(t *testing.T) {
	root := t.TempDir()
	mk := func(p string) {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mk(filepath.Join(root, ".venv", "bin", "python"))
	mk(filepath.Join(root, ".venv", "bin", "pytest"))
	mk(filepath.Join(root, "api", ".venv", "bin", "python"))
	mk(filepath.Join(root, "api", ".venv", "bin", "pytest"))
	if bin, _ := findPytestCommand(root, filepath.Join(root, "api", "tests")); bin != filepath.Join(root, "api", ".venv", "bin", "pytest") {
		t.Fatalf("got %q", bin)
	}
	if bin, _ := findPytestCommand(root, filepath.Join(root, "web")); bin != filepath.Join(root, ".venv", "bin", "pytest") {
		t.Fatalf("outside sub-projects: %q", bin)
	}
}
