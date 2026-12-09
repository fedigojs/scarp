package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	// EventFSChange is emitted whenever a watched file or directory changes on disk.
	EventFSChange = "workspace:fs-change"

	maxReadableFileSize = 10 * 1024 * 1024 // 10 MiB
	defaultQuickLimit   = 5000
	selfWriteGrace      = 350 * time.Millisecond
)

var ignoredQuickOpenDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"target":       true,
	".svelte-kit":  true,
	".next":        true,
	".nuxt":        true,
	"vendor":       true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	".idea":        true,
	".vscode":      true,
	"bin":          true,
}

// WorkspaceInfo describes the currently open workspace folder.
type WorkspaceInfo struct {
	Root      string `json:"root"`
	Name      string `json:"name"`
	IsGitRepo bool   `json:"isGitRepo"`
}

// FileEntry represents a single item inside a directory listing.
type FileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
}

// FileContent holds file contents and metadata returned by ReadFile/WriteFile.
type FileContent struct {
	Path     string `json:"path"`
	RelPath  string `json:"relPath"`
	Name     string `json:"name"`
	Content  string `json:"content"`
	Size     int64  `json:"size"`
	ModTime  int64  `json:"modTime"`
	IsBinary bool   `json:"isBinary"`
	Language string `json:"language"`
}

// FileChangeEvent is emitted to the frontend when watched paths change externally.
type FileChangeEvent struct {
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
	Op      string `json:"op"`
	IsDir   bool   `json:"isDir"`
}

// QuickOpenEntry is a compact file item used by Cmd+P Quick Open.
type QuickOpenEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
}

// Service exposes workspace filesystem operations and file watching to Wails.
type Service struct {
	mu           sync.RWMutex
	root         string
	watcher      *fsnotify.Watcher
	watchedDirs  map[string]bool
	stopCh       chan struct{}
	recentWrites map[string]time.Time
	emitFn       func(ev FileChangeEvent)
}

// NewService creates a WorkspaceService.
func NewService() *Service {
	return &Service{
		watchedDirs:  make(map[string]bool),
		recentWrites: make(map[string]time.Time),
	}
}

// setEmitter overrides the event emitter (used in unit tests).
func (s *Service) setEmitter(fn func(ev FileChangeEvent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitFn = fn
}

// OpenFolderDialog opens the native OS directory picker and opens the chosen folder.
func (s *Service) OpenFolderDialog() (*WorkspaceInfo, error) {
	app := application.Get()
	if app == nil {
		return nil, errors.New("application not initialized")
	}

	dlg := app.Dialog.OpenFile().
		SetTitle("Open Workspace Folder").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(true)

	s.mu.RLock()
	currentRoot := s.root
	s.mu.RUnlock()
	if currentRoot != "" {
		dlg.SetDirectory(filepath.Dir(currentRoot))
	}

	selected, err := dlg.PromptForSingleSelection()
	if err != nil {
		return nil, err
	}
	if selected == "" {
		// User cancelled dialog.
		return s.GetWorkspace(), nil
	}

	return s.OpenFolder(selected)
}

// OpenFolder sets the active workspace root and starts watching it for external changes.
func (s *Service) OpenFolder(path string) (*WorkspaceInfo, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("folder path is empty")
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = resolved
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("stat folder: %w", err)
	}
	if !info.IsDir() {
		return nil, errors.New("selected path is not a directory")
	}

	s.resetWatcher(absPath)

	return s.workspaceInfoLocked(absPath), nil
}

// GetWorkspace returns the active workspace, or nil if no folder is open.
func (s *Service) GetWorkspace() *WorkspaceInfo {
	s.mu.RLock()
	root := s.root
	s.mu.RUnlock()
	if root == "" {
		return nil
	}
	return s.workspaceInfoLocked(root)
}

// GetDefaultFolder returns the current working directory if accessible.
func (s *Service) GetDefaultFolder() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return wd
}

