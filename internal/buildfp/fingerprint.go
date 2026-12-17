// Package buildfp computes the backend fingerprint of a Scarp release (see
// updater.BackendFingerprint): a hash of what goes into the Go binary, but not the frontend.
package buildfp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// wailsRuntimeLockKey is where frontend/package-lock.json records the JS half of the Wails
// runtime. It talks to the Go half in the binary, so a change of it is a backend change too.
const wailsRuntimeLockKey = "node_modules/@wailsio/runtime"

// IsBackendFile reports whether a repository file (slash-separated, relative to the root) can
// change the Go binary. When in doubt a file counts: a file wrongly counted only means a full
// update with a restart, a file wrongly left out can pair a new UI with a backend it does not fit.
func IsBackendFile(path string) bool {
	switch path {
	case "VERSION", "LICENSE",
		// Release commits bump only the version strings in these.
		"build/darwin/Info.plist", "build/darwin/Info.dev.plist":
		return false
	case ".github/workflows/release.yml":
		return true // how the binary is built
	}
	for _, prefix := range []string{"frontend/", "docs/", ".github/"} {
		if strings.HasPrefix(path, prefix) {
			return false
		}
	}
	if strings.HasSuffix(path, ".md") || strings.HasSuffix(path, "_test.go") {
		return false
	}
	if strings.HasPrefix(path, "testdata/") || strings.Contains(path, "/testdata/") {
		return false
	}
	return true
}

// Compute hashes the backend files among files (the repository's tracked files,
// relative to root) and the Wails runtime version the frontend is built with.
func Compute(root string, files []string) (string, error) {
	paths := make([]string, 0, len(files))
	for _, f := range files {
		f = filepath.ToSlash(strings.TrimSpace(f))
		if f != "" && IsBackendFile(f) {
			paths = append(paths, f)
		}
	}
	if len(paths) == 0 {
		return "", errors.New("no backend files to fingerprint")
	}
	sort.Strings(paths)

	h := sha256.New()
	for _, p := range paths {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if errors.Is(err, os.ErrNotExist) {
			continue // deleted in the working tree but still in the index
		}
		if err != nil {
			return "", err
		}
		sum := sha256.Sum256(data)
		fmt.Fprintf(h, "%s\x00%s\n", p, hex.EncodeToString(sum[:]))
	}

	runtimeVer, err := wailsRuntimeVersion(filepath.Join(root, "frontend", "package-lock.json"))
	if err != nil {
		return "", err
	}
	fmt.Fprintf(h, "@wailsio/runtime\x00%s\n", runtimeVer)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func wailsRuntimeVersion(lockPath string) (string, error) {
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", lockPath, err)
	}
	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(raw, &lock); err != nil {
		return "", fmt.Errorf("parse %s: %w", lockPath, err)
	}
	v := strings.TrimSpace(lock.Packages[wailsRuntimeLockKey].Version)
	if v == "" {
		return "", fmt.Errorf("%s has no %s entry", lockPath, wailsRuntimeLockKey)
	}
	return v, nil
}
