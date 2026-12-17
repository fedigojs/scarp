// Package defaultapp makes Scarp the app macOS opens text and config files with (a double click
// in Finder), per kind of file, from Settings.
//
// macOS keeps the default app per content type (UTI), not per extension: an extension is
// resolved to its type at run time, so extensions without a system type (.toml, .svelte) get
// the dynamic type macOS made for them. Scarp can only become the default for types its
// Info.plist claims (CFBundleDocumentTypes), see build/darwin/Info.plist.
package defaultapp

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// FileKind is a row in Settings: a kind of file and its extensions.
type FileKind struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Exts  []string `json:"exts"`
}

// kinds are the files Settings offers. Every extension must be claimed in Info.plist.
// TypeScript is left out on purpose: macOS types .ts as an MPEG transport stream (video).
var kinds = []FileKind{
	{ID: "json", Label: "JSON", Exts: []string{"json"}},
	{ID: "text", Label: "Plain Text", Exts: []string{"txt"}},
	{ID: "markdown", Label: "Markdown", Exts: []string{"md", "markdown"}},
	{ID: "yaml", Label: "YAML", Exts: []string{"yaml", "yml"}},
	{ID: "toml", Label: "TOML", Exts: []string{"toml"}},
	{ID: "xml", Label: "XML", Exts: []string{"xml"}},
	{ID: "csv", Label: "CSV", Exts: []string{"csv"}},
	{ID: "log", Label: "Log", Exts: []string{"log"}},
	{ID: "config", Label: "Config (.ini, .conf, .cfg, .env)", Exts: []string{"ini", "conf", "cfg", "env"}},
	{ID: "shell", Label: "Shell Script", Exts: []string{"sh", "bash", "zsh"}},
	{ID: "python", Label: "Python", Exts: []string{"py"}},
	{ID: "javascript", Label: "JavaScript", Exts: []string{"js", "mjs", "cjs"}},
	{ID: "go", Label: "Go", Exts: []string{"go"}},
	{ID: "rust", Label: "Rust", Exts: []string{"rs"}},
	{ID: "sql", Label: "SQL", Exts: []string{"sql"}},
}

// KindStatus is a FileKind with the app that opens it now.
type KindStatus struct {
	FileKind
	// App is the name of the app that opens these files now ("" when none is set).
	App string `json:"app"`
	// IsScarp tells whether Scarp opens all of them.
	IsScarp bool `json:"isScarp"`
}

// State is what Settings shows.
type State struct {
	// Supported is false where default apps cannot be set from Scarp (Linux).
	Supported bool `json:"supported"`
	// ViaSystemSettings: the user picks Scarp in the system's own settings (Windows); Scarp
	// only registers itself and opens that page.
	ViaSystemSettings bool `json:"viaSystemSettings"`
	// Reason says why changing is unavailable ("" when it is).
	Reason string       `json:"reason"`
	Kinds  []KindStatus `json:"kinds"`
}

// platform is what the OS does; macOS in platform_darwin.go, a stub elsewhere.
type platform interface {
	supported() bool
	// appBundle is the path of Scarp's .app ("" when not running from one).
	appBundle() string
	typeForExt(ext string) string
	defaultAppFor(uti string) string
	setDefault(uti string) error
	// viaSystemSettings: apps cannot set defaults, the user does it in system settings.
	viaSystemSettings() bool
	// register makes Scarp known as an editor for its files (Windows; no-op elsewhere).
	register() error
	// openSystemSettings opens the system page where the user picks default apps.
	openSystemSettings() error
}

// Service is exposed to the frontend as DefaultAppService.
type Service struct {
	os platform
}

// NewService creates the service for this OS.
func NewService() *Service {
	return &Service{os: newPlatform()}
}

// GetState lists the kinds of files and which app opens each now.
func (s *Service) GetState() State {
	st := State{
		Supported:         s.os.supported(),
		ViaSystemSettings: s.os.viaSystemSettings(),
		Kinds:             make([]KindStatus, 0, len(kinds)),
	}
	if !st.Supported {
		st.Reason = "Default apps can be changed from Scarp on macOS and Windows only."
		for _, k := range kinds {
			st.Kinds = append(st.Kinds, KindStatus{FileKind: k})
		}
		return st
	}
	bundle := s.os.appBundle()
	if bundle == "" {
		st.Reason = "Scarp is not running from its app bundle, so it cannot be made the default app."
	}
	for _, k := range kinds {
		ks := KindStatus{FileKind: k}
		apps := map[string]bool{}
		scarpAll := bundle != ""
		for _, uti := range s.typesOf(k) {
			app := s.os.defaultAppFor(uti)
			if app == "" || !samePath(app, bundle) {
				scarpAll = false
			}
			if app != "" && ks.App == "" {
				ks.App = appName(app)
			}
			apps[app] = true
		}
		ks.IsScarp = scarpAll && len(apps) > 0
		if ks.IsScarp {
			ks.App = "Scarp"
		}
		st.Kinds = append(st.Kinds, ks)
	}
	return st
}

// MakeDefault makes Scarp open the given kinds of files. Every kind is tried; the error names
// those that failed. macOS may ask the user to confirm.
func (s *Service) MakeDefault(ids []string) (State, error) {
	if !s.os.supported() {
		return s.GetState(), errors.New("default apps can be changed from Scarp on macOS and Windows only")
	}
	if s.os.appBundle() == "" {
		return s.GetState(), errors.New("scarp is not running from its app bundle")
	}
	if s.os.viaSystemSettings() {
		// Windows: register (again, in case the exe moved), then let the user pick Scarp.
		if err := s.os.register(); err != nil {
			return s.GetState(), fmt.Errorf("register Scarp for its files: %w", err)
		}
		if err := s.os.openSystemSettings(); err != nil {
			return s.GetState(), fmt.Errorf("open Default apps settings: %w", err)
		}
		return s.GetState(), nil
	}
	var failed []string
	for _, id := range ids {
		k, ok := kindByID(id)
		if !ok {
			return s.GetState(), fmt.Errorf("unknown kind of file %q", id)
		}
		types := s.typesOf(k)
		if len(types) == 0 {
			failed = append(failed, k.Label+": macOS knows no type for it")
			continue
		}
		for _, uti := range types {
			if err := s.os.setDefault(uti); err != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", k.Label, err))
				break
			}
		}
	}
	if len(failed) > 0 {
		return s.GetState(), errors.New(strings.Join(failed, "; "))
	}
	return s.GetState(), nil
}

// typesOf resolves a kind's extensions to content types, each once (.yaml and .yml are one).
func (s *Service) typesOf(k FileKind) []string {
	var out []string
	seen := map[string]bool{}
	for _, ext := range k.Exts {
		uti := s.os.typeForExt(ext)
		if uti == "" || seen[uti] {
			continue
		}
		seen[uti] = true
		out = append(out, uti)
	}
	return out
}

// Register makes Scarp known to the OS as an editor for its files (main.go at start; not
// exposed to the UI). Only Windows needs it: macOS reads the app's Info.plist.
func Register(s *Service) error {
	return s.os.register()
}

func kindByID(id string) (FileKind, bool) {
	for _, k := range kinds {
		if k.ID == id {
			return k, true
		}
	}
	return FileKind{}, false
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ra, rb := a, b
	if r, err := filepath.EvalSymlinks(a); err == nil {
		ra = r
	}
	if r, err := filepath.EvalSymlinks(b); err == nil {
		rb = r
	}
	return filepath.Clean(ra) == filepath.Clean(rb)
}

func appName(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".app")
}
