// Package appearance loads the user's color themes and icon packs from
// <UserConfigDir>/scarp/themes and <UserConfigDir>/scarp/icons, validates them
// and tells the frontend when either folder changes. Both are plain data: a
// theme is one JSON file, an icon pack is a folder with a manifest and SVGs.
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
	maxThemeFiles = 200
	maxThemeBytes = 256 << 10
)

// LoadError is a file that could not be used, with a message meant for the
// user ("themes/ocean.json: dark.background: \"blue\" is not a #rrggbb color").
type LoadError struct {
	File    string `json:"file"`
	Message string `json:"message"`
}

// ThemeHues are the seven named colors the UI, the terminal and the default
// syntax colors are drawn from. Empty = taken from the theme it extends.
type ThemeHues struct {
	Red    string `json:"red,omitempty"`
	Orange string `json:"orange,omitempty"`
	Yellow string `json:"yellow,omitempty"`
	Green  string `json:"green,omitempty"`
	Cyan   string `json:"cyan,omitempty"`
	Blue   string `json:"blue,omitempty"`
	Purple string `json:"purple,omitempty"`
}

// ThemeSyntax colors code tokens. Empty = derived from the hues.
type ThemeSyntax struct {
	Keyword     string `json:"keyword,omitempty"`
	Func        string `json:"func,omitempty"`
	Property    string `json:"property,omitempty"`
	Type        string `json:"type,omitempty"`
	String      string `json:"string,omitempty"`
	Number      string `json:"number,omitempty"`
	Constant    string `json:"constant,omitempty"`
	Operator    string `json:"operator,omitempty"`
	Tag         string `json:"tag,omitempty"`
	Attribute   string `json:"attribute,omitempty"`
	Comment     string `json:"comment,omitempty"`
	Punctuation string `json:"punctuation,omitempty"`
}

// ThemeVariant is the light or the dark half of a theme file.
type ThemeVariant struct {
	Background string      `json:"background,omitempty"`
	Foreground string      `json:"foreground,omitempty"`
	Accent     string      `json:"accent,omitempty"`
	Panel      string      `json:"panel,omitempty"`
	Muted      string      `json:"muted,omitempty"`
	Colors     ThemeHues   `json:"colors"`
	Syntax     ThemeSyntax `json:"syntax"`
}

// Theme is one validated theme file. Colors are lower-case #rrggbb.
type Theme struct {
	ID   string `json:"id"`   // file name without .json
	Name string `json:"name"` // shown in Settings
	File string `json:"file"`
	// Extends names a built-in theme family ("nord", "default"...) whose
	// colors fill in everything this file leaves out. The frontend owns the
	// list of built-ins, so it is checked there.
	Extends string `json:"extends,omitempty"`
	// IconPack is the pack used with this theme unless the user picked one.
	IconPack string        `json:"iconPack,omitempty"`
	Dark     *ThemeVariant `json:"dark,omitempty"`
	Light    *ThemeVariant `json:"light,omitempty"`
}

// ThemeList is the content of the themes folder.
type ThemeList struct {
	Dir    string      `json:"dir"`
	Themes []Theme     `json:"themes"`
	Errors []LoadError `json:"errors"`
}

var (
	hexColorRe = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
	idCleanRe  = regexp.MustCompile(`[^a-z0-9]+`)
)

