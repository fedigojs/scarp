package updater

import (
	"errors"
	"strings"
	"testing"
)

func only(tools ...string) func(string) (string, error) {
	return func(name string) (string, error) {
		for _, t := range tools {
			if t == name {
				return "/usr/bin/" + name, nil
			}
		}
		return "", errors.New("not found")
	}
}

// A pacman/deb/rpm install lives in /usr/bin, which Scarp can't write: the update notice must
// say which package to get and how to install it, not offer an Update & Restart that isn't there.
func TestManualUpdateHintNamesThePackageManager(t *testing.T) {
	for _, tc := range []struct {
		tools []string
		want  string
	}{
		{[]string{"pacman"}, "sudo pacman -U ./Scarp-linux-amd64.pkg.tar.zst"},
		{[]string{"apt", "dpkg"}, "sudo apt install ./Scarp-linux-amd64.deb"},
		{[]string{"dnf", "rpm"}, "sudo dnf install ./Scarp-linux-amd64.rpm"},
	} {
		got := manualUpdateHint("linux", "/usr/bin/scarp", only(tc.tools...))
		if !strings.Contains(got, tc.want) {
			t.Errorf("tools %v: hint %q lacks %q", tc.tools, got, tc.want)
		}
	}
}

func TestManualUpdateHintOutsidePackages(t *testing.T) {
	// A copy the user put somewhere unwritable is not a package: don't send them to pacman.
	got := manualUpdateHint("linux", "/opt/tools/scarp", only("pacman"))
	if strings.Contains(got, "pacman") {
		t.Errorf("hint for a hand-placed binary mentions pacman: %q", got)
	}
	if got := manualUpdateHint("windows", `C:\Program Files\Scarp\scarp.exe`, only()); got == "" {
		t.Error("no hint on Windows")
	}
}
