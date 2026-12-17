package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// A release whose Go part did not change publishes its frontend on its own, so a running Scarp
// can swap the UI files and reload its windows instead of restarting:
//
//	frontend.json          {"version": "1.12.4", "backendFingerprint": "<hex>"}
//	Scarp-frontend.tar.gz  the contents of frontend/dist
//
// Both are listed in checksums.txt. The update applies only when frontend.json names the same
// backend fingerprint as the running binary (BackendFingerprint), so the new UI always talks to
// the Go code and bindings it was built against.
const (
	FrontendAssetName    = "Scarp-frontend.tar.gz"
	FrontendManifestName = "frontend.json"

	frontendCurrentDir = "current"
	frontendMetaFile   = "scarp-frontend.json"

	maxFrontendFiles = 20000
	maxFrontendBytes = 512 << 20
)

// FrontendManifest is frontend.json of a release.
type FrontendManifest struct {
	Version            string `json:"version"`
	BackendFingerprint string `json:"backendFingerprint"`
}

// FrontendAssets serves the UI: the frontend built into the binary, or a newer one installed by
// a frontend-only update. main.go hands it to Wails as the asset handler.
type FrontendAssets struct {
	h atomic.Pointer[http.Handler]
}

// NewFrontendAssets serves the given (built-in) frontend until Use swaps it.
func NewFrontendAssets(builtin fs.FS) *FrontendAssets {
	a := &FrontendAssets{}
	a.Use(builtin)
	return a
}

// Use switches to another frontend; requests already being served finish with the old one.
func (a *FrontendAssets) Use(files fs.FS) {
	h := application.AssetFileServerFS(files)
	a.h.Store(&h)
}

func (a *FrontendAssets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	(*a.h.Load()).ServeHTTP(w, r)
}

// LiveFrontendConfig wires frontend-only updates (main.go; not exposed to the UI).
type LiveFrontendConfig struct {
	Assets *FrontendAssets
	// Dir keeps the installed frontend (see DefaultFrontendDir).
	Dir string
	// Enabled reads the "update the interface without restarting" setting.
	Enabled func() bool
	// Reload stops what lives only in the UI (terminal sessions, test and debug runs) and
	// reloads every window. Called after the new frontend is in place.
	Reload func()
}

// DefaultFrontendDir is where a frontend-only update is installed.
func DefaultFrontendDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "scarp", "frontend-update")
}

// SetLiveFrontend wires frontend-only updates and, when the setting is on, starts serving a
// frontend installed by an earlier one: it is used only while it is newer than the binary and
// built for this very backend. Anything else is stale (a full update came since, or the setting
// was turned off) and is removed.
func SetLiveFrontend(s *Service, cfg LiveFrontendConfig) {
	s.mu.Lock()
	s.live = cfg
	s.mu.Unlock()
	if cfg.Dir == "" || cfg.Assets == nil {
		return
	}
	current := filepath.Join(cfg.Dir, frontendCurrentDir)
	meta, ok := readInstalledFrontend(current)
	if ok && s.liveEnabled() && BackendFingerprint != "" &&
		meta.BackendFingerprint == BackendFingerprint &&
		compareSemver(meta.Version, s.binaryVersion()) > 0 {
		cfg.Assets.Use(os.DirFS(current))
		s.mu.Lock()
		s.frontendVersion = strings.TrimPrefix(meta.Version, "v")
		s.mu.Unlock()
		return
	}
	_ = os.RemoveAll(cfg.Dir)
}

func (s *Service) liveEnabled() bool {
	s.mu.Lock()
	enabled := s.live.Enabled
	s.mu.Unlock()
	return enabled != nil && enabled()
}

func readInstalledFrontend(dir string) (FrontendManifest, bool) {
	var meta FrontendManifest
	raw, err := os.ReadFile(filepath.Join(dir, frontendMetaFile))
	if err != nil || json.Unmarshal(raw, &meta) != nil || meta.Version == "" {
		return meta, false
	}
	if st, err := os.Stat(filepath.Join(dir, "index.html")); err != nil || !st.Mode().IsRegular() {
		return meta, false
	}
	return meta, true
}

