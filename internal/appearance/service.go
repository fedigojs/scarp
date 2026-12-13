package appearance

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// EventChanged fires (without data) when anything in the themes or icons
// folder changes; the frontend then reloads both lists.
const EventChanged = "appearance:changed"

// Service is bound to the frontend.
type Service struct {
	base string // <UserConfigDir>/scarp; "" when the OS has none

	mu      sync.Mutex
	watcher *fsnotify.Watcher
	timer   *time.Timer
	emit    func() // test seam; nil = Wails event
}

func NewService() *Service {
	base := ""
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		base = filepath.Join(dir, "scarp")
	}
	return &Service{base: base}
}

func (s *Service) themesDir() string {
	if s.base == "" {
		return ""
	}
	return filepath.Join(s.base, "themes")
}

func (s *Service) iconsDir() string {
	if s.base == "" {
		return ""
	}
	return filepath.Join(s.base, "icons")
}

// Themes lists the user's theme files. It also starts watching the folders,
// so edits show up without a restart.
func (s *Service) Themes() ThemeList {
	s.ensureWatching()
	return LoadThemes(s.themesDir())
}

// IconPacks lists the user's icon packs.
func (s *Service) IconPacks() IconPackList {
	s.ensureWatching()
	return LoadIconPacks(s.iconsDir())
}

// OpenThemesFolder creates the themes folder if needed and shows it in the
// file manager.
func (s *Service) OpenThemesFolder() error { return s.openDir(s.themesDir()) }

// OpenIconsFolder creates the icons folder if needed and shows it in the file
// manager.
func (s *Service) OpenIconsFolder() error { return s.openDir(s.iconsDir()) }

func (s *Service) openDir(dir string) error {
	if dir == "" {
		return os.ErrNotExist
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	s.ensureWatching()
	s.mu.Lock()
	if s.watcher != nil {
		s.addWatchesLocked() // the folder may not have existed when watching started
	}
	s.mu.Unlock()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", dir)
	case "windows":
		cmd = exec.Command("explorer", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// ensureWatching starts one watcher over the config folder, both content
// folders and every pack folder. Folders created later are picked up on the
// next change event.
func (s *Service) ensureWatching() {
	if s.base == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watcher != nil {
		return
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	s.watcher = w
	s.addWatchesLocked()
	go s.loop(w)
}

func (s *Service) addWatchesLocked() {
	w := s.watcher
	_ = w.Add(s.base)
	for _, dir := range []string{s.themesDir(), s.iconsDir()} {
		_ = w.Add(dir)
	}
	if entries, err := os.ReadDir(s.iconsDir()); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				_ = w.Add(filepath.Join(s.iconsDir(), e.Name()))
			}
		}
	}
}

func (s *Service) loop(w *fsnotify.Watcher) {
	for {
		select {
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if !s.relevant(ev.Name) {
				continue
			}
			s.mu.Lock()
			if ev.Has(fsnotify.Create) {
				// A new themes/icons folder or a new pack folder.
				s.addWatchesLocked()
			}
			// Editors save in bursts (temp file, rename, chmod): wait for quiet.
			if s.timer != nil {
				s.timer.Stop()
			}
			s.timer = time.AfterFunc(250*time.Millisecond, s.fire)
			s.mu.Unlock()
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		}
	}
}

// relevant ignores everything in the config folder except the two content
// folders (it also holds settings and history that change all the time).
func (s *Service) relevant(path string) bool {
	if filepath.Dir(path) == s.base {
		return path == s.themesDir() || path == s.iconsDir()
	}
	return true
}

func (s *Service) fire() {
	s.mu.Lock()
	fn := s.emit
	s.mu.Unlock()
	if fn != nil {
		fn()
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventChanged)
	}
}

// stop ends the watcher (tests).
func (s *Service) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watcher != nil {
		_ = s.watcher.Close()
		s.watcher = nil
	}
	if s.timer != nil {
		s.timer.Stop()
	}
}
