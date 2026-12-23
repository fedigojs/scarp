package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"scarp/internal/fsutil"
	"scarp/internal/trash"
)

// ScratchesRoot is the workspace root of scratch files in ReadFile and WriteFile. Scratches are
// ordinary files in one folder the user chose (Settings → Files & General → Scratches). Scarp
// writes nothing of its own there: which subfolder belongs to which project is matched by name
// or kept in the settings, so any other program can use the same folder.
const ScratchesRoot = "__scratches__"

// Where the scratch folder stands.
const (
	scratchesOff     = "off"     // the feature is turned off
	scratchesUnset   = "unset"   // on, but no folder chosen yet
	scratchesMissing = "missing" // the chosen folder can't be used now (see Error)
	scratchesReady   = "ready"
)

// ScratchesInfo is the scratch folder as seen from one project.
type ScratchesInfo struct {
	Status string `json:"status"` // "off" | "unset" | "missing" | "ready"
	Error  string `json:"error"`
	// Folder is the folder as set in Settings; Root is it on disk, symlinks resolved.
	Folder string `json:"folder"`
	Root   string `json:"root"`
	// Display is Root as shown to the user (~/Scratches): scratch tabs show paths under it.
	Display string `json:"display"`
	// ProjectPath is the project's own subfolder, "" when it has none yet.
	ProjectPath string `json:"projectPath"`
	// ProjectFolder is the name of that subfolder, or the one the first scratch will create.
	// Empty when there is no project to keep scratches for (the Files tab).
	ProjectFolder string `json:"projectFolder"`
	// Bound tells that the subfolder was chosen for the project, not just matched by name.
	Bound bool `json:"bound"`
	// Folders are the top-level subfolders the project can be given instead.
	Folders []string `json:"folders"`
	// Suggested is offered when no folder is set.
	Suggested string `json:"suggested"`
}

// NewScratchRequest describes a scratch file to create.
type NewScratchRequest struct {
	ProjectRoot string `json:"projectRoot"`
	// Dir is the folder to create it in. Empty: the project's subfolder, or the scratch folder
	// itself when Shared is set.
	Dir     string `json:"dir"`
	Shared  bool   `json:"shared"`
	Name    string `json:"name"` // with the extension; a number is added when it is taken
	Content string `json:"content"`
}

// GetScratches tells where the scratch folder stands and which part belongs to projectRoot.
func (s *Service) GetScratches(projectRoot string) (*ScratchesInfo, error) {
	cfg, err := s.GetSettings()
	if err != nil {
		return nil, err
	}
	info := &ScratchesInfo{
		Status:    scratchesOff,
		Folder:    cfg.ScratchesFolder,
		Folders:   []string{},
		Suggested: "~/Scratches",
	}
	if !cfg.ScratchesEnabled {
		s.useScratchRoot("")
		return info, nil
	}
	if cfg.ScratchesFolder == "" {
		s.useScratchRoot("")
		info.Status = scratchesUnset
		return info, nil
	}
	root, err := s.checkScratchFolder(cfg.ScratchesFolder)
	if err != nil {
		s.useScratchRoot("")
		info.Status, info.Error = scratchesMissing, err.Error()
		return info, nil
	}
	s.useScratchRoot(root)
	info.Status, info.Root, info.Display = scratchesReady, root, fileRelPath(ScratchesRoot, root)
	folders, err := scratchSubfolders(root)
	if err != nil {
		info.Status, info.Error = scratchesMissing, err.Error()
		return info, nil
	}
	info.Folders = folders
	own := findProjectScratches(cfg.ScratchBindings, folders, projectRoot)
	info.ProjectFolder, info.Bound = own.name, own.bound
	if own.exists {
		info.ProjectPath = filepath.Join(root, own.name)
	}
	return info, nil
}