// frontendOnlyFor tells whether the release's frontend can be applied to this running app.
// Any error means "no": the full update stays available.
func (s *Service) frontendOnlyFor(ctx context.Context, latest, manifestURL, assetURL string) bool {
	if BackendFingerprint == "" || manifestURL == "" || assetURL == "" || !s.liveEnabled() {
		return false
	}
	if s.validateReleaseURL(manifestURL) != nil || s.validateReleaseURL(assetURL) != nil {
		return false
	}
	raw, err := s.fetchSmall(ctx, manifestURL)
	if err != nil {
		return false
	}
	var m FrontendManifest
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	return m.BackendFingerprint == BackendFingerprint && compareSemver(m.Version, latest) == 0
}

// fetchSmall downloads a small release file (a manifest), keeping redirects on GitHub.
func (s *Service) fetchSmall(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Scarp/"+s.GetCurrentVersion())
	client := &http.Client{Timeout: s.httpClient.Timeout, Transport: s.httpClient.Transport, CheckRedirect: s.checkReleaseRedirect}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d", path.Base(rawURL), resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64*1024))
}

// ApplyFrontendUpdate installs the frontend of a release whose backend is the one running, then
// reloads the windows instead of restarting. The UI settles unsaved files and running processes
// with the user before calling it: the reload ends terminal sessions.
func (s *Service) ApplyFrontendUpdate(manifestURL, assetURL, checksumsURL string) error {
	s.mu.Lock()
	cfg := s.live
	s.mu.Unlock()
	if cfg.Assets == nil || cfg.Dir == "" {
		return errors.New("updating without a restart is not available in this build")
	}
	if !s.liveEnabled() {
		return errors.New("updating without a restart is turned off in Settings")
	}
	if BackendFingerprint == "" {
		return errors.New("this build cannot take an update without a restart")
	}
	// The URLs come from the WebView: only this repository's release files, both of one release.
	for _, u := range []string{manifestURL, assetURL, checksumsURL} {
		if strings.TrimSpace(u) == "" {
			return errors.New("missing release file URL")
		}
		if err := s.validateReleaseURL(u); err != nil {
			return fmt.Errorf("refusing update file: %w", err)
		}
	}
	if releaseFileName(manifestURL) != FrontendManifestName || releaseFileName(assetURL) != FrontendAssetName {
		return errors.New("not a frontend update of a release")
	}
	if releaseDir(manifestURL) != releaseDir(assetURL) || releaseDir(assetURL) != releaseDir(checksumsURL) {
		return errors.New("frontend update files belong to different releases")
	}

	s.mu.Lock()
	if s.inFlight {
		s.mu.Unlock()
		return errors.New("an update is already in progress")
	}
	s.inFlight = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.inFlight = false
		s.mu.Unlock()
	}()

	fail := func(err error) error {
		s.emitError(err)
		return err
	}

	tmpDir, err := os.MkdirTemp("", "scarp-frontend-update-*")
	if err != nil {
		return fail(err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	s.emit(UpdateProgressEvent{Stage: "downloading", Percent: 2, Message: "Checking the release..."})
	manifestPath := filepath.Join(tmpDir, FrontendManifestName)
	manifestSHA, err := s.downloadFileWithProgress(manifestURL, manifestPath)
	if err != nil {
		return fail(err)
	}
	if err := s.verifyAgainstChecksums(checksumsURL, FrontendManifestName, manifestSHA); err != nil {
		return fail(err)
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return fail(err)
	}
	var manifest FrontendManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fail(fmt.Errorf("parse %s: %w", FrontendManifestName, err))
	}
	if manifest.BackendFingerprint != BackendFingerprint {
		return fail(errors.New("this release changed more than the interface: use Update & Restart"))
	}
	if compareSemver(manifest.Version, s.GetCurrentVersion()) <= 0 {
		return fail(fmt.Errorf("v%s is not newer than the running v%s", manifest.Version, s.GetCurrentVersion()))
	}

	archive := filepath.Join(tmpDir, FrontendAssetName)
	s.emit(UpdateProgressEvent{Stage: "downloading", Percent: 5, Message: "Downloading the new interface..."})
	archiveSHA, err := s.downloadFileWithProgress(assetURL, archive)
	if err != nil {
		return fail(err)
	}
	s.emit(UpdateProgressEvent{Stage: "verifying", Percent: 85, Message: "Verifying SHA-256 checksum..."})
	if err := s.verifyAgainstChecksums(checksumsURL, FrontendAssetName, archiveSHA); err != nil {
		return fail(err)
	}

	s.emit(UpdateProgressEvent{Stage: "extracting", Percent: 90, Message: "Unpacking the new interface..."})
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return fail(err)
	}
	// Unpacked next to its final place, so the switch is a rename on one file system.
	staging, err := os.MkdirTemp(cfg.Dir, ".staging-*")
	if err != nil {
		return fail(err)
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if err := extractFrontendArchive(archive, staging); err != nil {
		return fail(err)
	}
	meta, _ := json.Marshal(FrontendManifest{Version: strings.TrimPrefix(manifest.Version, "v"), BackendFingerprint: manifest.BackendFingerprint})
	if err := os.WriteFile(filepath.Join(staging, frontendMetaFile), meta, 0o644); err != nil {
		return fail(err)
	}

	s.emit(UpdateProgressEvent{Stage: "installing", Percent: 96, Message: "Installing the new interface..."})
	current := filepath.Join(cfg.Dir, frontendCurrentDir)
	if err := swapDir(staging, current); err != nil {
		return fail(err)
	}
	cfg.Assets.Use(os.DirFS(current))
	s.mu.Lock()
	s.frontendVersion = strings.TrimPrefix(manifest.Version, "v")
	s.mu.Unlock()

	s.emit(UpdateProgressEvent{Stage: "reloading", Percent: 100, Message: "Reloading Scarp...", Done: true})
	if cfg.Reload != nil {
		// After this call has returned to the UI, which is about to be replaced.
		go func() {
			time.Sleep(200 * time.Millisecond)
			cfg.Reload()
		}()
	}
	return nil
}