// ListDir lists direct children of dirPath (or workspace root if dirPath is empty).
func (s *Service) ListDir(dirPath string, showHidden bool) ([]FileEntry, error) {
	s.mu.RLock()
	root := s.root
	s.mu.RUnlock()

	if root == "" {
		return nil, errors.New("no workspace open")
	}

	target := root
	if strings.TrimSpace(dirPath) != "" {
		var err error
		target, err = s.resolveInsideRoot(dirPath)
		if err != nil {
			return nil, err
		}
	}

	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, fmt.Errorf("read dir: %w", err)
	}

	s.watchDir(target)

	result := make([]FileEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" || name == ".DS_Store" {
			continue
		}
		if !showHidden && strings.HasPrefix(name, ".") {
			// Keep common project dotfiles visible even when showHidden is false?
			// Wait: if showHidden is true (our IDE default), all dotfiles except .git/.DS_Store are shown.
			continue
		}

		fullPath := filepath.Join(target, name)
		relPath, err := filepath.Rel(root, fullPath)
		if err != nil {
			relPath = name
		}

		var size int64
		var modTime int64
		if fi, err := entry.Info(); err == nil {
			size = fi.Size()
			modTime = fi.ModTime().UnixMilli()
		}

		result = append(result, FileEntry{
			Name:    name,
			Path:    fullPath,
			RelPath: filepath.ToSlash(relPath),
			IsDir:   entry.IsDir(),
			Size:    size,
			ModTime: modTime,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].IsDir != result[j].IsDir {
			return result[i].IsDir
		}
		li := strings.ToLower(result[i].Name)
		lj := strings.ToLower(result[j].Name)
		if li != lj {
			return li < lj
		}
		return result[i].Name < result[j].Name
	})

	return result, nil
}

// ReadFile reads a file within the workspace and returns its text content and metadata.
func (s *Service) ReadFile(filePath string) (*FileContent, error) {
	resolved, err := s.resolveInsideRoot(filePath)
	if err != nil {
		return nil, err
	}

	fi, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("stat file: %w", err)
	}
	if fi.IsDir() {
		return nil, errors.New("cannot read directory as file")
	}
	if fi.Size() > maxReadableFileSize {
		return nil, fmt.Errorf("file exceeds %.0f MiB limit", float64(maxReadableFileSize)/(1024*1024))
	}

	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	s.watchDir(filepath.Dir(resolved))

	rel := s.relPath(resolved)
	isBin := isBinaryData(raw)
	content := ""
	if !isBin {
		content = string(raw)
	}

	return &FileContent{
		Path:     resolved,
		RelPath:  rel,
		Name:     filepath.Base(resolved),
		Content:  content,
		Size:     fi.Size(),
		ModTime:  fi.ModTime().UnixMilli(),
		IsBinary: isBin,
		Language: DetectLanguage(resolved),
	}, nil
}

// WriteFile saves content to a file inside the workspace.
func (s *Service) WriteFile(filePath string, content string) (*FileContent, error) {
	resolved, err := s.resolveInsideRoot(filePath)
	if err != nil {
		return nil, err
	}

	perm := fs.FileMode(0o644)
	if fi, err := os.Stat(resolved); err == nil {
		if fi.IsDir() {
			return nil, errors.New("cannot write to directory")
		}
		perm = fi.Mode().Perm()
	}

	s.markSelfWrite(resolved)

	if err := os.WriteFile(resolved, []byte(content), perm); err != nil {
		return nil, fmt.Errorf("write file: %w", err)
	}

	fi, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("stat saved file: %w", err)
	}

	return &FileContent{
		Path:     resolved,
		RelPath:  s.relPath(resolved),
		Name:     filepath.Base(resolved),
		Content:  content,
		Size:     fi.Size(),
		ModTime:  fi.ModTime().UnixMilli(),
		IsBinary: false,
		Language: DetectLanguage(resolved),
	}, nil
}

// CreateFile creates an empty file inside parentDir (or workspace root if empty).
func (s *Service) CreateFile(parentDir string, name string) (*FileEntry, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" || strings.ContainsAny(cleanName, `/\`) {
		return nil, errors.New("invalid file name")
	}

	dir, err := s.resolveParentDir(parentDir)
	if err != nil {
		return nil, err
	}

	target := filepath.Join(dir, cleanName)
	if _, err := os.Stat(target); err == nil {
		return nil, fmt.Errorf("already exists: %s", cleanName)
	}

	s.markSelfWrite(target)
	if err := os.WriteFile(target, []byte{}, 0o644); err != nil {
		return nil, fmt.Errorf("create file: %w", err)
	}

	fi, err := os.Stat(target)
	if err != nil {
		return nil, err
	}

	return &FileEntry{
		Name:    cleanName,
		Path:    target,
		RelPath: s.relPath(target),
		IsDir:   false,
		Size:    fi.Size(),
		ModTime: fi.ModTime().UnixMilli(),
	}, nil
}

