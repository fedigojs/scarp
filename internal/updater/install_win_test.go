package updater

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The Windows install path is plain Go (zip + renames), so it runs on every platform with the
// platform seam set to windows.

func zipFiles(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func windowsFixture(t *testing.T, fr *fakeRelease) *installFixture {
	t.Helper()
	target := filepath.Join(t.TempDir(), "scarp.exe")
	if err := os.WriteFile(target, []byte("old build"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := newInstallFixture(t, fr, target)
	f.svc.goos = "windows"
	return f
}

// Two updates in a row: the second must cope with the first one's scarp.exe.old.
func TestInstallWindowsReplacesExeTwice(t *testing.T) {
	asset := "Scarp-windows-amd64.zip"
	fr := newFakeRelease(t)
	f := windowsFixture(t, fr)

	for i, build := range []string{"build 2", "build 3"} {
		archive := zipFiles(t, map[string]string{"Scarp/scarp.exe": build, "Scarp/README.txt": "x"})
		fr.files[asset] = archive
		fr.files["checksums.txt"] = []byte(sha256Hex(archive) + "  " + asset + "\n")

		if err := f.svc.DownloadAndInstallUpdate(fr.url(asset), asset, fr.url("checksums.txt")); err != nil {
			t.Fatalf("update %d: %v", i+1, err)
		}
		if got, _ := os.ReadFile(f.target); string(got) != build {
			t.Fatalf("update %d: exe = %q, want %q", i+1, got, build)
		}
	}
	if got, _ := os.ReadFile(f.target + ".old"); string(got) != "build 2" {
		t.Fatalf("scarp.exe.old = %q, want the previous build", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(f.target))
	if len(entries) != 2 {
		t.Fatalf("want only scarp.exe and scarp.exe.old, got %v", entries)
	}
	if len(f.relaunch) != 2 || f.relaunch[1] != f.target {
		t.Fatalf("relaunch = %v", f.relaunch)
	}

	removeReplacedExe(f.target)
	if _, err := os.Stat(f.target + ".old"); !os.IsNotExist(err) {
		t.Fatal("next start must remove scarp.exe.old")
	}
}

func TestInstallWindowsRefusesArchiveWithoutExe(t *testing.T) {
	asset := "Scarp-windows-amd64.zip"
	archive := zipFiles(t, map[string]string{"Scarp/scarp": "linux build"})
	fr := newFakeRelease(t)
	fr.files[asset] = archive
	fr.files["checksums.txt"] = []byte(sha256Hex(archive) + "  " + asset + "\n")
	f := windowsFixture(t, fr)

	if err := f.svc.DownloadAndInstallUpdate(fr.url(asset), asset, fr.url("checksums.txt")); err == nil {
		t.Fatal("archive without scarp.exe must be refused")
	}
	if got, _ := os.ReadFile(f.target); string(got) != "old build" {
		t.Fatalf("installed exe changed: %q", got)
	}
	if entries, _ := os.ReadDir(filepath.Dir(f.target)); len(entries) != 1 {
		t.Fatalf("leftovers next to the exe: %v", entries)
	}
	if len(f.relaunch) != 0 {
		t.Fatal("refused update must not relaunch")
	}
}
