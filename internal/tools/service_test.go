package tools

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLatestNvmNodeBinPicksHighestSemver(t *testing.T) {
	home := t.TempDir()
	versions := []string{"v18.19.1", "v22.4.0", "v22.21.0", "v20.11.0"}
	for _, v := range versions {
		binDir := filepath.Join(home, ".nvm", "versions", "node", v, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(binDir, "node"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	got := latestNvmNodeBin(home)
	want := filepath.Join(home, ".nvm", "versions", "node", "v22.21.0", "bin")
	if got != want {
		t.Fatalf("latestNvmNodeBin = %q, want %q", got, want)
	}
}

func TestManagedToolInspectAndUninstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	// The fake tool below is a brand-new script. Under the full -race run its first
	// start can take over the 2s production limit, which made this test flaky.
	prevTimeout := versionTimeout
	versionTimeout = 30 * time.Second
	t.Cleanup(func() { versionTimeout = prevTimeout })

	svc := NewService()
	packDir := filepath.Join(PacksDir(), "python-lsp")
	if err := os.MkdirAll(filepath.Join(packDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(BinDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	fakeBin := filepath.Join(packDir, "bin", "pyright-langserver")
	script := "#!/bin/sh\necho 'pyright 1.1.999'\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(BinDir(), "pyright-langserver")
	if err := os.Symlink(fakeBin, linkPath); err != nil {
		t.Fatal(err)
	}

	// Verify FindBinary locates managed binary first.
	if got := FindBinary("pyright-langserver"); got != linkPath {
		t.Fatalf("FindBinary = %q, want %q", got, linkPath)
	}

	// Verify ListTools reports managed status, version, sizeBytes, and canUninstall.
	list := svc.ListTools()
	var py *ToolInfo
	for i := range list {
		if list[i].ID == "python-lsp" {
			py = &list[i]
			break
		}
	}
	if py == nil {
		t.Fatal("python-lsp missing from catalog")
	}
	if !py.Installed || py.Source != "managed" || !py.CanUninstall {
		t.Fatalf("unexpected ToolInfo: %+v", *py)
	}
	if py.Version != "pyright 1.1.999" {
		t.Fatalf("version = %q, want %q", py.Version, "pyright 1.1.999")
	}
	if py.SizeBytes <= 0 {
		t.Fatalf("expected SizeBytes > 0, got %d", py.SizeBytes)
	}

	// Verify TotalDiskUsage accounts for the pack.
	bytesUsed, filesCount := svc.TotalDiskUsage()
	if bytesUsed <= 0 || filesCount < 1 {
		t.Fatalf("TotalDiskUsage = (%d, %d), expected > 0", bytesUsed, filesCount)
	}

	// Verify UninstallTool calls hook and deletes pack + symlink.
	hookCalled := false
	svc.onChanged = func(toolID string, languages []string, installed bool) {
		if toolID == "python-lsp" && !installed {
			hookCalled = true
		}
	}
	after, err := svc.UninstallTool("python-lsp")
	if err != nil {
		t.Fatalf("UninstallTool error: %v", err)
	}
	if !hookCalled {
		t.Fatal("expected change hook to be called on uninstall")
	}
	if after.Source == "managed" {
		t.Fatalf("expected managed source cleared after uninstall, got %+v", *after)
	}
	if dirExists(packDir) {
		t.Fatalf("packDir %q still exists after uninstall", packDir)
	}
	if isExecutable(linkPath) {
		t.Fatalf("symlink %q still exists after uninstall", linkPath)
	}
}
