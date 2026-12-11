package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractFunctionPythonInfersParamsAndReturn(t *testing.T) {
	svc := NewService()
	src := strings.Join([]string{
		"def process(user_id, multiplier):",
		"    base = user_id + 1",
		"    total = base * multiplier",
		"    score = total + 10",
		"    return score",
	}, "\n")

	res, err := svc.ExtractFunction("python", src, 3, 4, "compute_score")
	if err != nil {
		t.Fatalf("ExtractFunction failed: %v", err)
	}
	if !strings.Contains(res.Content, "def compute_score(base, multiplier):") {
		t.Fatalf("expected inferred params (base, multiplier), got:\n%s", res.Content)
	}
	if !strings.Contains(res.Content, "return score") {
		t.Fatalf("expected return score inside extracted fn, got:\n%s", res.Content)
	}
	if !strings.Contains(res.Content, "    score = compute_score(base, multiplier)") {
		t.Fatalf("expected call site replacement, got:\n%s", res.Content)
	}
}

func TestExtractVariableTypeScript(t *testing.T) {
	svc := NewService()
	src := "function run(a: number, b: number) {\n  return (a + b) * 2;\n}\n"
	res, err := svc.ExtractVariable("typescript", src, 2, 9, 16, "sum")
	if err != nil {
		t.Fatalf("ExtractVariable failed: %v", err)
	}
	if !strings.Contains(res.Content, "  const sum = (a + b);\n  return sum * 2;") {
		t.Fatalf("unexpected ExtractVariable output:\n%s", res.Content)
	}
}

func TestAutoImportQuickFixFromIndex(t *testing.T) {
	tmp := t.TempDir()
	helperPath := filepath.Join(tmp, "utils", "math_helpers.py")
	if err := os.MkdirAll(filepath.Dir(helperPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, []byte("def calculate_tax(amount):\n    return amount * 0.2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(tmp, "app.py")
	mainSrc := "def run():\n    return calculate_tax(100)\n"
	if err := os.WriteFile(mainPath, []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	if _, err := svc.IndexWorkspace(tmp); err != nil {
		t.Fatal(err)
	}

	actions, err := svc.GetCodeActions(tmp, "python", mainPath, mainSrc, 1, 14, 1, 14)
	if err != nil {
		t.Fatalf("GetCodeActions failed: %v", err)
	}
	if len(actions) == 0 {
		t.Fatal("expected auto-import Quick Fix for calculate_tax")
	}
	if !strings.Contains(actions[0].Edits[0].NewText, "from utils.math_helpers import calculate_tax") {
		t.Fatalf("unexpected import edit: %+v", actions[0])
	}
}

func TestMoveSymbolToFilePython(t *testing.T) {
	tmp := t.TempDir()
	srcPath := filepath.Join(tmp, "service.py")
	src := "class Invoice:\n    def total(self):\n        return 42\n\ndef run():\n    return Invoice().total()\n"
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	res, err := svc.MoveSymbolToFile(tmp, "python", srcPath, "models/invoice.py", "Invoice", 1)
	if err != nil {
		t.Fatalf("MoveSymbolToFile failed: %v", err)
	}
	moved, err := os.ReadFile(filepath.Join(tmp, "models", "invoice.py"))
	if err != nil {
		t.Fatalf("target file not created: %v", err)
	}
	if !strings.Contains(string(moved), "class Invoice:") {
		t.Fatalf("expected class Invoice in target file, got:\n%s", string(moved))
	}
	if !strings.Contains(res.Content, "from models.invoice import Invoice") {
		t.Fatalf("expected back-import in source file, got:\n%s", res.Content)
	}
}