func (s *Service) verifyAgainstChecksums(checksumsURL, name, actual string) error {
	expected, err := s.fetchExpectedChecksum(checksumsURL, name)
	if err != nil {
		return err
	}
	if expected == "" {
		return fmt.Errorf("checksums.txt has no entry for %s", name)
	}
	if !strings.EqualFold(expected, actual) {
		return fmt.Errorf("checksum mismatch for %s (expected %s, got %s)", name, expected[:12], actual[:12])
	}
	return nil
}

func releaseFileName(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return path.Base(u.Path)
}

func releaseDir(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host + path.Dir(u.Path)
}

// swapDir puts staging in place of current; on failure the old current stays.
func swapDir(staging, current string) error {
	prev := current + ".prev"
	_ = os.RemoveAll(prev)
	hadCurrent := false
	if _, err := os.Lstat(current); err == nil {
		if err := os.Rename(current, prev); err != nil {
			return fmt.Errorf("replace the installed interface: %w", err)
		}
		hadCurrent = true
	}
	if err := os.Rename(staging, current); err != nil {
		if hadCurrent {
			_ = os.Rename(prev, current)
		}
		return fmt.Errorf("install the new interface: %w", err)
	}
	_ = os.RemoveAll(prev)
	return nil
}

// extractFrontendArchive unpacks a frontend .tar.gz into dest. It takes only plain files and
// folders inside dest, within size limits, and requires index.html at the top.
func extractFrontendArchive(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("frontend archive: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	var files int
	var total int64
	hasIndex := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("frontend archive: %w", err)
		}
		name := path.Clean(strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./"))
		if name == "." {
			continue
		}
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || strings.Contains(name, `\`) || !fs.ValidPath(name) {
			return fmt.Errorf("frontend archive has an unsafe path %q", hdr.Name)
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			files++
			total += hdr.Size
			if files > maxFrontendFiles || total > maxFrontendBytes || hdr.Size < 0 {
				return errors.New("frontend archive is too large")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
			if err != nil {
				return err
			}
			n, err := io.Copy(out, io.LimitReader(tr, hdr.Size))
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
			if n != hdr.Size {
				return errors.New("frontend archive is truncated")
			}
			if name == "index.html" {
				hasIndex = true
			}
		default:
			return fmt.Errorf("frontend archive has %q, which is not a plain file or folder", hdr.Name)
		}
	}
	if !hasIndex {
		return errors.New("frontend archive has no index.html")
	}
	return nil
}
