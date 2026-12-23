package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// moveToXDGTrash moves path into the freedesktop.org trash folder dir. The .trashinfo file is
// created first and exclusively, which reserves the name; when the move fails (another file
// system, no permission) it is taken back and path stays where it was.
func moveToXDGTrash(dir, path string) error {
	files, info := filepath.Join(dir, "files"), filepath.Join(dir, "info")
	for _, d := range []string{files, info} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	record := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
		(&url.URL{Path: path}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))

	base := filepath.Base(path)
	for i := 1; i < 10000; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s.%d", base, i)
		}
		infoPath, target := filepath.Join(info, name+".trashinfo"), filepath.Join(files, name)
		f, err := os.OpenFile(infoPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, werr := f.WriteString(record)
		if err := errors.Join(werr, f.Close()); err != nil {
			_ = os.Remove(infoPath)
			return err
		}
		if _, err := os.Lstat(target); err == nil {
			// Something without a record sits there: never replace it.
			_ = os.Remove(infoPath)
			continue
		}
		if err := os.Rename(path, target); err != nil {
			_ = os.Remove(infoPath)
			return err
		}
		return nil
	}
	return errors.New("no free name in the Trash")
}