// fileID turns a file or folder name into a stable id: lower case, runs of
// anything else collapsed to "-".
func fileID(name string) string {
	return strings.Trim(idCleanRe.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

// normColor checks one color field and expands #rgb. An empty value is
// allowed (the field is optional) and stays empty.
func normColor(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	if !hexColorRe.MatchString(v) {
		return "", fmt.Errorf("%s: %q is not a #rrggbb color", field, v)
	}
	v = strings.ToLower(v)
	if len(v) == 4 {
		v = "#" + string([]byte{v[1], v[1], v[2], v[2], v[3], v[3]})
	}
	return v, nil
}

func (v *ThemeVariant) normalize(prefix string, needBase bool) error {
	fields := []struct {
		name string
		p    *string
	}{
		{"background", &v.Background},
		{"foreground", &v.Foreground},
		{"accent", &v.Accent},
		{"panel", &v.Panel},
		{"muted", &v.Muted},
		{"colors.red", &v.Colors.Red},
		{"colors.orange", &v.Colors.Orange},
		{"colors.yellow", &v.Colors.Yellow},
		{"colors.green", &v.Colors.Green},
		{"colors.cyan", &v.Colors.Cyan},
		{"colors.blue", &v.Colors.Blue},
		{"colors.purple", &v.Colors.Purple},
		{"syntax.keyword", &v.Syntax.Keyword},
		{"syntax.func", &v.Syntax.Func},
		{"syntax.property", &v.Syntax.Property},
		{"syntax.type", &v.Syntax.Type},
		{"syntax.string", &v.Syntax.String},
		{"syntax.number", &v.Syntax.Number},
		{"syntax.constant", &v.Syntax.Constant},
		{"syntax.operator", &v.Syntax.Operator},
		{"syntax.tag", &v.Syntax.Tag},
		{"syntax.attribute", &v.Syntax.Attribute},
		{"syntax.comment", &v.Syntax.Comment},
		{"syntax.punctuation", &v.Syntax.Punctuation},
	}
	for _, f := range fields {
		c, err := normColor(prefix+f.name, *f.p)
		if err != nil {
			return err
		}
		*f.p = c
	}
	if needBase {
		for _, f := range fields[:3] {
			if *f.p == "" {
				return fmt.Errorf("%s%s is required (or set \"extends\" to a built-in theme)", prefix, f.name)
			}
		}
	}
	return nil
}

// ParseTheme validates one theme file. id is used when the file has no name.
func ParseTheme(id string, data []byte) (Theme, error) {
	var t Theme
	dec := json.NewDecoder(bytes.NewReader(data))
	// A misspelled key ("bakground") would otherwise be silently ignored and
	// leave the user wondering why the color does not change.
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return Theme{}, jsonError(data, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Theme{}, errors.New("unexpected content after the closing }")
	}
	t.ID = id
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		t.Name = id
	}
	t.Extends = strings.TrimSpace(t.Extends)
	t.IconPack = strings.TrimSpace(t.IconPack)
	if t.Dark == nil && t.Light == nil {
		return Theme{}, errors.New(`needs a "dark" or a "light" variant (or both)`)
	}
	needBase := t.Extends == ""
	if t.Dark != nil {
		if err := t.Dark.normalize("dark.", needBase); err != nil {
			return Theme{}, err
		}
	}
	if t.Light != nil {
		if err := t.Light.normalize("light.", needBase); err != nil {
			return Theme{}, err
		}
	}
	return t, nil
}

// jsonError adds a line number to syntax errors and drops Go type names from
// type errors, so the message makes sense to someone editing the file.
func jsonError(data []byte, err error) error {
	var se *json.SyntaxError
	if errors.As(err, &se) {
		return fmt.Errorf("line %d: %s", lineOf(data, se.Offset), se.Error())
	}
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) {
		return fmt.Errorf("line %d: %s must be %s, not %s",
			lineOf(data, te.Offset), te.Field, friendlyType(te.Type.Kind().String()), te.Value)
	}
	msg := strings.TrimPrefix(err.Error(), "json: ")
	return errors.New(msg)
}

func friendlyType(kind string) string {
	switch kind {
	case "string":
		return "a string"
	case "struct", "ptr", "map":
		return "an object"
	case "slice":
		return "a list"
	}
	return kind
}

func lineOf(data []byte, offset int64) int {
	if offset > int64(len(data)) {
		offset = int64(len(data))
	}
	return bytes.Count(data[:offset], []byte("\n")) + 1
}

// LoadThemes reads every *.json file directly inside dir. A missing folder is
// not an error: it simply has no themes yet.
func LoadThemes(dir string) ThemeList {
	out := ThemeList{Dir: dir, Themes: []Theme{}, Errors: []LoadError{}}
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
		name := e.Name()
		if e.IsDir() || !strings.EqualFold(filepath.Ext(name), ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		if n++; n > maxThemeFiles {
			out.Errors = append(out.Errors, LoadError{File: name, Message: fmt.Sprintf("skipped: more than %d theme files", maxThemeFiles)})
			break
		}
		id := fileID(strings.TrimSuffix(name, filepath.Ext(name)))
		if id == "" {
			out.Errors = append(out.Errors, LoadError{File: name, Message: "file name needs at least one letter or digit"})
			continue
		}
		if prev, dup := seen[id]; dup {
			out.Errors = append(out.Errors, LoadError{File: name, Message: fmt.Sprintf("same id %q as %s; rename one of them", id, prev)})
			continue
		}
		data, err := readLimited(filepath.Join(dir, name), maxThemeBytes)
		if err != nil {
			out.Errors = append(out.Errors, LoadError{File: name, Message: err.Error()})
			continue
		}
		t, err := ParseTheme(id, data)
		if err != nil {
			out.Errors = append(out.Errors, LoadError{File: name, Message: err.Error()})
			continue
		}
		t.File = name
		seen[id] = name
		out.Themes = append(out.Themes, t)
	}
	sort.Slice(out.Themes, func(i, j int) bool {
		return strings.ToLower(out.Themes[i].Name) < strings.ToLower(out.Themes[j].Name)
	})
	return out
}

// readLimited reads a regular file of at most limit bytes.
func readLimited(path string, limit int64) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if fi.Size() > limit {
		return nil, fmt.Errorf("too large (%d KB, limit %d KB)", fi.Size()>>10, limit>>10)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit+1))
}