// SetScratchesFolder makes folder the scratch folder and turns the feature on. create makes the
// folder when it does not exist, for the "Create" button; its parent must exist. Files in the
// folder used before stay where they are.
func (s *Service) SetScratchesFolder(folder string, create bool) (*AppSettings, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return nil, errors.New("choose a folder for scratches")
	}
	if create {
		abs, err := expandHome(folder)
		if err != nil {
			return nil, err
		}
		if err := s.allowScratchFolder(fsutil.Canonical(abs)); err != nil {
			return nil, err
		}
		if err := os.Mkdir(abs, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("create the scratch folder: %w", err)
		}
	}
	if _, err := s.checkScratchFolder(folder); err != nil {
		return nil, err
	}
	return s.updateSettings(func(cfg *AppSettings) {
		cfg.ScratchesEnabled = true
		cfg.ScratchesFolder = folder
	})
}

// BindScratches gives projectRoot the top-level subfolder name as its own; "" goes back to
// matching by name. Only the settings change.
func (s *Service) BindScratches(projectRoot string, name string) (*ScratchesInfo, error) {
	key, _ := scratchProject(projectRoot)
	if key == "" {
		return nil, errors.New("no project to choose a scratch folder for")
	}
	if name != "" {
		root, err := s.scratchFolder()
		if err != nil {
			return nil, err
		}
		folders, err := scratchSubfolders(root)
		if err != nil {
			return nil, err
		}
		if matchFolder(folders, name) != name {
			return nil, fmt.Errorf("there is no folder %q among the scratches", name)
		}
	}
	if err := s.bindScratches(key, name); err != nil {
		return nil, err
	}
	return s.GetScratches(projectRoot)
}

// ListScratches lists a folder of the scratch folder ("" = the scratch folder itself).
func (s *Service) ListScratches(dirPath string, showHidden bool) ([]FileEntry, error) {
	root, err := s.scratchFolder()
	if err != nil {
		return nil, err
	}
	target := root
	if strings.TrimSpace(dirPath) != "" {
		if target, err = resolveScratchPath(root, dirPath); err != nil {
			return nil, err
		}
	}
	return s.listDirIn(root, target, showHidden)
}

// UnwatchScratches stops watching a scratch folder collapsed in the tree.
func (s *Service) UnwatchScratches(dirPath string) {
	root, err := s.scratchFolder()
	if err != nil {
		return
	}
	target, err := resolveScratchPath(root, dirPath)
	if err != nil || target == root {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watcher == nil || s.fileDirs[target] || s.watchedDirs[target] != root {
		return
	}
	_ = s.watcher.Remove(target)
	delete(s.watchedDirs, target)
}

// CreateScratch writes a new scratch file. It never replaces a file: when the name is taken a
// number is added (scratch.py, scratch_1.py…). The project's subfolder is created with its
// first scratch.
func (s *Service) CreateScratch(req NewScratchRequest) (*FileEntry, error) {
	name, err := scratchName(req.Name)
	if err != nil {
		return nil, err
	}
	root, err := s.scratchFolder()
	if err != nil {
		return nil, err
	}
	s.scratchMu.Lock()
	defer s.scratchMu.Unlock()

	dir := root
	switch {
	case req.Dir != "":
		if dir, err = resolveScratchDir(root, req.Dir); err != nil {
			return nil, err
		}
	case !req.Shared:
		if dir, err = s.ensureProjectScratches(root, req.ProjectRoot); err != nil {
			return nil, err
		}
	}

	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" { // .env, .gitignore
		stem, ext = name, ""
	}
	for i := 0; i < 10000; i++ {
		target := filepath.Join(dir, name)
		if i > 0 {
			target = filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, i, ext))
		}
		s.markSelfWrite(target)
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("create scratch: %w", err)
		}
		_, werr := f.WriteString(req.Content)
		if err := errors.Join(werr, f.Close()); err != nil {
			return nil, fmt.Errorf("write scratch: %w", err)
		}
		return scratchEntry(root, target)
	}
	return nil, fmt.Errorf("too many files named %s", name)
}

