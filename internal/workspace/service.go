package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"scarp/internal/fsutil"

	"github.com/fsnotify/fsnotify"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	// EventFSChange is emitted whenever a watched file or directory changes on disk.
	EventFSChange = "workspace:fs-change"

	maxReadableFileSize = 10 * 1024 * 1024  // 10 MiB for text files
	maxMediaFileSize    = 100 * 1024 * 1024 // 100 MiB for images, PDFs, Excel workbooks, audio & video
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

// WorkspaceInfo describes an open workspace folder.
type WorkspaceInfo struct {
	Root      string `json:"root"`
	Name      string `json:"name"`
	IsGitRepo bool   `json:"isGitRepo"`
}

// WorkspacesSnapshot is the full set of open project tabs and the active one.
type WorkspacesSnapshot struct {
	Workspaces []WorkspaceInfo `json:"workspaces"`
	ActiveRoot string          `json:"activeRoot"`
	Recent     []WorkspaceInfo `json:"recent"`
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
	WorkspaceRoot string `json:"workspaceRoot"`
	Path          string `json:"path"`
	RelPath       string `json:"relPath"`
	Op            string `json:"op"`
	IsDir         bool   `json:"isDir"`
}

// QuickOpenEntry is a compact file item used by Cmd+P Quick Open.
type QuickOpenEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	RelPath string `json:"relPath"`
}

type persistedProjects struct {
	OpenRoots  []string `json:"openRoots"`
	ActiveRoot string   `json:"activeRoot"`
	Recent     []string `json:"recent"`
}

// SnapshotRecorder receives saved file contents for Local History tracking.
type SnapshotRecorder interface {
	RecordSnapshot(workspaceRoot string, relPath string, content string, label string) error
}

// Service exposes multi-workspace filesystem operations and file watching to Wails.
type Service struct {
	mu          sync.RWMutex
	openOrder   []string
	openSet     map[string]bool
	activeRoot  string
	recentRoots []string
	statePath   string
	watcher     *fsnotify.Watcher
	watchedDirs map[string]string // dirPath -> workspaceRoot
	// fileDirs are folders watched for an open file's sake: collapsing them in the tree must
	// not stop the file's external change notices.
	fileDirs     map[string]bool
	stopCh       chan struct{}
	recentWrites map[string]time.Time
	emitFn       func(ev FileChangeEvent)
	recorder     SnapshotRecorder
	// looseFiles are the files in the "Files" tab (see loose.go): the only paths outside open
	// projects that ReadFile and WriteFile accept.
	looseFiles map[string]bool
	// scratchRoot is the resolved scratch folder in use ("" = none), for the file watcher;
	// scratchMu keeps its creates, moves and saves from interleaving (see scratches.go).
	scratchRoot string
	scratchMu   sync.Mutex
	// moveToTrash replaces the system Trash in tests.
	moveToTrash func(path string) error
}

// NewService creates a multi-workspace Service with persistent recent/open projects.
func NewService(recorder SnapshotRecorder) *Service {
	s := &Service{
		openSet:      make(map[string]bool),
		watchedDirs:  make(map[string]string),
		fileDirs:     make(map[string]bool),
		recentWrites: make(map[string]time.Time),
		statePath:    defaultStatePath(),
		recorder:     recorder,
	}
	s.ensureWatcherLocked()
	s.loadPersistedState()
	return s
}

func newServiceWithStatePath(statePath string) *Service {
	s := &Service{
		openSet:      make(map[string]bool),
		watchedDirs:  make(map[string]string),
		fileDirs:     make(map[string]bool),
		recentWrites: make(map[string]time.Time),
		statePath:    statePath,
	}
	s.ensureWatcherLocked()
	if statePath != "" {
		s.loadPersistedState()
	}
	return s
}

