package updater

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// maxExeSize caps the unpacked scarp.exe (the real one is about 30 MB).
const maxExeSize = 1 << 30

// extractZipFile writes the archive entry whose file name is name (in any folder of the
// archive) to dest. Only that one file is written, so entry paths like ../../x can't escape.
func extractZipFile(archive, name, dest string) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("open update archive: %w", err)
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() || !strings.EqualFold(path.Base(strings.ReplaceAll(f.Name, `\`, "/")), name) {
			continue
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		defer src.Close()
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		// The archive passed the checksum, but still cap what one entry may unpack to.
		if _, err := io.Copy(out, io.LimitReader(src, maxExeSize)); err != nil {
			_ = out.Close()
			_ = os.Remove(dest)
			return fmt.Errorf("extract %s: %w", name, err)
		}
		return out.Close()
	}
	return fmt.Errorf("update archive does not contain %s", name)
}

// replacedExe is where the running exe is moved during an update. Windows can't overwrite or
// delete a running exe, but it can rename it; the next start removes it.
func replacedExe(exe string) string { return exe + ".old" }

// replaceRunningExe puts newExe at exe while exe may be running: the new file is copied next
// to it first, then the running one is renamed out of the way and the new one renamed in. If
// the last step fails the old exe is moved back, so Scarp is never left without its exe.
func replaceRunningExe(exe, newExe string) error {
	dir := filepath.Dir(exe)
	staged := filepath.Join(dir, ".scarp-update.exe")
	_ = os.Remove(staged)
	if err := copyFile(newExe, staged); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("stage update in %s: %w", dir, err)
	}
	old := replacedExe(exe)
	// A previous update's leftover; if it is somehow still in use the rename below fails safely.
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("move running %s aside: %w", filepath.Base(exe), err)
	}
	if err := os.Rename(staged, exe); err != nil {
		if rbErr := os.Rename(old, exe); rbErr != nil {
			return errors.Join(fmt.Errorf("install %s: %w", filepath.Base(exe), err), fmt.Errorf("restore previous version: %w", rbErr))
		}
		_ = os.Remove(staged)
		return fmt.Errorf("install %s: %w", filepath.Base(exe), err)
	}
	return nil
}

// removeReplacedExe deletes the exe an earlier update moved aside, once it no longer runs.
func removeReplacedExe(exe string) {
	_ = os.Remove(replacedExe(exe))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
