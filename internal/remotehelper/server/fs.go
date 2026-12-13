package server

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"scarp/internal/remotehelper/protocol"
)

const defaultMaxReadBytes = 2 << 20 // 2 MiB

func (s *Server) handleFSList(p protocol.FSListParams) (*protocol.FSListResult, error) {
	target := strings.TrimSpace(p.Path)
	if target == "" {
		target = "~"
	}
	if target == "~" || strings.HasPrefix(target, "~/") {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, "cannot resolve home directory")
		}
		if target == "~" {
			target = home
		} else {
			target = filepath.Join(home, strings.TrimPrefix(target, "~/"))
		}
	}

	var dirPath string
	if p.AllowBrowse {
		abs, err := filepath.Abs(target)
		if err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error())
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, mapOSError(err)
		}
		dirPath = filepath.Clean(resolved)
	} else {
		var err error
		dirPath, _, err = confinePath(s.workspaceRoots(), target, true)
		if err != nil {
			return nil, err
		}
	}

	dirEntries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, mapOSError(err)
	}

	entries := make([]protocol.FSEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if name == "" || name == "." || name == ".." {
			continue
		}
		full := filepath.Join(dirPath, name)
		linfo, lerr := os.Lstat(full)
		if lerr != nil {
			continue
		}
		isSym := linfo.Mode()&os.ModeSymlink != 0
		isDir := linfo.IsDir()
		size := linfo.Size()
		modTime := linfo.ModTime().UTC().Format(time.RFC3339Nano)
		mode := linfo.Mode().String()

		// For symlinks, check whether the target is a directory for display, but only when
		// browsing or when the target stays inside a workspace root.
		if isSym {
			if st, serr := os.Stat(full); serr == nil {
				if p.AllowBrowse {
					isDir = st.IsDir()
					size = st.Size()
				} else if _, _, cerr := confinePath(s.workspaceRoots(), full, true); cerr == nil {
					isDir = st.IsDir()
					size = st.Size()
				}
			}
		}

		entries = append(entries, protocol.FSEntry{
			Name:      name,
			Path:      full,
			IsDir:     isDir,
			IsSymlink: isSym,
			Size:      size,
			Mode:      mode,
			ModTime:   modTime,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	return &protocol.FSListResult{
		Path:    dirPath,
		Entries: entries,
	}, nil
}

func (s *Server) handleFSRead(p protocol.FSReadParams) (*protocol.FSReadResult, error) {
	resolved, _, err := confinePath(s.workspaceRoots(), p.Path, true)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, mapOSError(err)
	}
	if info.IsDir() {
		return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "path is a directory")
	}

	maxBytes := p.MaxBytes
	if maxBytes <= 0 {
		maxBytes = s.maxFileBytes()
	}
	if info.Size() > maxBytes {
		return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrTooLarge, fmt.Sprintf("file exceeds %d byte limit (%d bytes)", maxBytes, info.Size()))
	}

	f, err := os.Open(resolved)
	if err != nil {
		return nil, mapOSError(err)
	}
	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, mapOSError(err)
	}
	if int64(len(raw)) > maxBytes {
		return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrTooLarge, fmt.Sprintf("file exceeds %d byte limit", maxBytes))
	}

	sum := sha256.Sum256(raw)
	isBin := bytes.IndexByte(raw, 0) != -1
	content := string(raw)
	isB64 := false
	if isBin {
		content = base64.StdEncoding.EncodeToString(raw)
		isB64 = true
	}

	return &protocol.FSReadResult{
		Path:       filepath.Clean(p.Path),
		Name:       filepath.Base(resolved),
		Content:    content,
		IsBinary:   isBin,
		IsBase64:   isB64,
		Size:       int64(len(raw)),
		ModTime:    info.ModTime().UTC().Format(time.RFC3339Nano),
		ContentSHA: hex.EncodeToString(sum[:]),
	}, nil
}

func (s *Server) handleFSStat(p protocol.FSStatParams) (*protocol.FSStatResult, error) {
	roots := s.workspaceRoots()
	items := make([]protocol.FSStatItem, 0, len(p.Paths))
	for _, rawPath := range p.Paths {
		resolved, _, err := confinePath(roots, rawPath, true)
		if err != nil {
			items = append(items, protocol.FSStatItem{Path: rawPath, Error: err.Error()})
			continue
		}
		info, serr := os.Stat(resolved)
		if serr != nil {
			if os.IsNotExist(serr) {
				items = append(items, protocol.FSStatItem{Path: rawPath, Exists: false})
			} else {
				items = append(items, protocol.FSStatItem{Path: rawPath, Error: serr.Error()})
			}
			continue
		}
		items = append(items, protocol.FSStatItem{
			Path:    rawPath,
			Exists:  true,
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			Mode:    info.Mode().String(),
			ModTime: info.ModTime().UTC().Format(time.RFC3339Nano),
		})
	}
	return &protocol.FSStatResult{Items: items}, nil
}