// CreateScratchFolder creates a folder inside parentDir ("" = the scratch folder itself).
func (s *Service) CreateScratchFolder(parentDir string, name string) (*FileEntry, error) {
	name, err := scratchName(name)
	if err != nil {
		return nil, err
	}
	root, err := s.scratchFolder()
	if err != nil {
		return nil, err
	}
	s.scratchMu.Lock()
	defer s.scratchMu.Unlock()
	dir, err := resolveScratchDir(root, parentDir)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(dir, name)
	if err := os.Mkdir(target, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("already exists: %s", name)
		}
		return nil, fmt.Errorf("create folder: %w", err)
	}
	return scratchEntry(root, target)
}

// RenameScratch renames a scratch file or folder in place. Projects given a renamed top-level
// folder keep it.
func (s *Service) RenameScratch(oldPath string, newName string) (*FileEntry, error) {
	name, err := scratchName(newName)
	if err != nil {
		return nil, err
	}
	root, err := s.scratchFolder()
	if err != nil {
		return nil, err
	}
	s.scratchMu.Lock()
	defer s.scratchMu.Unlock()
	entry, err := renameEntryIn(root, oldPath, name)
	if err != nil {
		return nil, err
	}
	if entry.IsDir && filepath.Dir(entry.Path) == root {
		if err := s.renameScratchBindings(filepath.Base(oldPath), name); err != nil {
			return nil, err
		}
	}
	return entry, nil
}

// MoveScratch moves a scratch file or folder into targetDir ("" = the scratch folder itself).
// It refuses to replace anything and to put a folder inside itself.
func (s *Service) MoveScratch(source string, targetDir string) (*FileEntry, error) {
	root, err := s.scratchFolder()
	if err != nil {
		return nil, err
	}
	s.scratchMu.Lock()
	defer s.scratchMu.Unlock()
	dir, err := resolveScratchDir(root, targetDir)
	if err != nil {
		return nil, err
	}
	return moveScratchTo(root, source, dir)
}

// MoveScratchToProject moves a scratch into projectRoot's subfolder, creating it when needed.
func (s *Service) MoveScratchToProject(source string, projectRoot string) (*FileEntry, error) {
	root, err := s.scratchFolder()
	if err != nil {
		return nil, err
	}
	s.scratchMu.Lock()
	defer s.scratchMu.Unlock()
	// Checked first: a move that can't happen must not leave a new folder behind.
	if _, err := resolveScratchEntry(root, source); err != nil {
		return nil, err
	}
	dir, err := s.ensureProjectScratches(root, projectRoot)
	if err != nil {
		return nil, err
	}
	return moveScratchTo(root, source, dir)
}

func moveScratchTo(root, source, dir string) (*FileEntry, error) {
	src, err := resolveScratchEntry(root, source)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(src)
	if filepath.Dir(src) == dir {
		return nil, fmt.Errorf("%s is already there", name)
	}
	srcInfo, err := os.Lstat(src)
	if err != nil {
		return nil, fmt.Errorf("move: %w", err)
	}
	if srcInfo.IsDir() {
		// Compared by identity: on a case-insensitive disk one folder has several spellings.
		for d := dir; ; d = filepath.Dir(d) {
			if di, err := os.Stat(d); err == nil && os.SameFile(srcInfo, di) {
				return nil, fmt.Errorf("can't move the folder %s into itself", name)
			}
			if d == root || d == filepath.Dir(d) {
				break
			}
		}
	}
	target := filepath.Join(dir, name)
	if _, err := os.Lstat(target); err == nil {
		return nil, fmt.Errorf("%s already has %s; nothing was moved", filepath.Base(dir), name)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("move: %w", err)
	}
	if err := os.Rename(src, target); err != nil {
		return nil, fmt.Errorf("move: %w", err)
	}
	return scratchEntry(root, target)
}

// TrashScratch moves a scratch file or folder to the system Trash. When the Trash can't take it
// the error is returned and the file stays: scratches are never deleted permanently.
func (s *Service) TrashScratch(target string) error {
	root, err := s.scratchFolder()
	if err != nil {
		return err
	}
	s.scratchMu.Lock()
	defer s.scratchMu.Unlock()
	p, err := resolveScratchEntry(root, target)
	if err != nil {
		return err
	}
	if s.moveToTrash != nil {
		return s.moveToTrash(p)
	}
	return trash.Move(p)
}

