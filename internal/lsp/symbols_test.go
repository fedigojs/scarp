package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNavigateSymbolImportAwarePythonTSGoAndSearchSymbols(t *testing.T) {
	dir := t.TempDir()

	// --- Python monorepo structure with decoy same-name function + __init__.py re-export ---
	pyRealDir := filepath.Join(dir, "fem.backend", "src", "modules", "finance")
	pyDecoyDir := filepath.Join(dir, "fem.backend", "src", "modules", "other")
	pyApiDir := filepath.Join(dir, "fem.backend", "src", "api")
	for _, d := range []string{pyRealDir, pyDecoyDir, pyApiDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pyImplFile := filepath.Join(pyRealDir, "impl.py")
	pyInitFile := filepath.Join(pyRealDir, "__init__.py")
	pyDecoyFile := filepath.Join(pyDecoyDir, "decoy.py")
	pyApiFile := filepath.Join(pyApiDir, "routes.py")

	_ = os.WriteFile(pyImplFile, []byte("def calculate_payout(order_id: int) -> int:\n    return order_id * 2\n"), 0o644)
	_ = os.WriteFile(pyInitFile, []byte("from .impl import calculate_payout\n"), 0o644)
	_ = os.WriteFile(pyDecoyFile, []byte("def calculate_payout(x):\n    return 0\n"), 0o644)
	_ = os.WriteFile(pyApiFile, []byte("from modules.finance import calculate_payout\n\ndef run():\n    return calculate_payout(42)\n"), 0o644)

	// --- TypeScript frontend with tsconfig @/ alias + barrel index.ts ---
	tsRoot := filepath.Join(dir, "fem.frontend")
	tsApiDir := filepath.Join(tsRoot, "src", "entities", "channel")
	tsPageDir := filepath.Join(tsRoot, "src", "pages")
	for _, d := range []string{tsApiDir, tsPageDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(tsRoot, "tsconfig.json"), []byte(`{"compilerOptions":{"baseUrl":".","paths":{"@/*":["src/*"]}}}`), 0o644)
	tsRealFile := filepath.Join(tsApiDir, "mirror.api.ts")
	tsBarrelFile := filepath.Join(tsApiDir, "index.ts")
	tsPageFile := filepath.Join(tsPageDir, "OrdersPage.tsx")
	_ = os.WriteFile(tsRealFile, []byte("export async function syncMirrorOrders() {\n  return [];\n}\n"), 0o644)
	_ = os.WriteFile(tsBarrelFile, []byte(`export { syncMirrorOrders } from "./mirror.api";`+"\n"), 0o644)
	_ = os.WriteFile(tsPageFile, []byte("import { syncMirrorOrders } from \"@/entities/channel\";\n\nexport function OrdersPage() {\n  return syncMirrorOrders();\n}\n"), 0o644)

	// --- Go sub-module with go.mod + qualified pkg.Func ---
	goRoot := filepath.Join(dir, "fem.agent")
	goOnecDir := filepath.Join(goRoot, "internal", "onec")
	goCoreDir := filepath.Join(goRoot, "internal", "core")
	for _, d := range []string{goOnecDir, goCoreDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(goRoot, "go.mod"), []byte("module fem.agent\n\ngo 1.24\n"), 0o644)
	goOnecFile := filepath.Join(goOnecDir, "payments.go")
	goCoreFile := filepath.Join(goCoreDir, "posting.go")
	_ = os.WriteFile(goOnecFile, []byte("package onec\n\nfunc PostPayment(id string) error {\n\treturn nil\n}\n"), 0o644)
	_ = os.WriteFile(goCoreFile, []byte("package core\n\nimport \"fem.agent/internal/onec\"\n\nfunc Run() error {\n\treturn onec.PostPayment(\"1\")\n}\n"), 0o644)

	svc := NewService()

	// 1. Python: follows `from modules.finance import calculate_payout` -> __init__.py -> impl.py (NOT decoy.py!)
	pyRes, err := svc.NavigateSymbol(dir, "python", pyApiFile, 3, 14)
	if err != nil {
		t.Fatalf("Python NavigateSymbol failed: %v", err)
	}
	if pyRes.Kind != "definition" || len(pyRes.Locations) != 1 || filepath.Clean(pyRes.Locations[0].FilePath) != filepath.Clean(pyImplFile) {
		t.Fatalf("expected Python root %s, got %+v", pyImplFile, pyRes)
	}

	// 2. TypeScript: follows `@/entities/channel` -> index.ts -> mirror.api.ts
	tsRes, err := svc.NavigateSymbol(dir, "tsx", tsPageFile, 3, 12)
	if err != nil {
		t.Fatalf("TS NavigateSymbol failed: %v", err)
	}
	if tsRes.Kind != "definition" || len(tsRes.Locations) != 1 || filepath.Clean(tsRes.Locations[0].FilePath) != filepath.Clean(tsRealFile) {
		t.Fatalf("expected TS root %s, got %+v", tsRealFile, tsRes)
	}

	// 3. Go: follows `onec.PostPayment` -> fem.agent/go.mod -> internal/onec/payments.go
	goRes, err := svc.NavigateSymbol(dir, "go", goCoreFile, 5, 16)
	if err != nil {
		t.Fatalf("Go NavigateSymbol failed: %v", err)
	}
	if goRes.Kind != "definition" || len(goRes.Locations) != 1 || filepath.Clean(goRes.Locations[0].FilePath) != filepath.Clean(goOnecFile) {
		t.Fatalf("expected Go root %s, got %+v", goOnecFile, goRes)
	}

	// 4. Double Shift Workspace Symbol Search finds functions across Python, TS, and Go!
	syms, err := svc.SearchWorkspaceSymbols(dir, "payout", 20)
	if err != nil {
		t.Fatalf("SearchWorkspaceSymbols failed: %v", err)
	}
	if len(syms) < 2 {
		t.Fatalf("expected >= 2 calculate_payout symbols across workspace, got %+v", syms)
	}
	tsSyms, _ := svc.SearchWorkspaceSymbols(dir, "syncMirror", 20)
	if len(tsSyms) != 1 || tsSyms[0].Name != "syncMirrorOrders" {
		t.Fatalf("expected syncMirrorOrders symbol, got %+v", tsSyms)
	}
}