// setEmitter overrides the event emitter (used in unit tests).
func (s *Service) setEmitter(fn func(ev FileChangeEvent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitFn = fn
}

// OpenFolderDialog opens the native OS directory picker and adds/activates the chosen project tab.
func (s *Service) OpenFolderDialog() (*WorkspaceInfo, error) {
	app := application.Get()
	if app == nil {
		return nil, errors.New("application not initialized")
	}

	dlg := app.Dialog.OpenFile().
		SetTitle("Open Project Folder").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(true)

	s.mu.RLock()
	currentRoot := s.activeRoot
	s.mu.RUnlock()
	if currentRoot != "" {
		dlg.SetDirectory(filepath.Dir(currentRoot))
	}

	selected, err := dlg.PromptForSingleSelection()
	if err != nil {
		return nil, err
	}
	if selected == "" {
		return s.GetWorkspace(), nil
	}

	return s.OpenFolder(selected)
}

// OpenFolder opens a project folder in a tab (or focuses it if already open) and starts watching it.
func (s *Service) OpenFolder(path string) (*WorkspaceInfo, error) {
	absPath, err := normalizeDirPath(path)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	s.ensureWatcherLocked()
	if !s.openSet[absPath] {
		s.openSet[absPath] = true
		s.openOrder = append(s.openOrder, absPath)
	}
	s.activeRoot = absPath
	s.addRecentLocked(absPath)
	s.watchDirLocked(absPath, absPath)
	s.savePersistedStateLocked()
	info := makeWorkspaceInfo(absPath)
	s.mu.Unlock()

	return &info, nil
}

// SwitchWorkspace switches the active project tab to an already-open workspace root.
func (s *Service) SwitchWorkspace(root string) (*WorkspaceInfo, error) {
	absPath, err := normalizeDirPath(root)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.openSet[absPath] {
		s.openSet[absPath] = true
		s.openOrder = append(s.openOrder, absPath)
		s.watchDirLocked(absPath, absPath)
	}
	s.activeRoot = absPath
	s.addRecentLocked(absPath)
	s.savePersistedStateLocked()
	info := makeWorkspaceInfo(absPath)
	return &info, nil
}

// CloseWorkspace closes a project tab and switches activeRoot to a neighboring open project if any.
func (s *Service) CloseWorkspace(root string) (*WorkspacesSnapshot, error) {
	absPath := filepath.Clean(root)
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = resolved
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.openSet[absPath] {
		snap := s.snapshotLocked()
		return &snap, nil
	}

	idx := -1
	nextOrder := make([]string, 0, len(s.openOrder)-1)
	for i, r := range s.openOrder {
		if r == absPath {
			idx = i
			continue
		}
		nextOrder = append(nextOrder, r)
	}
	delete(s.openSet, absPath)
	s.openOrder = nextOrder

	// Unwatch directories owned by the closed workspace.
	if s.watcher != nil {
		for dir, owner := range s.watchedDirs {
			if owner == absPath {
				_ = s.watcher.Remove(dir)
				delete(s.watchedDirs, dir)
				delete(s.fileDirs, dir)
			}
		}
	}

	if s.activeRoot == absPath {
		if len(s.openOrder) == 0 {
			s.activeRoot = ""
		} else {
			nextIdx := idx
			if nextIdx >= len(s.openOrder) {
				nextIdx = len(s.openOrder) - 1
			}
			s.activeRoot = s.openOrder[nextIdx]
		}
	}

	s.savePersistedStateLocked()
	snap := s.snapshotLocked()
	return &snap, nil
}

// RemoveRecent takes root off the Recent Projects list. It only edits the list: the folder on
// disk is never touched and an open tab for root stays open. root may name a folder that no
// longer exists, so it is matched as given (cleaned) and also after resolving symlinks.
func (s *Service) RemoveRecent(root string) (*WorkspacesSnapshot, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("folder path is empty")
	}
	match := map[string]bool{filepath.Clean(root): true}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		match[filepath.Clean(resolved)] = true
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	next := make([]string, 0, len(s.recentRoots))
	for _, r := range s.recentRoots {
		if !match[r] {
			next = append(next, r)
		}
	}
	if len(next) != len(s.recentRoots) {
		s.recentRoots = next
		s.savePersistedStateLocked()
	}
	snap := s.snapshotLocked()
	return &snap, nil
}

