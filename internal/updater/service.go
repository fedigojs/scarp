package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"scarp/internal/tools"
)

const (
	EventProgress = "updater:progress"
	defaultOwner  = "fedigojs"
	defaultRepo   = "scarp"
)

// Version is stamped at build time via -ldflags "-X scarp/internal/updater.Version=1.0.1".
var Version = "1.0.0"

// UpdateInfo describes the latest release available on GitHub Releases.
type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	Available      bool   `json:"available"`
	ReleaseName    string `json:"releaseName"`
	ReleaseNotes   string `json:"releaseNotes"`
	ReleaseURL     string `json:"releaseUrl"`
	PublishedAt    string `json:"publishedAt"`
	AssetName      string `json:"assetName"`
	AssetURL       string `json:"assetUrl"`
	AssetSize      int64  `json:"assetSize"`
	ChecksumsURL   string `json:"checksumsUrl"`
	CanSelfUpdate  bool   `json:"canSelfUpdate"`
	// FrontendOnly: the release changed only the interface, and updating without a restart is
	// on; ApplyFrontendUpdate takes the two URLs below.
	FrontendOnly        bool   `json:"frontendOnly"`
	FrontendAssetURL    string `json:"frontendAssetUrl"`
	FrontendManifestURL string `json:"frontendManifestUrl"`
	// UpdateHint says how to update by hand when Scarp can't replace itself (installed by a
	// package manager into a folder it can't write).
	UpdateHint string `json:"updateHint"`
}

