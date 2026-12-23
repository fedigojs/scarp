//go:build !darwin && !windows

package trash

import (
	"os"
	"os/exec"
	"path/filepath"
)

func move(path string) error {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	err := moveToXDGTrash(filepath.Join(data, "Trash"), path)
	if err == nil {
		return nil
	}
	// Another file system has its own trash folder: gio knows where.
	if gio, lookErr := exec.LookPath("gio"); lookErr == nil {
		if exec.Command(gio, "trash", "--", path).Run() == nil {
			return nil
		}
	}
	return err
}
