package appearance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	maxIconPacks     = 100
	maxManifestBytes = 64 << 10
	maxIconBytes     = 64 << 10
	maxIconsPerPack  = 500
)

// iconIDRe matches icon ids such as "project" or "new-file". The
// frontend owns the list of ids; unknown ones are reported there.
var iconIDRe = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)

// iconManifest is manifest.json inside a pack folder.
type iconManifest struct {
	Name  string            `json:"name"`
	ID    string            `json:"id"`
	Grid  int               `json:"grid"`
	Icons map[string]string `json:"icons"` // icon id -> SVG file, relative to the pack folder
}

// IconPack is one loaded pack. SVGs are raw file contents: the frontend
// sanitizes them before they reach the DOM.
type IconPack struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Grid   int               `json:"grid"`
	Folder string            `json:"folder"`
	Icons  map[string]string `json:"icons"` // icon id -> SVG markup
}

// IconPackList is the content of the icons folder. Errors also holds problems
// with single icons of a pack that otherwise loaded.
type IconPackList struct {
	Dir    string      `json:"dir"`
	Packs  []IconPack  `json:"packs"`
	Errors []LoadError `json:"errors"`
}

// LoadIconPacks reads every sub-folder of dir that has a manifest.json.
func LoadIconPacks(dir string) IconPackList {
	out := IconPackList{Dir: dir, Packs: []IconPack{}, Errors: []LoadError{}}
	if dir == "" {
		return out
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			out.Errors = append(out.Errors, LoadError{File: dir, Message: err.Error()})
		}
		return out
	}
	seen := map[string]string{}
	n := 0
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if n++; n > maxIconPacks {
			out.Errors = append(out.Errors, LoadError{File: e.Name(), Message: fmt.Sprintf("skipped: more than %d icon packs", maxIconPacks)})
			break
		}
		pack, errs := loadIconPack(filepath.Join(dir, e.Name()), e.Name())
		out.Errors = append(out.Errors, errs...)
		if pack == nil {
			continue
		}
		if prev, dup := seen[pack.ID]; dup {
			out.Errors = append(out.Errors, LoadError{File: e.Name(), Message: fmt.Sprintf("same id %q as %s; change \"id\" in one manifest", pack.ID, prev)})
			continue
		}
		seen[pack.ID] = e.Name()
		out.Packs = append(out.Packs, *pack)
	}
	sort.Slice(out.Packs, func(i, j int) bool {
		return strings.ToLower(out.Packs[i].Name) < strings.ToLower(out.Packs[j].Name)
	})
	return out
}

// loadIconPack returns nil when the pack cannot be used at all. Errors in
// single icons are returned alongside a usable pack: those icons fall back
// to the default pack.
func loadIconPack(dir, folder string) (*IconPack, []LoadError) {
	mfPath := filepath.Join(dir, "manifest.json")
	data, err := readLimited(mfPath, maxManifestBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, []LoadError{{File: folder, Message: "no manifest.json in this folder"}}
		}
		return nil, []LoadError{{File: folder + "/manifest.json", Message: err.Error()}}
	}
	var mf iconManifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&mf); err != nil {
		return nil, []LoadError{{File: folder + "/manifest.json", Message: jsonError(data, err).Error()}}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, []LoadError{{File: folder + "/manifest.json", Message: "unexpected content after the closing }"}}
	}
	id := fileID(mf.ID)
	if id == "" {
		id = fileID(folder)
	}
	if id == "" {
		return nil, []LoadError{{File: folder + "/manifest.json", Message: `set "id" to a name with letters or digits`}}
	}
	name := strings.TrimSpace(mf.Name)
	if name == "" {
		name = folder
	}
	if mf.Grid != 0 && (mf.Grid < 8 || mf.Grid > 64) {
		return nil, []LoadError{{File: folder + "/manifest.json", Message: fmt.Sprintf("grid %d is out of range (8–64)", mf.Grid)}}
	}
	if len(mf.Icons) == 0 {
		return nil, []LoadError{{File: folder + "/manifest.json", Message: `"icons" is empty: map icon ids to SVG files`}}
	}
	if len(mf.Icons) > maxIconsPerPack {
		return nil, []LoadError{{File: folder + "/manifest.json", Message: fmt.Sprintf("more than %d icons", maxIconsPerPack)}}
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, []LoadError{{File: folder, Message: err.Error()}}
	}
	pack := &IconPack{ID: id, Name: name, Grid: mf.Grid, Folder: folder, Icons: map[string]string{}}
	var errs []LoadError
	ids := make([]string, 0, len(mf.Icons))
	for k := range mf.Icons {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	for _, iconID := range ids {
		rel := mf.Icons[iconID]
		svg, err := readIcon(root, iconID, rel)
		if err != nil {
			errs = append(errs, LoadError{File: folder + "/" + filepath.ToSlash(rel), Message: fmt.Sprintf("%s: %v", iconID, err)})
			continue
		}
		pack.Icons[iconID] = svg
	}
	return pack, errs
}

// readIcon reads one SVG of a pack. The file must stay inside the pack folder
// (no "..", absolute paths or symlinks out of it): a manifest from the
// internet must not be able to read arbitrary files into the UI.
func readIcon(root, iconID, rel string) (string, error) {
	if !iconIDRe.MatchString(iconID) {
		return "", errors.New("icon id may only use lower-case letters, digits and dashes")
	}
	if rel == "" || filepath.IsAbs(rel) || strings.Contains(rel, "\\") {
		return "", errors.New("must be a relative path inside the pack folder")
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("must be a relative path inside the pack folder")
	}
	if !strings.EqualFold(filepath.Ext(clean), ".svg") {
		return "", errors.New("must be an .svg file")
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, clean))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", errors.New("file not found")
		}
		return "", err
	}
	if !strings.HasPrefix(real, root+string(filepath.Separator)) {
		return "", errors.New("points outside the pack folder")
	}
	data, err := readLimited(real, maxIconBytes)
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(data))
	s = strings.TrimPrefix(s, "\ufeff")
	// Allow an XML declaration or comments before the root element, but the
	// file must be an SVG document.
	if !strings.Contains(s, "<svg") {
		return "", errors.New("not an SVG file (no <svg> element)")
	}
	return s, nil
}