// GetWorkspaces returns all open project tabs, the active root, and recent projects.
func (s *Service) GetWorkspaces() *WorkspacesSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap := s.snapshotLocked()
	return &snap
}

// GetWorkspace returns the active workspace, or nil if no folder is open.
func (s *Service) GetWorkspace() *WorkspaceInfo {
	s.mu.RLock()
	root := s.activeRoot
	s.mu.RUnlock()
	if root == "" {
		return nil
	}
	info := makeWorkspaceInfo(root)
	return &info
}

// GetDefaultFolder returns the current working directory if accessible.
func (s *Service) GetDefaultFolder() string {
	wd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return wd
}

// ListDir lists direct children of dirPath inside workspaceRoot (or active workspace if empty).
func (s *Service) ListDir(workspaceRoot string, dirPath string, showHidden bool) ([]FileEntry, error) {
	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return nil, err
	}

	target := root
	if strings.TrimSpace(dirPath) != "" {
		target, err = resolveInsideRoot(root, dirPath)
		if err != nil {
			return nil, err
		}
	}
	return s.listDirIn(root, target, showHidden)
}

// listDirIn lists and watches target, a resolved folder inside root.
func (s *Service) listDirIn(root string, target string, showHidden bool) ([]FileEntry, error) {
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, fmt.Errorf("read dir: %w", err)
	}

	s.watchDir(target, root)

	result := make([]FileEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if name == ".git" || name == ".DS_Store" {
			continue
		}
		if !showHidden && strings.HasPrefix(name, ".") {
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

// HasOpenWorkspace reports whether the given absolute root is currently registered as an open workspace.
func (s *Service) HasOpenWorkspace(root string) bool {
	if root == "" {
		return false
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	realAbs := abs
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		realAbs = r
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.openSet[abs] || s.openSet[realAbs] {
		return true
	}
	if s.scratchRoot != "" && realAbs == s.scratchRoot {
		return true
	}
	for k := range s.openSet {
		if rk, err := filepath.EvalSymlinks(k); err == nil && (rk == abs || rk == realAbs) {
			return true
		}
	}
	return false
}

// ReadFile reads a file within workspaceRoot (or active workspace if empty).
func (s *Service) ReadFile(workspaceRoot string, filePath string) (*FileContent, error) {
	root, resolved, err := s.resolveFileTarget(workspaceRoot, filePath)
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

	// Media files (images, PDFs, audio, video) are streamed directly via /__scarp_media__, and
	// Excel workbooks are read by the preview service,
	// without loading large binaries into JSON/memory.
	if isBinaryMediaExt(resolved) {
		if fi.Size() > maxMediaFileSize {
			return nil, fmt.Errorf("media file exceeds %.0f MiB limit", float64(maxMediaFileSize)/(1024*1024))
		}
		s.watchFileDir(filepath.Dir(resolved), root)
		return &FileContent{
			Path:     resolved,
			RelPath:  fileRelPath(root, resolved),
			Name:     filepath.Base(resolved),
			Content:  "",
			Size:     fi.Size(),
			ModTime:  fi.ModTime().UnixMilli(),
			IsBinary: true,
			Language: DetectLanguage(resolved),
		}, nil
	}

	if fi.Size() > maxReadableFileSize {
		return nil, fmt.Errorf("file exceeds %.0f MiB limit", float64(maxReadableFileSize)/(1024*1024))
	}

	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	s.watchFileDir(filepath.Dir(resolved), root)

	isBin := isBinaryData(raw)
	content := ""
	if !isBin {
		content = string(raw)
	}

	return &FileContent{
		Path:     resolved,
		RelPath:  fileRelPath(root, resolved),
		Name:     filepath.Base(resolved),
		Content:  content,
		Size:     fi.Size(),
		ModTime:  fi.ModTime().UnixMilli(),
		IsBinary: isBin,
		Language: DetectLanguage(resolved),
	}, nil
}

func isBinaryMediaExt(filePath string) bool {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".bmp", ".avif", ".tif", ".tiff",
		".pdf",
		".xlsx", ".xlsm", ".xltx", ".xltm",
		".mp4", ".mov", ".webm", ".m4v", ".ogv",
		".mp3", ".wav", ".ogg", ".m4a", ".flac":
		return true
	default:
		return false
	}
}

// WriteFile saves content to a file inside workspaceRoot (or active workspace if empty).
func (s *Service) WriteFile(workspaceRoot string, filePath string, content string) (*FileContent, error) {
	root, resolved, err := s.resolveFileTarget(workspaceRoot, filePath)
	if err != nil {
		return nil, err
	}

	if root == ScratchesRoot {
		s.scratchMu.Lock()
		defer s.scratchMu.Unlock()
	}

	perm := fs.FileMode(0o644)
	if fi, err := os.Stat(resolved); err == nil {
		if fi.IsDir() {
			return nil, errors.New("cannot write to directory")
		}
		perm = fi.Mode().Perm()
	}

	s.markSelfWrite(resolved)

	if err := fsutil.WriteFileAtomic(resolved, []byte(content), perm); err != nil {
		return nil, fmt.Errorf("write file: %w", err)
	}

	fi, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("stat saved file: %w", err)
	}

	rel := fileRelPath(root, resolved)
	// Local History lives per project; files in the "Files" tab have none.
	switch {
	case s.recorder == nil || root == LooseFilesRoot:
	case root == ScratchesRoot:
		s.recordScratch(resolved, content)
	default:
		_ = s.recorder.RecordSnapshot(root, rel, content, "Saved")
	}

	return &FileContent{
		Path:     resolved,
		RelPath:  rel,
		Name:     filepath.Base(resolved),
		Content:  content,
		Size:     fi.Size(),
		ModTime:  fi.ModTime().UnixMilli(),
		IsBinary: false,
		Language: DetectLanguage(resolved),
	}, nil
}

// CreateFile creates an empty file inside parentDir (or workspaceRoot if empty).
func (s *Service) CreateFile(workspaceRoot string, parentDir string, name string) (*FileEntry, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" || strings.ContainsAny(cleanName, `/\`) {
		return nil, errors.New("invalid file name")
	}

	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return nil, err
	}
	dir, err := resolveParentDirIn(root, parentDir)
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
		RelPath: relPathFrom(root, target),
		IsDir:   false,
		Size:    fi.Size(),
		ModTime: fi.ModTime().UnixMilli(),
	}, nil
}

