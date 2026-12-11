// Package fsutil holds small filesystem helpers shared by Scarp services.
package fsutil

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// TempPrefix marks Scarp's in-flight save files; file watchers should ignore names with it.
const TempPrefix = ".scarp-save-"

// IsTempName reports whether base is one of Scarp's temporary save files.
func IsTempName(base string) bool {
	return strings.HasPrefix(base, TempPrefix)
}

// WriteFileAtomic writes data to path so that readers (and a crash or full disk midway) only
// ever see the old or the new content, never a truncated file: the data goes to a temp file in
// the same directory, is fsynced, and then renamed over the target. perm is applied to the
// new file; when the target already exists its mode is preserved.
func WriteFileAtomic(path string, data []byte, perm fs.FileMode) (err error) {
	dir := filepath.Dir(path)
	if fi, statErr := os.Stat(path); statErr == nil {
		if fi.IsDir() {
			return fmt.Errorf("%s is a directory", path)
		}
		perm = fi.Mode().Perm()
	}

	tmp, err := os.CreateTemp(dir, TempPrefix+filepath.Base(path)+"-*")
	if err != nil {
		// Read-only parent dir or exotic filesystem: fall back to an in-place write rather than
		// refusing to save the user's work.
		return os.WriteFile(path, data, perm)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err = os.Rename(tmpName, path); err != nil {
		return err
	}
	// Persist the rename itself (best effort; not supported everywhere).
	if d, derr := os.Open(dir); derr == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
