package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunProjectDiagnosticsGoAndPython(t *testing.T) {
	// 1. Go project with a real `go vet` printf bug
	goTmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(goTmp, "go.mod"), []byte("module example.com/vettest\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	badGo := "package main\nimport \"fmt\"\nfunc main() { fmt.Printf(\"%d\", \"not-a-number\") }\n"
	if err := os.WriteFile(filepath.Join(goTmp, "main.go"), []byte(badGo), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	goRes, err := svc.RunProjectDiagnostics(goTmp, "go")
	if err != nil {
		t.Fatalf("RunProjectDiagnostics(go) failed: %v", err)
	}
	if goRes.TotalErrors < 1 {
		t.Fatalf("expected go vet error, got %+v", goRes)
	}

	// 2. Python project with a real syntax error
	pyTmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(pyTmp, "broken.py"), []byte("def oops(:\n    pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pyRes, err := svc.RunProjectDiagnostics(pyTmp, "python")
	if err != nil {
		t.Fatalf("RunProjectDiagnostics(python) failed: %v", err)
	}
	if pyRes.TotalErrors < 1 {
		t.Fatalf("expected python syntax error, got %+v", pyRes)
	}
}
