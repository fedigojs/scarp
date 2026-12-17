package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// On Wayland the window's app_id is linuxAppID, and launchers and bars find the window's icon
// through the .desktop file of that name. A rename on one side alone leaves the window with a
// generic icon and a second, dead launcher entry.
func TestLinuxDesktopFileMatchesAppID(t *testing.T) {
	desktop := filepath.Join("build", "linux", linuxAppID+".desktop")
	data, err := os.ReadFile(desktop)
	if err != nil {
		t.Fatalf("no desktop file named after the app id: %v", err)
	}
	entry := string(data)
	if !strings.Contains(entry, "\nStartupWMClass="+linuxAppID+"\n") {
		t.Errorf("%s: StartupWMClass must be %s", desktop, linuxAppID)
	}
	if !strings.Contains(entry, "\nExec=/usr/bin/scarp ") {
		t.Errorf("%s: Exec must start /usr/bin/scarp (packages install there, install.sh rewrites it)", desktop)
	}

	nfpm, err := os.ReadFile(filepath.Join("build", "linux", "nfpm", "nfpm.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`src: "./build/linux/` + linuxAppID + `.desktop"`,
		`dst: "/usr/share/applications/` + linuxAppID + `.desktop"`,
		`dst: "/usr/bin/scarp"`,
	} {
		if !strings.Contains(string(nfpm), want) {
			t.Errorf("nfpm.yaml lacks %s", want)
		}
	}
}

// The portable install must point the launcher at the copy in ~/.local/bin (the one Update &
// Restart replaces), and drop the launcher older releases installed as scarp.desktop.
func TestLinuxInstallScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash script")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	pkg := t.TempDir()
	home := t.TempDir()
	for name, body := range map[string]string{
		"scarp":                 "#!/bin/sh\n",
		"scarp.png":             "png",
		linuxAppID + ".desktop": mustRead(t, filepath.Join("build", "linux", linuxAppID+".desktop")),
		"install.sh":            mustRead(t, filepath.Join("build", "linux", "install.sh")),
	} {
		if err := os.WriteFile(filepath.Join(pkg, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	apps := filepath.Join(home, ".local", "share", "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(apps, "scarp.desktop")
	if err := os.WriteFile(old, []byte("[Desktop Entry]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", filepath.Join(pkg, "install.sh"))
	cmd.Env = append(os.Environ(), "HOME="+home, "PATH=/usr/bin:/bin")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("install.sh: %v\n%s", err, out)
	}

	bin := filepath.Join(home, ".local", "bin", "scarp")
	if st, err := os.Stat(bin); err != nil || st.Mode()&0o111 == 0 {
		t.Fatalf("binary not installed as an executable: %v", err)
	}
	entry := mustRead(t, filepath.Join(apps, linuxAppID+".desktop"))
	if !strings.Contains(entry, "\nExec="+bin+" %U\n") {
		t.Errorf("launcher does not run the user's copy:\n%s", entry)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("the old scarp.desktop launcher is still there: Scarp would show twice")
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