// CreateDir creates a subdirectory inside parentDir (or workspaceRoot if empty).
func (s *Service) CreateDir(workspaceRoot string, parentDir string, name string) (*FileEntry, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" || strings.ContainsAny(cleanName, `/\`) {
		return nil, errors.New("invalid folder name")
	}

	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return nil, err
	}
	dir, err := resolveParentDirIn(root, parentDir)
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
		RelPath: relPathFrom(root, target),
		IsDir:   true,
		Size:    fi.Size(),
		ModTime: fi.ModTime().UnixMilli(),
	}, nil
}

// RenamePath renames a file or directory within its parent folder.
func (s *Service) RenamePath(workspaceRoot string, oldPath string, newName string) (*FileEntry, error) {
	cleanName := strings.TrimSpace(newName)
	if cleanName == "" || strings.ContainsAny(cleanName, `/\`) {
		return nil, errors.New("invalid new name")
	}

	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return nil, err
	}
	return renameEntryIn(root, oldPath, cleanName)
}

// renameEntryIn renames an entry inside root; cleanName is a plain file name.
func renameEntryIn(root string, oldPath string, cleanName string) (*FileEntry, error) {
	// The entry itself is renamed: a symlink stays a symlink, its target keeps its name.
	resolvedOld, err := resolveEntryInsideRoot(root, oldPath)
	if err != nil {
		return nil, err
	}
	if resolvedOld == root {
		return nil, errors.New("cannot rename workspace root")
	}

	newPath := filepath.Join(filepath.Dir(resolvedOld), cleanName)
	if existing, err := os.Lstat(newPath); err == nil {
		// On a case-insensitive disk (macOS) "readme.md" -> "README.md" finds the file itself.
		oldInfo, oerr := os.Lstat(resolvedOld)
		if oerr != nil || !os.SameFile(oldInfo, existing) {
			return nil, fmt.Errorf("target already exists: %s", cleanName)
		}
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
		RelPath: relPathFrom(root, newPath),
		IsDir:   fi.IsDir(),
		Size:    fi.Size(),
		ModTime: fi.ModTime().UnixMilli(),
	}, nil
}

// DeletePath removes a file or directory strictly inside workspaceRoot.
func (s *Service) DeletePath(workspaceRoot string, targetPath string) error {
	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return err
	}
	// Delete the entry itself: for a symlink that is the link, never the folder it points to.
	resolved, err := resolveEntryInsideRoot(root, targetPath)
	if err != nil {
		return err
	}
	if resolved == root {
		return errors.New("cannot delete workspace root")
	}

	return os.RemoveAll(resolved)
}

// ListAllFiles walks workspaceRoot recursively for Quick Open (Cmd+P).
func (s *Service) ListAllFiles(workspaceRoot string, limit int) ([]QuickOpenEntry, error) {
	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = defaultQuickLimit
	}

	var results []QuickOpenEntry
	errStop := errors.New("limit reached")

	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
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
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	if s.watcher != nil {
		_ = s.watcher.Close()
		s.watcher = nil
	}
}

func (s *Service) ensureWatcherLocked() {
	if s.watcher != nil {
		return
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return
	}
	s.watcher = w
	stopCh := make(chan struct{})
	s.stopCh = stopCh
	go s.watchLoop(w, stopCh)
}

// watchDir starts watching dir. Adding a watch reads the whole folder (on macOS it opens every
// file in it), so it runs without the lock: events and other calls don't wait behind a large
// folder.
func (s *Service) watchDir(dir string, ownerRoot string) {
	s.mu.RLock()
	w := s.watcher
	_, done := s.watchedDirs[dir]
	s.mu.RUnlock()
	if w == nil || done {
		return
	}
	if err := w.Add(dir); err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watcher != w {
		return // closed meanwhile
	}
	if _, ok := s.watchedDirs[dir]; !ok {
		s.watchedDirs[dir] = ownerRoot
	}
}

// watchFileDir watches the folder of a file opened in an editor tab.
func (s *Service) watchFileDir(dir string, ownerRoot string) {
	s.mu.Lock()
	s.fileDirs[dir] = true
	s.mu.Unlock()
	s.watchDir(dir, ownerRoot)
}

// UnwatchDir stops watching a folder collapsed in the project tree. A folder stayed watched
// once listed, so opening node_modules once kept thousands of files watched, and their events
// coming, until the project closed. The project root and the folders of opened files stay
// watched.
func (s *Service) UnwatchDir(workspaceRoot string, dirPath string) {
	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil || strings.TrimSpace(dirPath) == "" {
		return
	}
	target, err := resolveInsideRoot(root, dirPath)
	if err != nil || target == root {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watcher == nil || s.fileDirs[target] || s.openSet[target] {
		return
	}
	if _, ok := s.watchedDirs[target]; !ok {
		return
	}
	_ = s.watcher.Remove(target)
	delete(s.watchedDirs, target)
}

func (s *Service) watchDirLocked(dir string, ownerRoot string) {
	if s.watcher == nil {
		return
	}
	if _, ok := s.watchedDirs[dir]; ok {
		return
	}
	if err := s.watcher.Add(dir); err == nil {
		s.watchedDirs[dir] = ownerRoot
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
	if base == ".DS_Store" || strings.HasPrefix(base, ".git") || fsutil.IsTempName(base) {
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

	if s.isRecentSelfWrite(cleanPath) {
		// Our own save: atomic saves surface as write, create, rename or remove (old inode)
		// depending on the platform backend. Drop them while the file is still there.
		if _, err := os.Stat(cleanPath); err == nil {
			return
		}
	}

	// A file in the "Files" tab gets its own notice: its folder may be watched for a project
	// too, and the project's notice would not reach the tab.
	if s.isLooseFile(cleanPath) {
		s.emitFSEvent(FileChangeEvent{
			WorkspaceRoot: LooseFilesRoot,
			Path:          cleanPath,
			RelPath:       fileRelPath(LooseFilesRoot, cleanPath),
			Op:            op,
		})
	}

	s.emitScratchEvent(cleanPath, op)

	ownerRoot := s.ownerRootFor(cleanPath)
	if ownerRoot == "" {
		return
	}

	isDir := false
	if fi, err := os.Stat(cleanPath); err == nil {
		isDir = fi.IsDir()
	}

	s.emitFSEvent(FileChangeEvent{
		WorkspaceRoot: ownerRoot,
		Path:          cleanPath,
		RelPath:       relPathFrom(ownerRoot, cleanPath),
		Op:            op,
		IsDir:         isDir,
	})
}

func (s *Service) emitFSEvent(ev FileChangeEvent) {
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

func (s *Service) ownerRootFor(path string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if owner, ok := s.watchedDirs[filepath.Dir(path)]; ok && s.openSet[owner] {
		return owner
	}
	best := ""
	for _, root := range s.openOrder {
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			if len(root) > len(best) {
				best = root
			}
		}
	}
	return best
}

func (s *Service) resolveWorkspaceRoot(requested string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if strings.TrimSpace(requested) == "" {
		if s.activeRoot == "" {
			return "", errors.New("no workspace open")
		}
		return s.activeRoot, nil
	}

	clean := filepath.Clean(requested)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	if !s.openSet[clean] {
		return "", errors.New("workspace is not open")
	}
	return clean, nil
}

func (s *Service) snapshotLocked() WorkspacesSnapshot {
	wsList := make([]WorkspaceInfo, 0, len(s.openOrder))
	for _, root := range s.openOrder {
		wsList = append(wsList, makeWorkspaceInfo(root))
	}

	recent := make([]WorkspaceInfo, 0, len(s.recentRoots))
	for _, root := range s.recentRoots {
		if s.openSet[root] {
			continue
		}
		if fi, err := os.Stat(root); err == nil && fi.IsDir() {
			recent = append(recent, makeWorkspaceInfo(root))
		}
	}

	return WorkspacesSnapshot{
		Workspaces: wsList,
		ActiveRoot: s.activeRoot,
		Recent:     recent,
	}
}

func (s *Service) addRecentLocked(root string) {
	next := []string{root}
	for _, r := range s.recentRoots {
		if r != root {
			next = append(next, r)
		}
		if len(next) >= 12 {
			break
		}
	}
	s.recentRoots = next
}

func (s *Service) loadPersistedState() {
	if s.statePath == "" {
		return
	}
	raw, err := os.ReadFile(s.statePath)
	if err != nil {
		return
	}
	var st persistedProjects
	if err := json.Unmarshal(raw, &st); err != nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, r := range st.OpenRoots {
		norm, err := normalizeDirPath(r)
		if err != nil {
			continue
		}
		if !s.openSet[norm] {
			s.openSet[norm] = true
			s.openOrder = append(s.openOrder, norm)
			s.watchDirLocked(norm, norm)
		}
	}

	for _, r := range st.Recent {
		norm, err := normalizeDirPath(r)
		if err != nil {
			continue
		}
		s.recentRoots = append(s.recentRoots, norm)
	}

	if st.ActiveRoot != "" {
		if norm, err := normalizeDirPath(st.ActiveRoot); err == nil && s.openSet[norm] {
			s.activeRoot = norm
		}
	}
	if s.activeRoot == "" && len(s.openOrder) > 0 {
		s.activeRoot = s.openOrder[0]
	}
}

func (s *Service) savePersistedStateLocked() {
	if s.statePath == "" {
		return
	}
	st := persistedProjects{
		OpenRoots:  append([]string(nil), s.openOrder...),
		ActiveRoot: s.activeRoot,
		Recent:     append([]string(nil), s.recentRoots...),
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.statePath), 0o755)
	_ = os.WriteFile(s.statePath, raw, 0o644)
}

func defaultStatePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "scarp", "projects.json")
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

func normalizeDirPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("folder path is empty")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = resolved
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return "", fmt.Errorf("stat folder: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("selected path is not a directory")
	}
	return absPath, nil
}

func resolveParentDirIn(root string, parentDir string) (string, error) {
	if strings.TrimSpace(parentDir) == "" {
		return root, nil
	}
	resolved, err := resolveInsideRoot(root, parentDir)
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

// resolveEntryInsideRoot is resolveInsideRoot for operations on the directory entry itself
// (delete, rename): symlinks in the parent folders are resolved, the last element is not, so a
// symlink names the link and not its target. The link may point anywhere; only where the link
// lives has to be inside root.
func resolveEntryInsideRoot(root string, target string) (string, error) {
	clean := target
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(root, clean)
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}
	if abs == filepath.Clean(root) {
		return abs, nil
	}
	base := filepath.Base(abs)
	parent, err := resolveInsideRoot(root, filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, base), nil
}

func resolveInsideRoot(root string, target string) (string, error) {
	clean := target
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(root, clean)
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}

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

func relPathFrom(root string, absPath string) string {
	rel, err := filepath.Rel(root, absPath)
	if err != nil {
		return absPath
	}
	return filepath.ToSlash(rel)
}

func makeWorkspaceInfo(root string) WorkspaceInfo {
	return WorkspaceInfo{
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

// languageResolver maps files Scarp has no language for, e.g. to a language of a
// user-defined language server. Set once at startup.
var languageResolver func(path string) string

// SetLanguageResolver installs the fallback DetectLanguage uses for unknown files.
func SetLanguageResolver(fn func(path string) string) { languageResolver = fn }

// DetectLanguage infers a canonical editor language id from a file path.
func DetectLanguage(filePath string) string {
	lang := detectBuiltInLanguage(filePath)
	if lang == "plaintext" && languageResolver != nil {
		if l := languageResolver(filePath); l != "" {
			return l
		}
	}
	return lang
}

func detectBuiltInLanguage(filePath string) string {
	base := strings.ToLower(filepath.Base(filePath))
	switch base {
	case "go.mod", "go.sum":
		return "go"
	case "makefile", "gnumakefile":
		return "makefile"
	case "dockerfile":
		return "dockerfile"
	case "nginx.conf":
		return "nginx"
	case "taskfile.yml", "taskfile.yaml":
		return "yaml"
	case ".gitignore", ".dockerignore", ".editorconfig":
		return "properties"
	}
	if strings.HasPrefix(base, "dockerfile.") || strings.HasSuffix(base, ".dockerfile") {
		return "dockerfile"
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env") {
		return "properties"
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
	case ".xml", ".plist":
		return "xml"
	case ".svg":
		return "svg"
	case ".puml", ".plantuml", ".pu", ".iuml", ".wsd", ".dot", ".gv":
		return "plantuml"
	case ".mmd", ".mermaid":
		return "mermaid"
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
	case ".conf":
		return "nginx"
	case ".ini", ".cfg", ".properties", ".service", ".timer":
		return "properties"
	case ".diff", ".patch":
		return "diff"
	case ".http", ".rest":
		return "http"
	default:
		return "plaintext"
	}
}