// UpdateProgressEvent streams live download & install status to the frontend.
type UpdateProgressEvent struct {
	Stage   string `json:"stage"` // "downloading" | "verifying" | "extracting" | "installing" | "restarting" | "reloading" | "done" | "error"
	Percent int    `json:"percent"`
	Message string `json:"message"`
	Done    bool   `json:"done"`
	Error   string `json:"error,omitempty"`
}

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	HTMLURL     string        `json:"html_url"`
	PublishedAt string        `json:"published_at"`
	Draft       bool          `json:"draft"`
	Prerelease  bool          `json:"prerelease"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Service checks GitHub Releases for newer Scarp versions and performs verified self-updates.
type Service struct {
	mu           sync.Mutex
	inFlight     bool
	apiBaseURL   string
	webBaseURL   string
	httpClient   *http.Client
	emitProgress func(UpdateProgressEvent)

	// Test seams; nil means the real install target and relaunch.
	findInstallTarget func() (string, error)
	relaunch          func(installTarget string)
	quit              func()
	goos              string // "" = runtime.GOOS

	// pendingRelaunch is the installed app to start once this one has quit ("" = none).
	pendingRelaunch string

	// live wires frontend-only updates (SetLiveFrontend); frontendVersion is the version of the
	// frontend such an update installed ("" = the one built into the binary).
	live            LiveFrontendConfig
	frontendVersion string
}

var (
	ghTokenOnce sync.Once
	ghTokenVal  string
)

func resolveGitHubToken() string {
	ghTokenOnce.Do(func() {
		for _, envKey := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
			if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
				ghTokenVal = v
				return
			}
		}
		if ghPath := tools.FindBinary("gh"); ghPath != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, ghPath, "auth", "token")
			cmd.Env = tools.AugmentedEnv()
			if out, err := cmd.Output(); err == nil {
				ghTokenVal = strings.TrimSpace(string(out))
			}
		}
	})
	return ghTokenVal
}

// NewService creates an updater Service pointing at fedigojs/scarp GitHub Releases.
func NewService() *Service {
	if runtime.GOOS == "windows" {
		if exe, err := os.Executable(); err == nil {
			removeReplacedExe(exe)
		}
	}
	return &Service{
		apiBaseURL: fmt.Sprintf("https://api.github.com/repos/%s/%s", defaultOwner, defaultRepo),
		webBaseURL: fmt.Sprintf("https://github.com/%s/%s", defaultOwner, defaultRepo),
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *Service) platform() string {
	if s.goos != "" {
		return s.goos
	}
	return runtime.GOOS
}

// GetCurrentVersion returns the running Scarp version string (without leading "v"): the
// version of a frontend-only update when one is in use, else the binary's.
func (s *Service) GetCurrentVersion() string {
	s.mu.Lock()
	fv := s.frontendVersion
	s.mu.Unlock()
	if fv != "" {
		return fv
	}
	return s.binaryVersion()
}

func (s *Service) binaryVersion() string {
	return strings.TrimPrefix(strings.TrimSpace(Version), "v")
}

// CheckForUpdates queries GitHub Releases for the latest stable release and compares semver.
// If the GitHub REST API is rate-limited (HTTP 403/429), it transparently falls back to the
// rate-limit-free github.com/releases/latest redirect endpoint.
func (s *Service) CheckForUpdates() (*UpdateInfo, error) {
	info, err := s.checkForUpdates()
	if err == nil && info != nil && info.Available && !info.CanSelfUpdate && !info.FrontendOnly {
		exe, _ := os.Executable()
		info.UpdateHint = manualUpdateHint(s.platform(), exe, exec.LookPath)
	}
	return info, err
}

func (s *Service) checkForUpdates() (*UpdateInfo, error) {
	cur := s.GetCurrentVersion()
	url := strings.TrimRight(s.apiBaseURL, "/") + "/releases/latest"

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Scarp/"+cur)
	if tok := resolveGitHubToken(); tok != "" && strings.Contains(url, "api.github.com") {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to reach GitHub: %w", err)
	}
	defer resp.Body.Close()

	// No releases published yet -> gracefully report up-to-date.
	if resp.StatusCode == http.StatusNotFound {
		return &UpdateInfo{
			CurrentVersion: cur,
			LatestVersion:  cur,
			Available:      false,
			ReleaseURL:     fmt.Sprintf("https://github.com/%s/%s/releases", defaultOwner, defaultRepo),
			CanSelfUpdate:  canSelfUpdateCurrentApp(),
		}, nil
	}
	// Rate-limited (403/429) -> seamlessly fall back to github.com/releases/latest redirect (no API rate limit).
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if info, fbErr := s.checkViaWebRedirect(ctx, cur); fbErr == nil {
			return info, nil
		}
		return nil, fmt.Errorf("GitHub API rate limit reached (HTTP %d); try again shortly", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("parse release metadata: %w", err)
	}

	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if latest == "" {
		latest = cur
	}

	asset, checksumsURL := pickReleaseAsset(rel.Assets, runtime.GOOS, runtime.GOARCH)
	avail := compareSemver(latest, cur) > 0

	info := &UpdateInfo{
		CurrentVersion: cur,
		LatestVersion:  latest,
		Available:      avail,
		ReleaseName:    rel.Name,
		ReleaseNotes:   strings.TrimSpace(rel.Body),
		ReleaseURL:     rel.HTMLURL,
		PublishedAt:    rel.PublishedAt,
		ChecksumsURL:   checksumsURL,
		CanSelfUpdate:  canSelfUpdateCurrentApp() && asset != nil,
	}
	if asset != nil {
		info.AssetName = asset.Name
		info.AssetURL = asset.BrowserDownloadURL
		info.AssetSize = asset.Size
	}
	if avail && checksumsURL != "" {
		var manifestURL, frontendURL string
		for _, a := range rel.Assets {
			switch a.Name {
			case FrontendManifestName:
				manifestURL = a.BrowserDownloadURL
			case FrontendAssetName:
				frontendURL = a.BrowserDownloadURL
			}
		}
		if s.frontendOnlyFor(ctx, latest, manifestURL, frontendURL) {
			info.FrontendOnly = true
			info.FrontendManifestURL = manifestURL
			info.FrontendAssetURL = frontendURL
		}
	}
	return info, nil
}

func expectedPlatformAssetName(goos, goarch string) string {
	switch goos {
	case "darwin":
		if goarch == "arm64" {
			return "Scarp-darwin-arm64.zip"
		}
		return "Scarp-darwin-amd64.zip"
	case "linux":
		if goarch == "arm64" {
			return "Scarp-linux-arm64.tar.gz"
		}
		return "Scarp-linux-amd64.tar.gz"
	case "windows":
		if goarch == "arm64" {
			return "Scarp-windows-arm64.zip"
		}
		return "Scarp-windows-amd64.zip"
	default:
		return ""
	}
}

func (s *Service) checkViaWebRedirect(ctx context.Context, cur string) (*UpdateInfo, error) {
	base := strings.TrimRight(s.webBaseURL, "/")
	if base == "" {
		base = fmt.Sprintf("https://github.com/%s/%s", defaultOwner, defaultRepo)
	}
	latestURL := base + "/releases/latest"

	noRedirect := &http.Client{
		Timeout:   12 * time.Second,
		Transport: s.httpClient.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Scarp/"+cur)

	resp, err := noRedirect.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return &UpdateInfo{
			CurrentVersion: cur,
			LatestVersion:  cur,
			Available:      false,
			ReleaseURL:     base + "/releases",
			CanSelfUpdate:  canSelfUpdateCurrentApp(),
		}, nil
	}

	loc := strings.TrimSpace(resp.Header.Get("Location"))
	const marker = "/releases/tag/"
	idx := strings.LastIndex(loc, marker)
	if loc == "" || idx == -1 {
		return &UpdateInfo{
			CurrentVersion: cur,
			LatestVersion:  cur,
			Available:      false,
			ReleaseURL:     base + "/releases",
			CanSelfUpdate:  canSelfUpdateCurrentApp(),
		}, nil
	}

	tag := strings.TrimSpace(loc[idx+len(marker):])
	if q := strings.IndexAny(tag, "?#/"); q != -1 {
		tag = tag[:q]
	}
	latest := strings.TrimPrefix(tag, "v")
	if latest == "" {
		latest = cur
	}
	avail := compareSemver(latest, cur) > 0

	releaseURL := loc
	if strings.HasPrefix(releaseURL, "/") {
		releaseURL = base + "/releases/tag/" + tag
	}

	info := &UpdateInfo{
		CurrentVersion: cur,
		LatestVersion:  latest,
		Available:      avail,
		ReleaseName:    "Scarp " + tag,
		ReleaseURL:     releaseURL,
		ChecksumsURL:   fmt.Sprintf("%s/releases/download/%s/checksums.txt", base, tag),
		CanSelfUpdate:  false,
	}

	if assetName := expectedPlatformAssetName(runtime.GOOS, runtime.GOARCH); assetName != "" {
		assetURL := fmt.Sprintf("%s/releases/download/%s/%s", base, tag, assetName)
		if avail {
			headReq, err := http.NewRequestWithContext(ctx, http.MethodHead, assetURL, nil)
			if err == nil {
				headReq.Header.Set("User-Agent", "Scarp/"+cur)
				if headResp, err := s.httpClient.Do(headReq); err == nil {
					_ = headResp.Body.Close()
					if headResp.StatusCode == http.StatusOK {
						info.AssetName = assetName
						info.AssetURL = assetURL
						if headResp.ContentLength > 0 {
							info.AssetSize = headResp.ContentLength
						}
						info.CanSelfUpdate = canSelfUpdateCurrentApp()
					}
				}
			}
		} else {
			info.AssetName = assetName
			info.AssetURL = assetURL
			info.CanSelfUpdate = canSelfUpdateCurrentApp()
		}
	}
	if avail {
		manifestURL := fmt.Sprintf("%s/releases/download/%s/%s", base, tag, FrontendManifestName)
		frontendURL := fmt.Sprintf("%s/releases/download/%s/%s", base, tag, FrontendAssetName)
		if s.frontendOnlyFor(ctx, latest, manifestURL, frontendURL) {
			info.FrontendOnly = true
			info.FrontendManifestURL = manifestURL
			info.FrontendAssetURL = frontendURL
		}
	}

	return info, nil
}

// DownloadAndInstallUpdate downloads the release archive, verifies SHA-256 checksum,
// atomically replaces the running Scarp app (macOS .app bundle, writable Linux binary or
// Windows scarp.exe), and relaunches Scarp.
func (s *Service) DownloadAndInstallUpdate(assetURL string, assetName string, checksumsURL string) error {
	goos := s.platform()
	if goos != "darwin" && goos != "linux" && goos != "windows" {
		return errors.New("automatic in-app replacement is not supported on this system; please download from GitHub Releases")
	}
	if strings.TrimSpace(assetURL) == "" || strings.TrimSpace(assetName) == "" {
		return errors.New("missing release asset URL")
	}
	// The arguments come from the WebView, so treat them as untrusted: only official release
	// assets of this repository may be installed, and a checksum is mandatory.
	if err := s.validateReleaseURL(assetURL); err != nil {
		return fmt.Errorf("refusing update asset: %w", err)
	}
	if strings.TrimSpace(checksumsURL) == "" {
		return errors.New("refusing update: release has no checksums.txt to verify the download")
	}
	if err := s.validateReleaseURL(checksumsURL); err != nil {
		return fmt.Errorf("refusing checksums file: %w", err)
	}
	if assetName != filepath.Base(assetName) || strings.ContainsAny(assetName, `/\`) || strings.HasPrefix(assetName, ".") {
		return errors.New("invalid release asset name")
	}

	var installTarget string
	var err error
	switch {
	case s.findInstallTarget != nil:
		installTarget, err = s.findInstallTarget()
	case goos == "darwin":
		installTarget, err = detectInstalledAppBundle()
	default:
		installTarget, err = detectWritableBinary()
	}
	if err != nil {
		return err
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

	tmpDir, err := os.MkdirTemp("", "scarp-update-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	archivePath := filepath.Join(tmpDir, filepath.Base(assetName))
	s.emit(UpdateProgressEvent{
		Stage:   "downloading",
		Percent: 2,
		Message: fmt.Sprintf("Downloading %s...", assetName),
	})

	actualSHA, err := s.downloadFileWithProgress(assetURL, archivePath)
	if err != nil {
		s.emitError(err)
		return err
	}

	// Verify SHA-256 checksum (mandatory, validated above).
	{
		s.emit(UpdateProgressEvent{
			Stage:   "verifying",
			Percent: 85,
			Message: "Verifying SHA-256 checksum...",
		})
		expectedSHA, err := s.fetchExpectedChecksum(checksumsURL, assetName)
		if err != nil {
			s.emitError(err)
			return err
		}
		if expectedSHA == "" {
			err := fmt.Errorf("checksums.txt has no entry for %s", assetName)
			s.emitError(err)
			return err
		}
		if !strings.EqualFold(expectedSHA, actualSHA) {
			err := fmt.Errorf("checksum mismatch for %s (expected %s, got %s)", assetName, expectedSHA[:12], actualSHA[:12])
			s.emitError(err)
			return err
		}
	}

	extractDir := filepath.Join(tmpDir, "extracted")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		s.emitError(err)
		return err
	}

	if goos == "windows" {
		s.emit(UpdateProgressEvent{
			Stage:   "extracting",
			Percent: 90,
			Message: "Extracting scarp.exe...",
		})
		newExe := filepath.Join(extractDir, "scarp.exe")
		if err := extractZipFile(archivePath, "scarp.exe", newExe); err != nil {
			s.emitError(err)
			return err
		}
		s.emit(UpdateProgressEvent{
			Stage:   "installing",
			Percent: 96,
			Message: fmt.Sprintf("Installing into %s...", installTarget),
		})
		if err := replaceRunningExe(installTarget, newExe); err != nil {
			s.emitError(err)
			return err
		}
		s.emit(UpdateProgressEvent{
			Stage:   "restarting",
			Percent: 100,
			Message: "Restarting Scarp...",
			Done:    true,
		})
	} else if goos == "darwin" {
		s.emit(UpdateProgressEvent{
			Stage:   "extracting",
			Percent: 90,
			Message: "Extracting Scarp.app...",
		})
		if out, err := exec.Command("ditto", "-x", "-k", archivePath, extractDir).CombinedOutput(); err != nil {
			e := fmt.Errorf("extract failed: %v (%s)", err, strings.TrimSpace(string(out)))
			s.emitError(e)
			return e
		}

		newAppPath, err := findAppBundle(extractDir)
		if err != nil {
			s.emitError(err)
			return err
		}

		if out, err := exec.Command("codesign", "--verify", "--deep", "--strict", newAppPath).CombinedOutput(); err != nil {
			e := fmt.Errorf("downloaded bundle failed signature check: %v (%s)", err, strings.TrimSpace(string(out)))
			s.emitError(e)
			return e
		}
		if err := verifySameAppIdentity(installTarget, newAppPath); err != nil {
			s.emitError(err)
			return err
		}
		// Only after every check passed: drop the quarantine flag so the ad-hoc signed bundle can launch.
		_ = exec.Command("xattr", "-cr", newAppPath).Run()

		s.emit(UpdateProgressEvent{
			Stage:   "installing",
			Percent: 96,
			Message: fmt.Sprintf("Installing into %s...", installTarget),
		})

		if err := replaceAppBundle(installTarget, newAppPath); err != nil {
			s.emitError(err)
			return err
		}

		s.emit(UpdateProgressEvent{
			Stage:   "restarting",
			Percent: 100,
			Message: "Restarting Scarp...",
			Done:    true,
		})

	} else {
		s.emit(UpdateProgressEvent{
			Stage:   "extracting",
			Percent: 90,
			Message: "Extracting Scarp binary...",
		})
		if out, err := exec.Command("tar", "-xzf", archivePath, "-C", extractDir).CombinedOutput(); err != nil {
			e := fmt.Errorf("extract failed: %v (%s)", err, strings.TrimSpace(string(out)))
			s.emitError(e)
			return e
		}

		newBinPath, err := findLinuxBinary(extractDir)
		if err != nil {
			s.emitError(err)
			return err
		}

		s.emit(UpdateProgressEvent{
			Stage:   "installing",
			Percent: 96,
			Message: fmt.Sprintf("Installing into %s...", installTarget),
		})

		if err := replaceLinuxBinary(installTarget, newBinPath); err != nil {
			s.emitError(err)
			return err
		}

		s.emit(UpdateProgressEvent{
			Stage:   "restarting",
			Percent: 100,
			Message: "Restarting Scarp...",
			Done:    true,
		})

	}

	// The quit may be held back (a command still runs, files are unsaved) or cancelled, so the
	// new version starts from the shutdown itself, never on a timer next to the old one.
	s.mu.Lock()
	s.pendingRelaunch = installTarget
	s.mu.Unlock()

	if s.quit != nil {
		s.quit()
		return nil
	}
	go func() {
		time.Sleep(250 * time.Millisecond)
		if app := application.Get(); app != nil {
			app.Quit()
		}
	}()

	return nil
}

// RelaunchOnShutdown starts the version installed by an update, if one waits for the restart.
// main.go calls it while the app shuts down; not exposed to the UI.
func RelaunchOnShutdown(s *Service) {
	s.mu.Lock()
	target := s.pendingRelaunch
	s.pendingRelaunch = ""
	s.mu.Unlock()
	if target == "" {
		return
	}
	if s.relaunch != nil {
		s.relaunch(target)
		return
	}
	_ = relaunchCommand(target, os.Getpid()).Start()
}

// CancelRelaunch forgets the restart after an update: the user cancelled the quit, so a later
// ordinary quit must not open Scarp again. The new version runs from the next start.
func CancelRelaunch(s *Service) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingRelaunch = ""
}

func (s *Service) downloadFileWithProgress(url string, destPath string) (string, error) {
	dlClient := &http.Client{Timeout: 5 * time.Minute, CheckRedirect: s.checkReleaseRedirect}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Scarp/"+s.GetCurrentVersion())

	resp, err := dlClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}

	f, err := os.Create(destPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	hasher := sha256.New()
	total := resp.ContentLength
	var written int64
	lastPct := -1
	buf := make([]byte, 32*1024)

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return "", err
			}
			_, _ = hasher.Write(buf[:n])
			written += int64(n)

			if total > 0 {
				pct := 2 + int(float64(written)/float64(total)*80.0)
				if pct > 82 {
					pct = 82
				}
				if pct != lastPct {
					lastPct = pct
					s.emit(UpdateProgressEvent{
						Stage:   "downloading",
						Percent: pct,
						Message: fmt.Sprintf("Downloading update... %.1f / %.1f MB", float64(written)/(1024*1024), float64(total)/(1024*1024)),
					})
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("download interrupted: %w", readErr)
		}
	}

	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func (s *Service) fetchExpectedChecksum(checksumsURL string, assetName string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumsURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Scarp/"+s.GetCurrentVersion())
	client := &http.Client{Timeout: s.httpClient.Timeout, Transport: s.httpClient.Transport, CheckRedirect: s.checkReleaseRedirect}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch checksums: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksums download returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "", err
	}
	return parseChecksumForAsset(string(data), assetName), nil
}

func parseChecksumForAsset(body string, assetName string) string {
	target := filepath.Base(assetName)
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if filepath.Base(name) == target && isSHA256Hex(fields[0]) {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

// isSHA256Hex reports whether s is a hex SHA-256 digest; anything else in checksums.txt is ignored.
func isSHA256Hex(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func pickReleaseAsset(assets []githubAsset, goos string, goarch string) (*githubAsset, string) {
	var checksumsURL string
	var exact *githubAsset
	var universal *githubAsset

	ext := ".zip"
	if goos == "linux" {
		ext = ".tar.gz"
	}
	expectedExact := fmt.Sprintf("scarp-%s-%s%s", goos, goarch, ext)
	expectedUniv := fmt.Sprintf("scarp-%s-universal%s", goos, ext)

	for i := range assets {
		a := &assets[i]
		lower := strings.ToLower(a.Name)
		if lower == "checksums.txt" || lower == "sha256sums.txt" {
			checksumsURL = a.BrowserDownloadURL
			continue
		}
		if lower == expectedExact {
			exact = a
		} else if lower == expectedUniv {
			universal = a
		}
	}
	if exact != nil {
		return exact, checksumsURL
	}
	return universal, checksumsURL
}

func detectInstalledAppBundle() (string, error) {
	exe, err := os.Executable()
	if err == nil {
		if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
			exe = resolved
		}
		// Typical macOS bundle path: /Applications/Scarp.app/Contents/MacOS/scarp
		cur := exe
		for i := 0; i < 4; i++ {
			cur = filepath.Dir(cur)
			if strings.HasSuffix(cur, ".app") {
				if strings.HasSuffix(cur, ".dev.app") {
					return "", errors.New("cannot self-update while running in dev mode (use `task install` locally)")
				}
				return cur, nil
			}
		}
	}
	// Fallback: /Applications/Scarp.app if installed there
	if st, err := os.Stat("/Applications/Scarp.app"); err == nil && st.IsDir() {
		return "/Applications/Scarp.app", nil
	}
	return "", errors.New("Scarp.app bundle not found (install to /Applications/Scarp.app first)")
}

// detectWritableBinary returns the running executable when its folder is writable (Linux
// portable install, Windows per-user install or portable zip).
func detectWritableBinary() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
		exe = resolved
	}
	parent := filepath.Dir(exe)
	probe, err := os.CreateTemp(parent, ".scarp-update-probe-*")
	if err != nil {
		if runtime.GOOS == "windows" {
			return "", fmt.Errorf("folder %s is not writable; download the new version from GitHub Releases", parent)
		}
		return "", fmt.Errorf("binary location %s is not writable (update via .deb/.rpm package or install portable tar.gz in ~/.local/bin)", parent)
	}
	probeName := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probeName)
	return exe, nil
}

func findLinuxBinary(extractDir string) (string, error) {
	var found string
	_ = filepath.WalkDir(extractDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || found != "" {
			return nil
		}
		if d.Name() == "scarp" {
			found = path
		}
		return nil
	})
	if found == "" {
		return "", errors.New("extracted archive did not contain scarp binary")
	}
	return found, nil
}

func replaceLinuxBinary(destBin string, srcBin string) error {
	parent := filepath.Dir(destBin)
	staged := filepath.Join(parent, ".scarp.new")
	_ = os.Remove(staged)

	in, err := os.Open(srcBin)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(staged, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(staged)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(staged)
		return err
	}
	if err := os.Rename(staged, destBin); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("replace %s failed: %w", destBin, err)
	}
	return nil
}

func canSelfUpdateCurrentApp() bool {
	if runtime.GOOS == "darwin" {
		_, err := detectInstalledAppBundle()
		return err == nil
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
		_, err := detectWritableBinary()
		return err == nil
	}
	return false
}

func findAppBundle(extractDir string) (string, error) {
	entries, err := os.ReadDir(extractDir)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasSuffix(e.Name(), ".app") {
			return filepath.Join(extractDir, e.Name()), nil
		}
	}
	return "", errors.New("extracted archive did not contain a .app bundle")
}

func replaceAppBundle(destApp string, srcApp string) error {
	parent := filepath.Dir(destApp)
	staged := filepath.Join(parent, ".Scarp.app.new")
	backup := filepath.Join(parent, ".Scarp.app.prev")
	_ = os.RemoveAll(staged)
	_ = os.RemoveAll(backup)

	if out, err := exec.Command("ditto", srcApp, staged).CombinedOutput(); err != nil {
		return fmt.Errorf("copy new bundle failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	if _, err := os.Stat(destApp); err == nil {
		if err := os.Rename(destApp, backup); err != nil {
			_ = os.RemoveAll(staged)
			return fmt.Errorf("cannot replace %s (check permissions): %w", destApp, err)
		}
	}

	if err := os.Rename(staged, destApp); err != nil {
		// Rollback backup on failure
		_ = os.Rename(backup, destApp)
		return fmt.Errorf("activate new bundle failed: %w", err)
	}

	_ = os.RemoveAll(backup)
	return nil
}

// compareSemver compares two semantic version strings (e.g. "1.2.0" vs "1.1.9").
// Returns 1 if a > b, -1 if a < b, 0 if equal.
func compareSemver(a string, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func parseSemverParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil {
			out[i] = n
		}
	}
	return out
}

func (s *Service) emit(ev UpdateProgressEvent) {
	s.mu.Lock()
	custom := s.emitProgress
	s.mu.Unlock()
	if custom != nil {
		custom(ev)
		return
	}
	if app := application.Get(); app != nil {
		app.Event.Emit(EventProgress, ev)
	}
}

func (s *Service) emitError(err error) {
	s.emit(UpdateProgressEvent{
		Stage:   "error",
		Percent: 0,
		Message: err.Error(),
		Done:    true,
		Error:   err.Error(),
	})
}
