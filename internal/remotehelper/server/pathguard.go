package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"scarp/internal/remotehelper/protocol"
)

// resolveWorkspaceRoot cleans and resolves symlinks for a workspace root directory.
func resolveWorkspaceRoot(root string) (string, error) {
	cleaned := strings.TrimSpace(root)
	if cleaned == "" {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "workspace root is required")
	}
	if cleaned == "~" || strings.HasPrefix(cleaned, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "cannot resolve home directory")
		}
		if cleaned == "~" {
			cleaned = home
		} else {
			cleaned = filepath.Join(home, strings.TrimPrefix(cleaned, "~/"))
		}
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error())
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "workspace root does not exist")
		}
		return "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrPermissionDenied, err.Error())
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, err.Error())
	}
	if !info.IsDir() {
		return "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "workspace root is not a directory")
	}
	return filepath.Clean(realPath), nil
}

// isWithinRoot reports whether target is equal to or strictly inside root (both cleaned real paths).
func isWithinRoot(root, target string) bool {
	if root == target {
		return true
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolveRealOrAncestor resolves symlinks for target. If target does not exist yet
// (e.g. fs/write or fs/create for a new file), it walks up until an existing ancestor
// is found, resolves that ancestor's symlinks, and joins the remaining suffix.
func resolveRealOrAncestor(target string) (string, error) {
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	clean := filepath.Clean(abs)

	// Try resolving the whole path first.
	if resolved, evalErr := filepath.EvalSymlinks(clean); evalErr == nil {
		return filepath.Clean(resolved), nil
	} else if !errors.Is(evalErr, os.ErrNotExist) {
		// Symlink loops (ELOOP) or permission errors must fail closed, never bypass confinement.
		return "", evalErr
	}

	// Walk up to the nearest existing ancestor.
	var tail []string
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", os.ErrNotExist
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		resolved, evalErr := filepath.EvalSymlinks(cur)
		if evalErr == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Clean(filepath.Join(parts...)), nil
		}
		if !errors.Is(evalErr, os.ErrNotExist) {
			return "", evalErr
		}
	}
}

// confinePath validates that target resolves inside at least one registered workspace root.
// If followFinalSymlink is false (e.g. fs/delete or fs/rename of a symlink itself), only parent
// directories are symlink-resolved so deleting a dangling or external symlink inside the workspace
// removes the link without following it outside.
func confinePath(roots []string, target string, followFinalSymlink bool) (string, string, error) {
	if len(roots) == 0 {
		return "", "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrOutsideWorkspace, "no workspace root is open")
	}
	raw := strings.TrimSpace(target)
	if raw == "" {
		return "", "", protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "path is required")
	}
	if !filepath.IsAbs(raw) {
		return "", "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrOutsideWorkspace, "path must be absolute")
	}

	var resolved string
	var err error
	if followFinalSymlink {
		resolved, err = resolveRealOrAncestor(raw)
	} else {
		parent := filepath.Dir(filepath.Clean(raw))
		base := filepath.Base(filepath.Clean(raw))
		if base == "." || base == ".." || base == string(filepath.Separator) {
			return "", "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrOutsideWorkspace, "invalid target path")
		}
		var resolvedParent string
		resolvedParent, err = resolveRealOrAncestor(parent)
		if err == nil {
			resolved = filepath.Join(resolvedParent, base)
		}
	}
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrPermissionDenied, err.Error())
		}
		return "", "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrOutsideWorkspace, "path cannot be resolved safely: "+err.Error())
	}

	for _, root := range roots {
		if isWithinRoot(root, resolved) {
			return resolved, root, nil
		}
	}
	return "", "", protocol.NewRPCError(protocol.CodeServerError, protocol.ErrOutsideWorkspace, "path escapes workspace root")
}