// scratchFolder returns the scratch folder in use, symlinks resolved.
func (s *Service) scratchFolder() (string, error) {
	cfg, err := s.GetSettings()
	if err != nil {
		return "", err
	}
	if !cfg.ScratchesEnabled {
		return "", errors.New("Scratches are turned off in Settings") //nolint:staticcheck // ST1005: shown to the user as is
	}
	if cfg.ScratchesFolder == "" {
		return "", errors.New("no folder is chosen for scratches")
	}
	root, err := s.checkScratchFolder(cfg.ScratchesFolder)
	if err != nil {
		return "", err
	}
	s.useScratchRoot(root)
	return root, nil
}

// checkScratchFolder resolves folder and makes sure it can hold scratches. It never creates it:
// a folder on a drive that is not connected must not come back as an empty one.
func (s *Service) checkScratchFolder(folder string) (string, error) {
	abs, err := expandHome(folder)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("the scratch folder %s does not exist or its disk is not connected", folder)
		}
		return "", fmt.Errorf("the scratch folder can't be opened: %w", err)
	}
	fi, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("the scratch folder can't be opened: %w", err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is a file, not a folder", folder)
	}
	if err := s.allowScratchFolder(root); err != nil {
		return "", err
	}
	return root, nil
}

// allowScratchFolder refuses folders that hold far more than scratches (a disk, the home folder)
// and Scarp's own settings folder, where files would be tied to Scarp again.
func (s *Service) allowScratchFolder(root string) error {
	if home, err := os.UserHomeDir(); err == nil && home != "" && isInside(root, fsutil.Canonical(home)) {
		return errors.New("choose a separate folder for scratches, not the home folder or a disk")
	}
	if filepath.Dir(root) == root {
		return errors.New("choose a separate folder for scratches, not a whole disk")
	}
	if s.statePath != "" && isInside(fsutil.Canonical(filepath.Dir(s.statePath)), root) {
		return errors.New("choose a folder outside Scarp's own settings folder")
	}
	return nil
}

// useScratchRoot remembers the folder for the file watcher and drops the watches of the one
// used before.
func (s *Service) useScratchRoot(root string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.scratchRoot
	if old == root {
		return
	}
	s.scratchRoot = root
	if old == "" || s.watcher == nil {
		return
	}
	for dir, owner := range s.watchedDirs {
		// A project opened from the scratch folder watches its folders itself.
		if owner == old && !s.openSet[old] {
			_ = s.watcher.Remove(dir)
			delete(s.watchedDirs, dir)
			delete(s.fileDirs, dir)
		}
	}
}

// emitScratchEvent tells the scratches section and scratch tabs about a change on disk. A
// project that holds the scratch folder gets its own notice as well.
func (s *Service) emitScratchEvent(p string, op string) {
	s.mu.RLock()
	root := s.scratchRoot
	s.mu.RUnlock()
	if root == "" || p == root || !isInside(root, p) {
		return
	}
	s.emitFSEvent(FileChangeEvent{
		WorkspaceRoot: ScratchesRoot,
		Path:          p,
		RelPath:       fileRelPath(ScratchesRoot, p),
		Op:            op,
	})
}

// recordScratch keeps a Local History copy, filed under the scratch folder.
func (s *Service) recordScratch(p string, content string) {
	s.mu.RLock()
	root := s.scratchRoot
	s.mu.RUnlock()
	if root != "" {
		_ = s.recorder.RecordSnapshot(root, relPathFrom(root, p), content, "Saved")
	}
}

