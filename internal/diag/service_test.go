package diag

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"scarp/internal/history"
	"scarp/internal/lsp"
	"scarp/internal/terminal"
	"scarp/internal/tools"
	"scarp/internal/workspace"
)

func TestParseProcessTableAndSubtreeRSS(t *testing.T) {
	raw := []byte(`
  100     1  40960 /Applications/Scarp.app/Contents/MacOS/scarp
  101   100  81920 com.apple.WebKit.WebContent
  102   100  61440 /usr/local/bin/gopls
  103   102  20480 gopls-helper
  104   100  10240 /bin/zsh
  999     1 102400 /Applications/Safari.app/Contents/MacOS/Safari
`)
	procs := parseProcessTable(raw)
	if len(procs) != 6 {
		t.Fatalf("expected 6 procs, got %d", len(procs))
	}

	accounted := map[int]bool{100: true}
	rss := func(pid int) int64 { return procs[pid].rssBytes }
	lspRSS := subtreeRSS(102, procs, accounted, rss)
	if lspRSS != (61440+20480)*1024 {
		t.Fatalf("unexpected lspRSS: %d", lspRSS)
	}
	termRSS := subtreeRSS(104, procs, accounted, rss)
	if termRSS != 10240*1024 {
		t.Fatalf("unexpected termRSS: %d", termRSS)
	}
	webRSS := unaccountedChildrenRSS(100, procs, accounted, rss)
	if webRSS != 81920*1024 {
		t.Fatalf("unexpected webViewRSS: %d", webRSS)
	}
}

func TestGetResourceUsageEndToEnd(t *testing.T) {
	// Isolate HOME so test never touches the user's real ~/Library/Application Support/scarp files.
	t.Setenv("HOME", t.TempDir())

	histSvc := history.NewService()
	wsSvc := workspace.NewService(histSvc)
	lspSvc := lsp.NewService()
	termSvc := terminal.NewService()
	defer wsSvc.Close()
	defer lspSvc.CloseAll()
	defer termSvc.CloseAll()

	tmp := t.TempDir()
	goFile := filepath.Join(tmp, "main.go")
	if err := os.WriteFile(goFile, []byte("package main\nfunc HelloDiag() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := wsSvc.OpenFolder(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lspSvc.IndexWorkspace(info.Root); err != nil {
		t.Fatal(err)
	}

	toolsSvc := tools.NewService()
	diagSvc := NewService(wsSvc, lspSvc, histSvc, termSvc, toolsSvc)
	usage, err := diagSvc.GetResourceUsage()
	if err != nil {
		t.Fatalf("GetResourceUsage failed: %v", err)
	}
	if usage.Memory.MainPID != os.Getpid() {
		t.Fatalf("expected mainPid %d, got %d", os.Getpid(), usage.Memory.MainPID)
	}
	if usage.Memory.TotalAppBytes <= 0 {
		t.Fatalf("expected positive TotalAppBytes, got %d", usage.Memory.TotalAppBytes)
	}
	found := false
	for _, p := range usage.Projects {
		if filepath.Clean(p.Root) == filepath.Clean(info.Root) {
			found = true
			if p.IndexFiles < 1 || p.IndexSymbols < 1 || p.IndexRamBytes <= 0 {
				t.Fatalf("expected indexed project metrics, got %+v", p)
			}
		}
	}
	if !found {
		t.Fatalf("expected open temp project %s in usage.Projects: %+v", info.Root, usage.Projects)
	}
}

// The status bar and the memory panel ask for usage at the same time. Both calls share one
// cached disk snapshot and fill in its per-project history sizes; unguarded, that was a
// concurrent map write, which Go turns into a crash of the whole app.
func TestGetResourceUsageConcurrentCallsShareDiskSnapshot(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	histSvc := history.NewService()
	wsSvc := workspace.NewService(histSvc)
	lspSvc := lsp.NewService()
	termSvc := terminal.NewService()
	defer wsSvc.Close()
	defer lspSvc.CloseAll()
	defer termSvc.CloseAll()

	for i := 0; i < 4; i++ {
		if _, err := wsSvc.OpenFolder(t.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
	diagSvc := NewService(wsSvc, lspSvc, histSvc, termSvc, tools.NewService())

	// Each round starts from a fresh snapshot, so its map is still being filled in.
	for round := 0; round < 10; round++ {
		diagSvc.invalidateDisk()
		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make(chan error, 8)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if _, err := diagSvc.GetResourceUsage(); err != nil {
					errs <- err
				}
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
	}
}
