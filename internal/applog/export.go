package applog

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// exportable matches the files an export takes from the log folder: scarp.log, git.log, their
// rotated copies, and crash.log. Anything else a user keeps there is left out.
var exportable = regexp.MustCompile(`^(scarp\.log|git\.log)(\.\d+)?$|^crash\.log$`)

// Export writes a zip with every log file from dir plus system.txt (facts) to dest, via a
// temporary file so a failed export never leaves a half-written zip behind.
// It returns the path written (".zip" is added when dest has no extension).
func Export(dir, dest, systemText string) (string, error) {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return "", errors.New("no destination file")
	}
	if filepath.Ext(dest) == "" {
		dest += ".zip"
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && exportable.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	tmp, err := os.CreateTemp(filepath.Dir(dest), ".scarp-logs-*.zip")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	zw := zip.NewWriter(tmp)
	if err := addText(zw, "system.txt", systemText); err != nil {
		return "", err
	}
	for _, name := range names {
		if err := addFile(zw, filepath.Join(dir, name), name); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return "", err
	}
	ok = true
	return dest, nil
}

func addText(zw *zip.Writer, name, text string) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, text)
	return err
}

func addFile(zw *zip.Writer, path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) { // rotated away between listing and reading
			return nil
		}
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(st)
	if err != nil {
		return err
	}
	hdr.Name = name
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}
