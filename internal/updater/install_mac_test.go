package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// macOS install path: ditto, codesign and a fake Scarp.app. Skipped elsewhere.

func requireMac(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("macOS install path")
	}
}

// fakeApp builds dir/Scarp.app with a real executable and a marker file. With identifier != ""
// the bundle is ad-hoc signed under that identifier.
func fakeApp(t *testing.T, dir, identifier, marker string) string {
	t.Helper()
	app := filepath.Join(dir, "Scarp.app")
	macos := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(macos, 0o755); err != nil {
		t.Fatal(err)
	}
	id := identifier
	if id == "" {
		id = "com.fedigojs.scarp"
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>scarp</string>
<key>CFBundleIdentifier</key><string>` + id + `</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>
`
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "/usr/bin/true", filepath.Join(macos, "scarp")).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	res := filepath.Join(app, "Contents", "Resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(res, marker), []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	if identifier != "" {
		if out, err := exec.Command("codesign", "--force", "--deep", "-s", "-", "-i", identifier, app).CombinedOutput(); err != nil {
			t.Skipf("cannot ad-hoc sign the fake bundle here: %v %s", err, out)
		}
	}
	return app
}

func zipApp(t *testing.T, app string) []byte {
	t.Helper()
	zip := filepath.Join(t.TempDir(), "scarp.zip")
	if out, err := exec.Command("ditto", "-c", "-k", "--keepParent", app, zip).CombinedOutput(); err != nil {
		t.Fatalf("ditto: %v %s", err, out)
	}
	b, err := os.ReadFile(zip)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func hasMarker(app, marker string) bool {
	_, err := os.Stat(filepath.Join(app, "Contents", "Resources", marker))
	return err == nil
}

func runMacInstall(t *testing.T, installed string, newApp string) (*installFixture, error) {
	t.Helper()
	asset := "scarp-darwin-universal.zip"
	archive := zipApp(t, newApp)
	fr := newFakeRelease(t)
	fr.files[asset] = archive
	fr.files["checksums.txt"] = []byte(sha256Hex(archive) + "  " + asset + "\n")
	f := newInstallFixture(t, fr, installed)
	return f, f.svc.DownloadAndInstallUpdate(fr.url(asset), asset, fr.url("checksums.txt"))
}

func TestInstallMacRefusesUnsignedBundle(t *testing.T) {
	requireMac(t)
	installed := fakeApp(t, t.TempDir(), "com.fedigojs.scarp", "old")
	unsigned := fakeApp(t, t.TempDir(), "", "new")

	f, err := runMacInstall(t, installed, unsigned)
	if err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("unsigned bundle must be refused, got %v", err)
	}
	if !hasMarker(installed, "old") || hasMarker(installed, "new") {
		t.Fatal("installed app changed after a refused update")
	}
	if len(f.relaunch) != 0 {
		t.Fatal("refused update must not relaunch")
	}
}

func TestInstallMacRefusesOtherAppIdentity(t *testing.T) {
	requireMac(t)
	installed := fakeApp(t, t.TempDir(), "com.fedigojs.scarp", "old")
	other := fakeApp(t, t.TempDir(), "com.example.other", "new")

	_, err := runMacInstall(t, installed, other)
	if err == nil || !strings.Contains(err.Error(), "identifier") {
		t.Fatalf("bundle with another identifier must be refused, got %v", err)
	}
	if !hasMarker(installed, "old") {
		t.Fatal("installed app changed after a refused update")
	}
}

func TestInstallMacReplacesBundle(t *testing.T) {
	requireMac(t)
	dir := t.TempDir()
	installed := fakeApp(t, dir, "com.fedigojs.scarp", "old")
	update := fakeApp(t, t.TempDir(), "com.fedigojs.scarp", "new")

	f, err := runMacInstall(t, installed, update)
	if err != nil {
		t.Fatal(err)
	}
	if hasMarker(installed, "old") || !hasMarker(installed, "new") {
		t.Fatal("bundle not replaced as a whole")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("leftovers next to the app (.new/.prev): %v", entries)
	}
	if len(f.relaunch) != 1 || f.relaunch[0] != installed {
		t.Fatalf("relaunch = %v", f.relaunch)
	}
}