// handleFSWrite implements Section 8 atomic saves:
//   - Confines target (and resolved symlink target) inside workspace roots.
//   - Rejects writes when expectedHash does not match current file contents (conflict).
//   - Writes to a same-directory temp file, fsyncs, copies original mode, renames atomically,
//     and fsyncs the directory. Falls back to in-place write with a warning only if the parent
//     directory does not allow creating temp files.
func (s *Server) handleFSWrite(p protocol.FSWriteParams) (*protocol.FSWriteResult, error) {
	resolved, wsRoot, err := confinePath(s.workspaceRoots(), p.Path, true)
	if err != nil {
		return nil, err
	}

	var data []byte
	if p.IsBase64 {
		data, err = base64.StdEncoding.DecodeString(p.Content)
		if err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "invalid base64 content")
		}
	} else {
		data = []byte(p.Content)
	}
	if int64(len(data)) > s.maxFileBytes() {
		return nil, protocol.NewRPCError(protocol.CodeServerError, protocol.ErrTooLarge, fmt.Sprintf("file exceeds %d byte limit", s.maxFileBytes()))
	}

	// Inspect existing file for mode preservation and conflict detection.
	perm := os.FileMode(0o644)
	if st, serr := os.Stat(resolved); serr == nil {
		if st.IsDir() {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "cannot overwrite directory")
		}
		perm = st.Mode().Perm()
		if p.ExpectedHash != "" {
			existing, rerr := os.ReadFile(resolved)
			if rerr != nil {
				return nil, mapOSError(rerr)
			}
			curSum := sha256.Sum256(existing)
			curHex := hex.EncodeToString(curSum[:])
			if !strings.EqualFold(curHex, strings.TrimSpace(p.ExpectedHash)) {
				rpcErr := protocol.NewRPCError(protocol.CodeServerError, protocol.ErrConflict, "file changed on server since it was last read")
				rpcErr.Data.Current = curHex
				return nil, rpcErr
			}
		}
	} else if !os.IsNotExist(serr) {
		return nil, mapOSError(serr)
	}

	dir := filepath.Dir(resolved)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, mapOSError(err)
	}

	warning, err := writeAtomicSameDir(resolved, data, perm)
	if err != nil {
		return nil, mapOSError(err)
	}

	// Update workspace index incrementally for the written file.
	s.indexUpsertPath(wsRoot, resolved)

	sum := sha256.Sum256(data)
	modTime := time.Now().UTC().Format(time.RFC3339Nano)
	if st, serr := os.Stat(resolved); serr == nil {
		modTime = st.ModTime().UTC().Format(time.RFC3339Nano)
	}

	return &protocol.FSWriteResult{
		Path:       filepath.Clean(p.Path),
		Size:       int64(len(data)),
		ModTime:    modTime,
		ContentSHA: hex.EncodeToString(sum[:]),
		Warning:    warning,
	}, nil
}

// writeAtomicSameDir writes data to .<name>.scarp-<rand>.tmp, fsyncs, chmods, renames over target,
// and fsyncs dir. If creating a temp file in dir fails due to directory permissions (e.g. writable
// existing file in a non-writable directory), falls back to in-place write and returns a warning.
func writeAtomicSameDir(target string, data []byte, perm os.FileMode) (string, error) {
	dir := filepath.Dir(target)
	base := filepath.Base(target)
	suffix := randomHex(6)
	tmpPath := filepath.Join(dir, fmt.Sprintf(".%s.scarp-%s.tmp", base, suffix))

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		// If the directory isn't writable for temp files, fall back to in-place write for existing file.
		if errors.Is(err, os.ErrPermission) {
			if _, stErr := os.Stat(target); stErr == nil {
				if werr := writeInPlaceSync(target, data, perm); werr == nil {
					return "parent folder is not writable for atomic rename; saved in place", nil
				}
			}
		}
		return "", err
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return "", err
	}
	cleanup = false

	// Best-effort directory fsync so the rename is durable.
	if df, derr := os.Open(dir); derr == nil {
		_ = df.Sync()
		_ = df.Close()
	}
	return "", nil
}

func writeInPlaceSync(target string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (s *Server) handleFSCreate(p protocol.FSCreateParams) error {
	resolved, wsRoot, err := confinePath(s.workspaceRoots(), p.Path, true)
	if err != nil {
		return err
	}
	if p.IsDir {
		if err := os.MkdirAll(resolved, 0o755); err != nil {
			return mapOSError(err)
		}
		s.watchAddDir(wsRoot, resolved)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return mapOSError(err)
	}
	f, err := os.OpenFile(resolved, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return mapOSError(err)
	}
	_ = f.Close()
	s.indexUpsertPath(wsRoot, resolved)
	return nil
}

func (s *Server) handleFSRename(p protocol.FSRenameParams) error {
	roots := s.workspaceRoots()
	oldRes, oldRoot, err := confinePath(roots, p.OldPath, false)
	if err != nil {
		return err
	}
	newRes, newRoot, err := confinePath(roots, p.NewPath, false)
	if err != nil {
		return err
	}
	if oldRes == oldRoot {
		return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrOutsideWorkspace, "refusing to rename workspace root")
	}
	if err := os.MkdirAll(filepath.Dir(newRes), 0o755); err != nil {
		return mapOSError(err)
	}
	if err := os.Rename(oldRes, newRes); err != nil {
		return mapOSError(err)
	}
	s.indexRemovePath(oldRoot, oldRes)
	s.indexUpsertPath(newRoot, newRes)
	return nil
}

func (s *Server) handleFSDelete(p protocol.FSDeleteParams) error {
	resolved, wsRoot, err := confinePath(s.workspaceRoots(), p.Path, false)
	if err != nil {
		return err
	}
	if resolved == wsRoot || resolved == "/" {
		return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrOutsideWorkspace, "refusing to delete workspace root")
	}
	if err := os.RemoveAll(resolved); err != nil {
		return mapOSError(err)
	}
	s.indexRemovePath(wsRoot, resolved)
	return nil
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func mapOSError(err error) error {
	if err == nil {
		return nil
	}
	var rpcErr *protocol.RPCError
	if errors.As(err, &rpcErr) {
		return rpcErr
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrNotFound, err.Error())
	case errors.Is(err, os.ErrPermission):
		return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrPermissionDenied, err.Error())
	default:
		return protocol.NewRPCError(protocol.CodeServerError, protocol.ErrInvalidParams, err.Error())
	}
}