// CreateDir creates a subdirectory inside parentDir (or workspace root if empty).
func (s *Service) CreateDir(parentDir string, name string) (*FileEntry, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" || strings.ContainsAny(cleanName, `/\`) {
		return nil, errors.New("invalid folder name")
	}

	dir, err := s.resolveParentDir(parentDir)
	if err != nil {
		return nil, err
	}

	target := filepath.Join(dir, cleanName)
	if _, err := os.Stat(target); err == nil {
		return nil, fmt.Errorf("already exists: %s", cleanName)
	}

	if err := os.Mkdir(target, 0o755); err != nil {
		return nil, fmt.Errorf("create dir: %w", err)
	}

	fi, err := os.Stat(target)
	if err != nil {
		return nil, err
	}

	return &FileEntry{
		Name:    cleanName,
		Path:    target,
		RelPath: s.relPath(target),
		IsDir:   true,
		Size:    fi.Size(),
		ModTime: fi.ModTime().UnixMilli(),
	}, nil
}

// RenamePath renames a file or directory within its parent folder.
func (s *Service) RenamePath(oldPath string, newName string) (*FileEntry, error) {
	cleanName := strings.TrimSpace(newName)
	if cleanName == "" || strings.ContainsAny(cleanName, `/\`) {
		return nil, errors.New("invalid new name")
	}

	resolvedOld, err := s.resolveInsideRoot(oldPath)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	root := s.root
	s.mu.RUnlock()
	if resolvedOld == root {
		return nil, errors.New("cannot rename workspace root")
	}

	newPath := filepath.Join(filepath.Dir(resolvedOld), cleanName)
	if _, err := os.Stat(newPath); err == nil {
		return nil, fmt.Errorf("target already exists: %s", cleanName)
	}

	if err := os.Rename(resolvedOld, newPath); err != nil {
		return nil, fmt.Errorf("rename: %w", err)
	}

	fi, err := os.Stat(newPath)
	if err != nil {
		return nil, err
	}

	return &FileEntry{
		Name:    cleanName,
		Path:    newPath,
		RelPath: s.relPath(newPath),
		IsDir:   fi.IsDir(),
		Size:    fi.Size(),
		ModTime: fi.ModTime().UnixMilli(),
	}, nil
}

// DeletePath removes a file or directory strictly inside the workspace root.
func (s *Service) DeletePath(targetPath string) error {
	resolved, err := s.resolveInsideRoot(targetPath)
	if err != nil {
		return err
	}

	s.mu.RLock()
	root := s.root
	s.mu.RUnlock()
	if resolved == root {
		return errors.New("cannot delete workspace root")
	}

	return os.RemoveAll(resolved)
}

// ListAllFiles walks the workspace recursively for Quick Open (Cmd+P), skipping heavy build/vendor folders.
func (s *Service) ListAllFiles(limit int) ([]QuickOpenEntry, error) {
	s.mu.RLock()
	root := s.root
	s.mu.RUnlock()

	if root == "" {
		return nil, errors.New("no workspace open")
	}
	if limit <= 0 {
		limit = defaultQuickLimit
	}

	var results []QuickOpenEntry
	errStop := errors.New("limit reached")

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if ignoredQuickOpenDirs[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if name == ".DS_Store" {
			return nil
		}

		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		results = append(results, QuickOpenEntry{
			Name:    name,
			Path:    p,
			RelPath: filepath.ToSlash(rel),
		})
		if len(results) >= limit {
			return errStop
		}
		return nil
	})

	if err != nil && !errors.Is(err, errStop) {
		return nil, err
	}

	return results, nil
}

// Close shuts down the filesystem watcher cleanly.
func (s *Service) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeWatcherLocked()
}

func (s *Service) resetWatcher(newRoot string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.closeWatcherLocked()
	s.root = newRoot
	s.watchedDirs = make(map[string]bool)

	w, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	s.watcher = w
	stopCh := make(chan struct{})
	s.stopCh = stopCh

	if err := w.Add(newRoot); err == nil {
		s.watchedDirs[newRoot] = true
	}

	go s.watchLoop(w, stopCh)
}

func (s *Service) closeWatcherLocked() {
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	if s.watcher != nil {
		_ = s.watcher.Close()
		s.watcher = nil
	}
}

func (s *Service) watchDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watcher == nil || s.watchedDirs[dir] {
		return
	}
	if err := s.watcher.Add(dir); err == nil {
		s.watchedDirs[dir] = true
	}
}

func (s *Service) watchLoop(w *fsnotify.Watcher, stopCh chan struct{}) {
	for {
		select {
		case <-stopCh:
			return
		case event, ok := <-w.Events:
			if !ok {
				return
			}
			s.handleFSEvent(event)
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		}
	}
}

func (s *Service) handleFSEvent(event fsnotify.Event) {
	cleanPath := filepath.Clean(event.Name)
	base := filepath.Base(cleanPath)
	if base == ".DS_Store" || strings.HasPrefix(base, ".git") {
		return
	}

	op := ""
	switch {
	case event.Has(fsnotify.Create):
		op = "create"
	case event.Has(fsnotify.Write):
		op = "write"
	case event.Has(fsnotify.Remove):
		op = "remove"
	case event.Has(fsnotify.Rename):
		op = "rename"
	default:
		return
	}

	if op == "write" && s.isRecentSelfWrite(cleanPath) {
		return
	}

	isDir := false
	if fi, err := os.Stat(cleanPath); err == nil {
		isDir = fi.IsDir()
	}

	ev := FileChangeEvent{
		Path:    cleanPath,
		RelPath: s.relPath(cleanPath),
		Op:      op,
		IsDir:   isDir,
	}

	s.mu.RLock()
	emitFn := s.emitFn
	s.mu.RUnlock()

	if emitFn != nil {
		emitFn(ev)
		return
	}

	if app := application.Get(); app != nil {
		app.Event.Emit(EventFSChange, ev)
	}
}

func (s *Service) markSelfWrite(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recentWrites[filepath.Clean(path)] = time.Now()
}

func (s *Service) isRecentSelfWrite(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ts, ok := s.recentWrites[filepath.Clean(path)]
	if !ok {
		return false
	}
	if time.Since(ts) <= selfWriteGrace {
		return true
	}
	delete(s.recentWrites, filepath.Clean(path))
	return false
}

func (s *Service) resolveParentDir(parentDir string) (string, error) {
	s.mu.RLock()
	root := s.root
	s.mu.RUnlock()

	if root == "" {
		return "", errors.New("no workspace open")
	}
	if strings.TrimSpace(parentDir) == "" {
		return root, nil
	}
	resolved, err := s.resolveInsideRoot(parentDir)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return filepath.Dir(resolved), nil
	}
	return resolved, nil
}

func (s *Service) resolveInsideRoot(target string) (string, error) {
	s.mu.RLock()
	root := s.root
	s.mu.RUnlock()

	if root == "" {
		return "", errors.New("no workspace open")
	}

	clean := target
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(root, clean)
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}

	// Resolve symlinks if the file already exists; otherwise resolve parent.
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	} else if parentResolved, perr := filepath.EvalSymlinks(filepath.Dir(abs)); perr == nil {
		abs = filepath.Join(parentResolved, filepath.Base(abs))
	}

	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path is outside active workspace")
	}

	return abs, nil
}

func (s *Service) relPath(absPath string) string {
	s.mu.RLock()
	root := s.root
	s.mu.RUnlock()
	if root == "" {
		return absPath
	}
	rel, err := filepath.Rel(root, absPath)
	if err != nil {
		return absPath
	}
	return filepath.ToSlash(rel)
}

func (s *Service) workspaceInfoLocked(root string) *WorkspaceInfo {
	return &WorkspaceInfo{
		Root:      root,
		Name:      filepath.Base(root),
		IsGitRepo: hasGitRepo(root),
	}
}

func hasGitRepo(dir string) bool {
	cur := dir
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		cur = parent
	}
}

func isBinaryData(data []byte) bool {
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	return bytes.IndexByte(sample, 0) != -1
}

// DetectLanguage infers a canonical editor language id from a file path.
func DetectLanguage(filePath string) string {
	base := strings.ToLower(filepath.Base(filePath))
	switch base {
	case "go.mod", "go.sum":
		return "go"
	case "makefile", "gnumakefile":
		return "makefile"
	case "dockerfile":
		return "dockerfile"
	case "taskfile.yml", "taskfile.yaml":
		return "yaml"
	}

	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".go":
		return "go"
	case ".ts", ".mts", ".cts":
		return "typescript"
	case ".tsx":
		return "tsx"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".jsx":
		return "jsx"
	case ".svelte":
		return "svelte"
	case ".html", ".htm":
		return "html"
	case ".css", ".scss", ".less":
		return "css"
	case ".json", ".jsonc":
		return "json"
	case ".md", ".markdown":
		return "markdown"
	case ".py", ".pyi":
		return "python"
	case ".rs":
		return "rust"
	case ".yml", ".yaml":
		return "yaml"
	case ".sql":
		return "sql"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".toml":
		return "toml"
	default:
		return "plaintext"
	}
}
