// Package pathpick shows the native file/folder picker behind every path field in the UI
// (the folder button of PathInput.svelte) and turns the choice into the form the field
// stores: relative to the project root inside the project, "~/…" for home paths if asked.
package pathpick

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Options describes one picker request.
type Options struct {
	Title string `json:"title"`
	// Kind is "file", "dir" or "any" (file or folder).
	Kind string `json:"kind"`
	// Value is the field's current text; the picker opens next to it.
	Value string `json:"value"`
	// Root is the project root. Relative values are resolved against it, and a choice
	// inside it comes back relative to it ("." for the root itself). Empty: absolute.
	Root string `json:"root"`
	// StartDir is where to open when Value is empty ("~" allowed, relative = under Root).
	StartDir string `json:"startDir"`
	// Home shortens a choice under the home folder to "~/…" (paths that end up in
	// ~/.ssh/config and similar files that expand "~" themselves).
	Home bool `json:"home"`
}

// Service is exposed to the frontend as PathPickService.
type Service struct {
	home func() (string, error)
}

// NewService creates the picker service.
func NewService() *Service {
	return &Service{home: os.UserHomeDir}
}

// Pick shows the native picker. It returns "" when the user cancels.
func (s *Service) Pick(opts Options) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("application not initialized")
	}
	title := opts.Title
	if title == "" {
		title = "Choose"
	}
	dlg := app.Dialog.OpenFile().
		SetTitle(title).
		CanChooseFiles(opts.Kind != "dir").
		CanChooseDirectories(opts.Kind == "dir" || opts.Kind == "any").
		CanCreateDirectories(opts.Kind != "file").
		// .env files, ~/.ssh keys and similar are dotfiles: hidden by default on macOS.
		ShowHiddenFiles(true).
		ResolvesAliases(true)
	if dir := s.startDir(opts); dir != "" {
		dlg.SetDirectory(dir)
	}
	selected, err := dlg.PromptForSingleSelection()
	if err != nil || selected == "" {
		return "", err
	}
	return s.format(selected, opts), nil
}

// SaveOptions describes one "Save As" request.
type SaveOptions struct {
	Title string `json:"title"`
	// FileName is the suggested file name.
	FileName string `json:"fileName"`
	// StartDir is where the dialog opens ("~" allowed). Empty: the system default.
	StartDir string `json:"startDir"`
}

// PickSave shows the native "Save As" dialog and returns the chosen absolute path,
// or "" when the user cancels.
func (s *Service) PickSave(opts SaveOptions) (string, error) {
	app := application.Get()
	if app == nil {
		return "", errors.New("application not initialized")
	}
	title := opts.Title
	if title == "" {
		title = "Save"
	}
	dlg := app.Dialog.SaveFile().
		SetMessage(title).
		SetButtonText("Save").
		CanCreateDirectories(true).
		AllowsOtherFileTypes(true)
	if opts.FileName != "" {
		dlg.SetFilename(opts.FileName)
	}
	if dir := s.expand(opts.StartDir, ""); dir != "" {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			dlg.SetDirectory(dir)
		}
	}
	return dlg.PromptForSingleSelection()
}

// expand turns "~", "~/x" and root-relative paths into absolute ones.
func (s *Service) expand(p, root string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		h, err := s.home()
		if err != nil {
			return ""
		}
		return filepath.Join(h, p[1:])
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if root == "" {
		return ""
	}
	return filepath.Join(root, p)
}

// startDir picks the folder the dialog opens in: the field's value (its folder when it is
// a file, or the nearest existing parent), else StartDir, else the project root.
func (s *Service) startDir(opts Options) string {
	for _, cand := range []string{opts.Value, opts.StartDir, opts.Root} {
		p := s.expand(cand, opts.Root)
		for p != "" {
			if st, err := os.Stat(p); err == nil {
				if st.IsDir() {
					return p
				}
			}
			parent := filepath.Dir(p)
			if parent == p {
				break
			}
			p = parent
		}
	}
	return ""
}

// format converts the chosen absolute path into what the field stores.
func (s *Service) format(selected string, opts Options) string {
	sel := filepath.Clean(selected)
	if opts.Root != "" {
		if rel, err := filepath.Rel(filepath.Clean(opts.Root), sel); err == nil &&
			rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	if opts.Home {
		if h, err := s.home(); err == nil && h != "" {
			if rel, err := filepath.Rel(h, sel); err == nil && rel != "." &&
				rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "~/" + filepath.ToSlash(rel)
			}
		}
	}
	return sel
}