// ensureProjectScratches returns the project's subfolder, creating it (and remembering that it
// is this project's) when there is none. scratchMu is held.
func (s *Service) ensureProjectScratches(root string, projectRoot string) (string, error) {
	cfg, err := s.GetSettings()
	if err != nil {
		return "", err
	}
	key, _ := scratchProject(projectRoot)
	if key == "" {
		return "", errors.New("these files belong to no project; create the scratch in Shared")
	}
	folders, err := scratchSubfolders(root)
	if err != nil {
		return "", err
	}
	own := findProjectScratches(cfg.ScratchBindings, folders, projectRoot)
	dir := filepath.Join(root, own.name)
	if !own.exists {
		if err := os.Mkdir(dir, 0o755); err != nil {
			return "", fmt.Errorf("create the project's scratch folder: %w", err)
		}
	}
	if cfg.ScratchBindings[key] != own.name {
		if err := s.bindScratches(key, own.name); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func (s *Service) bindScratches(key string, name string) error {
	_, err := s.updateSettings(func(cfg *AppSettings) {
		if name == "" {
			delete(cfg.ScratchBindings, key)
		} else {
			cfg.ScratchBindings[key] = name
		}
	})
	return err
}

func (s *Service) renameScratchBindings(oldName string, newName string) error {
	cfg, err := s.GetSettings()
	if err != nil {
		return err
	}
	used := false
	for _, name := range cfg.ScratchBindings {
		used = used || strings.EqualFold(name, oldName)
	}
	if !used {
		return nil
	}
	_, err = s.updateSettings(func(cfg *AppSettings) {
		for key, name := range cfg.ScratchBindings {
			if strings.EqualFold(name, oldName) {
				cfg.ScratchBindings[key] = newName
			}
		}
	})
	return err
}

// projectScratches is the subfolder that belongs to a project.
type projectScratches struct {
	name   string // "" when there is no project
	exists bool
	bound  bool
}

// findProjectScratches picks the project's subfolder among folders: the one chosen for it, else
// the one named like the project (any letter case) unless another project was given it. When
// none exists, name is what the first scratch will create.
func findProjectScratches(bindings map[string]string, folders []string, projectRoot string) projectScratches {
	key, name := scratchProject(projectRoot)
	if key == "" {
		return projectScratches{}
	}
	chosen := bindings[key]
	if chosen != "" {
		if f := matchFolder(folders, chosen); f != "" {
			return projectScratches{name: f, exists: true, bound: true}
		}
	}
	taken := func(folder string) bool {
		for k, v := range bindings {
			if k != key && strings.EqualFold(v, folder) && projectExists(k) {
				return true
			}
		}
		return false
	}
	if f := matchFolder(folders, name); f != "" && !taken(f) {
		return projectScratches{name: f, exists: true}
	}
	if chosen != "" {
		return projectScratches{name: chosen, bound: true}
	}
	// Two projects of one name (often sub-projects such as "frontend"): the second one gets its
	// parent folder's name in front.
	next := name
	full := name
	if parent := strings.TrimLeft(path.Base(path.Dir(filepath.ToSlash(key))), "./"); parent != "" {
		full = parent + "-" + name
	}
	for i := 1; matchFolder(folders, next) != "" || taken(next); i++ {
		next = full
		if i > 1 {
			next = fmt.Sprintf("%s-%d", full, i)
		}
	}
	return projectScratches{name: next}
}

// matchFolder finds name among folders: exactly, else in another letter case.
func matchFolder(folders []string, name string) string {
	found := ""
	for _, f := range folders {
		if f == name {
			return f
		}
		if found == "" && strings.EqualFold(f, name) {
			found = f
		}
	}
	return found
}

// projectExists tells whether a project a folder was given to is still there; a deleted or moved
// project must not hold on to its folder. Remote projects can't be checked and count as present.
func projectExists(key string) bool {
	if strings.HasPrefix(key, "ssh://") {
		return true
	}
	_, err := os.Stat(key)
	return err == nil
}

// scratchProject returns the key a project's scratch folder is remembered under and the name it
// is matched by. Linked worktrees share the main checkout's; a sub-project of a monorepo has its
// own. Both are empty for the Files tab and when no project is open.
func scratchProject(projectRoot string) (key string, name string) {
	switch {
	case strings.TrimSpace(projectRoot) == "" || projectRoot == LooseFilesRoot || projectRoot == ScratchesRoot:
		return "", ""
	case strings.HasPrefix(projectRoot, "ssh://"):
		key = strings.TrimRight(projectRoot, "/")
		name = path.Base(key)
	default:
		root := fsutil.Canonical(projectRoot)
		key = root
		for dir := root; ; dir = filepath.Dir(dir) {
			if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
				if main := mainCheckout(dir); main != "" {
					key = filepath.Join(main, strings.TrimPrefix(root, dir))
				}
				break
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
		name = filepath.Base(key)
	}
	name = strings.TrimLeft(name, ".") // a hidden folder would not show in the tree
	if name == "" || name == string(filepath.Separator) {
		name = "project"
	}
	return key, name
}

// mainCheckout returns the main working tree when dir is a linked worktree, else "". It reads
// Git's own files (.git → gitdir → commondir): no process to start for a tree refresh.
func mainCheckout(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, ".git")) // fails for an ordinary .git folder
	if err != nil {
		return ""
	}
	gitDir, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
	if !ok {
		return ""
	}
	gitDir = strings.TrimSpace(gitDir)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	raw, err = os.ReadFile(filepath.Join(gitDir, "commondir")) // a submodule has none
	if err != nil {
		return ""
	}
	common := strings.TrimSpace(string(raw))
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitDir, common)
	}
	common = fsutil.Canonical(common)
	if filepath.Base(common) != ".git" {
		return "" // worktrees of a bare repository have no main one
	}
	return filepath.Dir(common)
}

