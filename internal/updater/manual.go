package updater

import "strings"

// manualUpdateHint tells the user how to update a Scarp that can't replace itself. On Linux a
// binary under /usr was installed by the system package manager, which must also install the
// new version (Scarp can't write there, and replacing a package's file behind its back would
// break the package database).
func manualUpdateHint(goos, exe string, lookPath func(string) (string, error)) string {
	generic := "Download the new version from the release page and install it the way you installed this one."
	if goos != "linux" || !strings.HasPrefix(exe, "/usr/") {
		return generic
	}
	has := func(tool string) bool {
		_, err := lookPath(tool)
		return err == nil
	}
	switch {
	case has("pacman"):
		return "Scarp was installed with pacman. Download Scarp-linux-amd64.pkg.tar.zst from the release page and run: sudo pacman -U ./Scarp-linux-amd64.pkg.tar.zst"
	case has("apt"):
		return "Scarp was installed as a .deb package. Download Scarp-linux-amd64.deb from the release page and run: sudo apt install ./Scarp-linux-amd64.deb"
	case has("dnf"):
		return "Scarp was installed as an .rpm package. Download Scarp-linux-amd64.rpm from the release page and run: sudo dnf install ./Scarp-linux-amd64.rpm"
	case has("zypper"):
		return "Scarp was installed as an .rpm package. Download Scarp-linux-amd64.rpm from the release page and run: sudo zypper install ./Scarp-linux-amd64.rpm"
	}
	return "Scarp was installed by your system's package manager: install the new package from the release page the same way."
}
