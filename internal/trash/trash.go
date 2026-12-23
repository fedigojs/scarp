// Package trash moves files and folders to the system Trash (Recycle Bin on Windows).
//
// Move either puts the item in the Trash or returns an error and leaves it where it was. It
// never deletes anything permanently on its own, so callers can offer it as the undoable delete.
package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Move puts the file or folder at path in the system Trash. A symlink is moved itself, never
// what it points to.
func Move(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("trash: the path must be absolute")
	}
	path = filepath.Clean(path)
	if _, err := os.Lstat(path); err != nil {
		return fmt.Errorf("move to Trash: %w", err)
	}
	if err := move(path); err != nil {
		return fmt.Errorf("move to Trash: %w", err)
	}
	return nil
}