// scratchSubfolders lists the visible top-level subfolders, links left out.
func scratchSubfolders(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("the scratch folder can't be read: %w", err)
	}
	out := []string{}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// scratchName accepts a plain file name only.
func scratchName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00\r\n") || fsutil.IsTempName(name) {
		return "", errors.New("invalid name")
	}
	return name, nil
}

// resolveScratchPath is resolveInsideRoot that also refuses a link whose target is missing:
// writing through it would create a file outside the scratch folder.
func resolveScratchPath(root string, target string) (string, error) {
	p, err := resolveInsideRoot(root, target)
	if err != nil {
		return "", errors.New("the path is outside the scratch folder")
	}
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return "", errors.New("the link points to a missing file")
	}
	return p, nil
}

// resolveScratchDir resolves an existing folder ("" = the scratch folder itself).
func resolveScratchDir(root string, dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return root, nil
	}
	p, err := resolveScratchPath(root, dir)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a folder", filepath.Base(p))
	}
	return p, nil
}

// resolveScratchEntry names the entry itself (a link, not its target), never the root.
func resolveScratchEntry(root string, target string) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", errors.New("no scratch is named")
	}
	p, err := resolveEntryInsideRoot(root, target)
	if err != nil {
		return "", errors.New("the path is outside the scratch folder")
	}
	if p == root {
		return "", errors.New("this is the scratch folder itself")
	}
	return p, nil
}

func scratchEntry(root string, p string) (*FileEntry, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	return &FileEntry{
		Name:    filepath.Base(p),
		Path:    p,
		RelPath: relPathFrom(root, p),
		IsDir:   fi.IsDir(),
		Size:    fi.Size(),
		ModTime: fi.ModTime().UnixMilli(),
	}, nil
}

// isInside tells whether p is dir or lies under it. Both are resolved, absolute paths.
func isInside(dir string, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// expandHome turns "~/x" into an absolute path; other paths must be absolute already.
func expandHome(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		p = filepath.Join(home, p[1:])
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("the scratch folder must be a full path")
	}
	return filepath.Clean(p), nil
}

const maxScratchBindings = 500

// normalizeScratchBindings keeps project → subfolder pairs whose value is a plain folder name.
func normalizeScratchBindings(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		if len(out) >= maxScratchBindings {
			break
		}
		clean, err := scratchName(v)
		if err != nil || k == "" || len(k) > maxProjectRootLen || strings.ContainsAny(k, "\x00\r\n") {
			continue
		}
		out[k] = clean
	}
	return out
}

// updateSettings changes the settings on disk under the settings lock.
func (s *Service) updateSettings(change func(cfg *AppSettings)) (*AppSettings, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	cfg, err := s.GetSettings()
	if err != nil {
		return nil, err
	}
	change(cfg)
	return s.saveSettingsLocked(*cfg, "")
}
