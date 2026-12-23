package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LooseFilesRoot is the workspace root of the "Files" tab: files opened from Finder (or with
// `scarp file`) that belong to no project. It is not a folder: only the files the system asked
// Scarp to open can be read or written through it, never their neighbours.
const LooseFilesRoot = "__files__"

// ExternalFileTarget says where a file the system asked Scarp to open goes.
type ExternalFileTarget struct {
	// Root is the project that holds the file, or LooseFilesRoot.
	Root string `json:"root"`
	// Path is the file to open in a tab; empty when a folder was opened as a project.
	Path string `json:"path"`
}

// OpenExternalFile decides where a file opened from outside Scarp goes: the deepest open
// project that holds it (monorepo sub-projects open as their own tab win over the repo), else a
// recently used Git repository that holds it (opened as a project), else the "Files" tab. A
// folder opens as a project.
func (s *Service) OpenExternalFile(path string) (*ExternalFileTarget, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("file path is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", filepath.Base(abs), err)
	}
	if fi.IsDir() {
		info, err := s.OpenFolder(abs)
		if err != nil {
			return nil, err
		}
		return &ExternalFileTarget{Root: info.Root}, nil
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filepath.Base(abs))
	}

	s.mu.RLock()
	open := append([]string(nil), s.openOrder...)
	recent := append([]string(nil), s.recentRoots...)
	s.mu.RUnlock()

	if root := deepestRootHolding(open, abs, nil); root != "" {
		if _, err := s.SwitchWorkspace(root); err != nil {
			return nil, err
		}
		return &ExternalFileTarget{Root: root, Path: abs}, nil
	}
	if root := deepestRootHolding(recent, abs, hasGitRepo); root != "" {
		info, err := s.OpenFolder(root)
		if err != nil {
			return nil, err
		}
		return &ExternalFileTarget{Root: info.Root, Path: abs}, nil
	}

	s.mu.Lock()
	if s.looseFiles == nil {
		s.looseFiles = make(map[string]bool)
	}
	s.looseFiles[abs] = true
	s.mu.Unlock()
	return &ExternalFileTarget{Root: LooseFilesRoot, Path: abs}, nil
}

// deepestRootHolding returns the longest root that path lies inside, among those ok accepts.
func deepestRootHolding(roots []string, path string, ok func(string) bool) string {
	best := ""
	for _, root := range roots {
		if root == "" || len(root) <= len(best) {
			continue
		}
		if !strings.HasPrefix(path, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator)) {
			continue
		}
		if ok != nil && !ok(root) {
			continue
		}
		best = root
	}
	return best
}

// resolveLooseFile allows only a file the system asked Scarp to open (OpenExternalFile).
func (s *Service) resolveLooseFile(filePath string) (string, error) {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.looseFiles[abs] {
		return abs, nil
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil && s.looseFiles[resolved] {
		return resolved, nil
	}
	return "", errors.New("file was not opened in Scarp")
}

// ResolveLooseFile lets the preview service serve files of the "Files" tab. isLoose is false for
// any other root, which the caller then checks itself.
//
//wails:ignore
func (s *Service) ResolveLooseFile(workspaceRoot string, filePath string) (resolved string, isLoose bool, err error) {
	if workspaceRoot != LooseFilesRoot {
		return "", false, nil
	}
	resolved, err = s.resolveLooseFile(filePath)
	return resolved, true, err
}

// isLooseFile tells whether path is a file in the "Files" tab.
func (s *Service) isLooseFile(path string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.looseFiles[path]
}

// resolveFileTarget is where ReadFile and WriteFile find the workspace root and the file.
func (s *Service) resolveFileTarget(workspaceRoot string, filePath string) (string, string, error) {
	if workspaceRoot == LooseFilesRoot {
		resolved, err := s.resolveLooseFile(filePath)
		return LooseFilesRoot, resolved, err
	}
	if workspaceRoot == ScratchesRoot {
		root, err := s.scratchFolder()
		if err != nil {
			return "", "", err
		}
		resolved, err := resolveScratchPath(root, filePath)
		return ScratchesRoot, resolved, err
	}
	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return "", "", err
	}
	resolved, err := resolveInsideRoot(root, filePath)
	if err != nil {
		return "", "", err
	}
	return root, resolved, nil
}

// fileRelPath is a file's path as shown in the tab: relative to its project, or with ~ for the
// home folder in the "Files" tab and for scratches, which belong to no project.
func fileRelPath(root string, absPath string) string {
	if root != LooseFilesRoot && root != ScratchesRoot {
		return relPathFrom(root, absPath)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, absPath); err == nil && !strings.HasPrefix(rel, "..") {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(absPath)
}
