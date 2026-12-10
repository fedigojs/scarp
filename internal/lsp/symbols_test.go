package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNavigateSymbolFallbackDefinitionsAndUsages(t *testing.T) {
	dir := t.TempDir()
	svcDir := filepath.Join(dir, "backend", "services")
	apiDir := filepath.Join(dir, "backend", "api")
	if err := os.MkdirAll(svcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}

	svcFile := filepath.Join(svcDir, "orders.py")
	apiFile := filepath.Join(apiDir, "handler.py")

	if err := os.WriteFile(svcFile, []byte("class OrderProcessor:\n    async def sync_orders(self):\n        return True\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apiFile, []byte("from services.orders import OrderProcessor\n\ndef handle():\n    p = OrderProcessor()\n    return p.sync_orders()\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService()

	// 1. Clicking on `OrderProcessor` usage in handler.py -> jumps to `class OrderProcessor:` in orders.py
	res, err := svc.NavigateSymbol(dir, "python", apiFile, 3, 10)
	if err != nil {
		t.Fatalf("NavigateSymbol error: %v", err)
	}
	if res.Kind != "definition" || res.Symbol != "OrderProcessor" || len(res.Locations) != 1 {
		t.Fatalf("expected 1 definition for OrderProcessor, got %+v", res)
	}
	if res.Locations[0].Line != 1 || filepath.Base(res.Locations[0].FilePath) != "orders.py" {
		t.Fatalf("unexpected location: %+v", res.Locations[0])
	}

	// 2. Clicking on `sync_orders` call in handler.py -> jumps to `async def sync_orders` in orders.py
	res2, err := svc.NavigateSymbol(dir, "python", apiFile, 4, 15)
	if err != nil {
		t.Fatalf("NavigateSymbol error: %v", err)
	}
	if res2.Kind != "definition" || res2.Symbol != "sync_orders" || len(res2.Locations) != 1 || res2.Locations[0].Line != 2 {
		t.Fatalf("expected sync_orders definition at line 2, got %+v", res2)
	}

	// 3. Clicking on `sync_orders` AT ITS DECLARATION in orders.py -> shows Usages across workspace!
	res3, err := svc.NavigateSymbol(dir, "python", svcFile, 1, 16)
	if err != nil {
		t.Fatalf("NavigateSymbol on declaration error: %v", err)
	}
	if res3.Kind != "usages" || len(res3.Locations) < 2 {
		t.Fatalf("expected usages when navigating from declaration, got %+v", res3)
	}
}
