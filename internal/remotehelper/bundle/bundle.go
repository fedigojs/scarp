package bundle

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Binary holds an uncompressed Linux scarp-server executable and its verified SHA-256 hex digest.
type Binary struct {
	Arch    string
	Version string
	SHA256  string
	Data    []byte
}

// ErrBundleUnavailable is returned when no prebuilt helper binary is embedded or found on disk.
var ErrBundleUnavailable = errors.New("scarp-server helper binary is not bundled in this build")

// Load returns the scarp-server Linux binary for arch ("amd64" or "arm64") and expected version.
// Release builds (-tags bundle_helpers) always load from compiled-in gzipped assets and check
// against the compiled-in checksums.json. Dev builds fall back to local bin/helpers or cross-compile.
func Load(arch string, version string) (*Binary, error) {
	if arch != "amd64" && arch != "arm64" {
		return nil, fmt.Errorf("unsupported helper architecture %q", arch)
	}
	if version == "" {
		version = "dev"
	}

	// 1. Compiled-in release bundle (highest priority, compiled-in checksum).
	if bin, ok, err := loadEmbedded(arch, version); ok || err != nil {
		return bin, err
	}

	// 2. Check prebuilt binaries in repo or next to the app bundle.
	if bin, ok := loadFromDisk(arch, version); ok {
		return bin, nil
	}

	// 3. Dev-mode convenience: cross-compile cmd/scarp-server if running inside a source checkout.
	if bin, err := buildDevHelper(arch, version); err == nil {
		return bin, nil
	}

	return nil, fmt.Errorf("%w for linux/%s (run 'task helpers:build' to build Linux helpers)", ErrBundleUnavailable, arch)
}

func gunzipAndVerify(gzData []byte, expectedSHA string) ([]byte, string, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return nil, "", fmt.Errorf("corrupt helper archive: %w", err)
	}
	defer func() { _ = zr.Close() }()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, "", fmt.Errorf("failed decompressing helper: %w", err)
	}
	sum := sha256.Sum256(raw)
	actual := hex.EncodeToString(sum[:])
	if expectedSHA != "" && !strings.EqualFold(actual, strings.TrimSpace(expectedSHA)) {
		return nil, "", fmt.Errorf("bundled helper checksum mismatch: got %s, want %s", actual, expectedSHA)
	}
	return raw, actual, nil
}

func loadFromDisk(arch, version string) (*Binary, bool) {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "helpers", "scarp-server-linux-"+arch),
			filepath.Join(exeDir, "..", "Resources", "helpers", "scarp-server-linux-"+arch),
		)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "bin", "helpers", "scarp-server-linux-"+arch),
			filepath.Join(wd, "internal", "remotehelper", "bundle", "assets", "scarp-server-linux-"+arch+".gz"),
		)
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) == 0 {
			continue
		}
		var data []byte
		var sha string
		if strings.HasSuffix(p, ".gz") {
			data, sha, err = gunzipAndVerify(raw, "")
			if err != nil {
				continue
			}
		} else {
			data = raw
			sum := sha256.Sum256(data)
			sha = hex.EncodeToString(sum[:])
		}
		return &Binary{Arch: arch, Version: version, SHA256: sha, Data: data}, true
	}
	return nil, false
}

func buildDevHelper(arch, version string) (*Binary, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(wd, "cmd", "scarp-server", "main.go")); err != nil {
		return nil, err
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		return nil, err
	}
	outDir := filepath.Join(wd, "bin", "helpers")
	_ = os.MkdirAll(outDir, 0o755)
	outPath := filepath.Join(outDir, "scarp-server-linux-"+arch)

	cmd := exec.Command(goBin, "build",
		"-trimpath",
		"-buildvcs=false",
		"-ldflags=-w -s -X main.Version="+version,
		"-o", outPath,
		"./cmd/scarp-server",
	)
	cmd.Dir = wd
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch)
	if out, berr := cmd.CombinedOutput(); berr != nil {
		return nil, fmt.Errorf("cross-compile scarp-server failed: %s", strings.TrimSpace(string(out)))
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	return &Binary{
		Arch:    arch,
		Version: version,
		SHA256:  hex.EncodeToString(sum[:]),
		Data:    data,
	}, nil
}

// ChecksumManifest maps "linux/amd64" and "linux/arm64" to uncompressed SHA-256 hex digests.
type ChecksumManifest struct {
	Version string            `json:"version"`
	SHA256  map[string]string `json:"sha256"`
}
