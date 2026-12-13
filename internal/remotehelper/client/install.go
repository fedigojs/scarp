package client

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"scarp/internal/remotehelper/bundle"
)

// SSHRunner executes shell commands over an existing SSH ControlMaster connection.
type SSHRunner interface {
	RunSSH(ctx context.Context, stdin []byte, remoteCmd string, timeout time.Duration) (stdout string, stderr string, err error)
}

// PlatformInfo describes the remote OS/architecture and existing helper installation state.
type PlatformInfo struct {
	OS                string
	Arch              string // raw uname -m
	GoArch            string // "amd64" | "arm64" | ""
	Supported         bool
	Reason            string
	HomeDir           string
	InstalledVersion  string
	HasMatchingBinary bool
}

// ErrUnsupportedPlatform indicates the remote host is not Linux amd64/arm64.
var ErrUnsupportedPlatform = errors.New("unsupported remote platform")

// ProgressFunc receives install progress updates (percent 0..100 and short stage label).
type ProgressFunc func(percent int, message string)

// ProbeHost checks the server's OS/arch, $HOME, and whether expectedVersion is already installed.
func ProbeHost(ctx context.Context, runner SSHRunner, expectedVersion string) (*PlatformInfo, error) {
	script := fmt.Sprintf(`sh -c %s`, shellQuote(fmt.Sprintf(`
printf 'OS\t%%s\n' "$(uname -sm 2>/dev/null || echo unknown)"
printf 'HOME\t%%s\n' "$HOME"
BIN="$HOME/.scarp-server/%s/scarp-server"
if [ -x "$BIN" ]; then
  VER=$("$BIN" --version 2>/dev/null || true)
  printf 'MATCH\t%%s\n' "$VER"
fi
if [ -d "$HOME/.scarp-server" ]; then
  for d in "$HOME/.scarp-server"/*; do
    [ -x "$d/scarp-server" ] || continue
    v=$("$d/scarp-server" --version 2>/dev/null || basename "$d")
    printf 'FOUND\t%%s\n' "$v"
  done
fi
`, sanitizeVersion(expectedVersion))))

	out, _, err := runner.RunSSH(ctx, nil, script, 15*time.Second)
	if err != nil {
		return nil, err
	}
	info := &PlatformInfo{}
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "\t", 2)
		if len(parts) != 2 {
			continue
		}
		k, v := parts[0], strings.TrimSpace(parts[1])
		switch k {
		case "OS":
			fields := strings.Fields(v)
			if len(fields) >= 1 {
				info.OS = fields[0]
			}
			if len(fields) >= 2 {
				info.Arch = fields[1]
			}
		case "HOME":
			info.HomeDir = v
		case "MATCH":
			if v == expectedVersion {
				info.HasMatchingBinary = true
				info.InstalledVersion = v
			}
		case "FOUND":
			if info.InstalledVersion == "" && v != "" {
				info.InstalledVersion = v
			}
		}
	}

	if strings.EqualFold(info.OS, "Linux") {
		switch info.Arch {
		case "x86_64", "amd64":
			info.GoArch = "amd64"
			info.Supported = true
		case "aarch64", "arm64":
			info.GoArch = "arm64"
			info.Supported = true
		}
	}
	if !info.Supported {
		label := strings.TrimSpace(info.OS + " " + info.Arch)
		if label == "" {
			label = "unknown platform"
		}
		info.Reason = fmt.Sprintf("Not supported on this server (%s)", label)
	}
	return info, nil
}

// Install performs the 6-step verified installation of scarp-server into ~/.scarp-server/<version>/.
// Steps: detect platform -> check $HOME & free space -> upload to .tmp -> verify SHA-256 ->
// chmod 700 + atomic rename + --version check (detects noexec) -> clean up unused older versions.
func Install(ctx context.Context, runner SSHRunner, bin *bundle.Binary, onProgress ProgressFunc) (*PlatformInfo, error) {
	report := func(pct int, msg string) {
		if onProgress != nil {
			onProgress(pct, msg)
		}
	}
	if bin == nil || len(bin.Data) == 0 || bin.SHA256 == "" {
		return nil, errors.New("helper binary or checksum is missing")
	}
	ver := sanitizeVersion(bin.Version)

	report(10, "Checking server platform and disk space…")
	info, err := ProbeHost(ctx, runner, ver)
	if err != nil {
		return nil, err
	}
	if !info.Supported {
		return info, fmt.Errorf("%w: %s", ErrUnsupportedPlatform, info.Reason)
	}
	if info.GoArch != bin.Arch {
		return info, fmt.Errorf("binary arch %s does not match server arch %s", bin.Arch, info.GoArch)
	}

	// Step 2: verify $HOME is writable and has at least 3x binary size free.
	needKB := (int64(len(bin.Data))*3 + 1023) / 1024
	if needKB < 1024 {
		needKB = 1024
	}
	checkScript := fmt.Sprintf(`sh -c %s`, shellQuote(fmt.Sprintf(`
[ -n "$HOME" ] && [ -d "$HOME" ] && [ -w "$HOME" ] || { echo "home directory is not writable" >&2; exit 1; }
AVAIL=$(df -Pk "$HOME" 2>/dev/null | awk 'NR==2 {print $4}')
if [ -n "$AVAIL" ] && [ "$AVAIL" -lt %d ]; then
  echo "not enough free disk space in $HOME (need %d KB, have ${AVAIL} KB)" >&2
  exit 1
fi
mkdir -p "$HOME/.scarp-server/%s" && chmod 700 "$HOME/.scarp-server" "$HOME/.scarp-server/%s"
`, needKB, needKB, ver, ver)))
	if _, stderr, err := runner.RunSSH(ctx, nil, checkScript, 15*time.Second); err != nil {
		return info, fmt.Errorf("pre-install check failed: %s", firstErr(stderr, err))
	}

	// Step 3: upload over stdin into scarp-server.tmp (works even if SFTP is disabled).
	report(35, fmt.Sprintf("Uploading helper (%.1f MB)…", float64(len(bin.Data))/(1024*1024)))
	tmpPath := fmt.Sprintf(`$HOME/.scarp-server/%s/scarp-server.tmp`, ver)
	finalPath := fmt.Sprintf(`$HOME/.scarp-server/%s/scarp-server`, ver)
	uploadCmd := fmt.Sprintf(`sh -c %s`, shellQuote(fmt.Sprintf(`cat > "%s"`, tmpPath)))
	if _, stderr, err := runner.RunSSH(ctx, bin.Data, uploadCmd, 90*time.Second); err != nil {
		cleanupTmp(ctx, runner, tmpPath)
		return info, fmt.Errorf("upload failed: %s", firstErr(stderr, err))
	}

	// Step 4: verify SHA-256 BEFORE ever making the binary executable or running it.
	report(75, "Verifying SHA-256 checksum…")
	verifyScript := fmt.Sprintf(`sh -c %s`, shellQuote(fmt.Sprintf(`
TMP="%s"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "$TMP" | awk '{print $1}'
elif command -v shasum >/dev/null 2>&1; then
  shasum -a 256 "$TMP" | awk '{print $1}'
elif command -v openssl >/dev/null 2>&1; then
  openssl dgst -sha256 "$TMP" | awk '{print $NF}'
elif command -v python3 >/dev/null 2>&1; then
  python3 -c 'import hashlib,sys; print(hashlib.sha256(open(sys.argv[1],"rb").read()).hexdigest())' "$TMP"
else
  echo "NO_HASHER"
fi
`, tmpPath)))
	hashOut, stderr, err := runner.RunSSH(ctx, nil, verifyScript, 20*time.Second)
	if err != nil {
		cleanupTmp(ctx, runner, tmpPath)
		return info, fmt.Errorf("checksum command failed: %s", firstErr(stderr, err))
	}
	remoteHash := strings.TrimSpace(hashOut)
	if remoteHash == "" || remoteHash == "NO_HASHER" {
		cleanupTmp(ctx, runner, tmpPath)
		return info, errors.New("cannot verify helper checksum on server (sha256sum/shasum/openssl/python3 not available); refusing to run unverified binary")
	}
	if !strings.EqualFold(remoteHash, strings.TrimSpace(bin.SHA256)) {
		cleanupTmp(ctx, runner, tmpPath)
		return info, fmt.Errorf("checksum mismatch after upload (server=%s expected=%s); deleted temp file", remoteHash, bin.SHA256)
	}

	// Step 5: chmod 700, atomic rename, verify --version starts (detects noexec $HOME).
	report(90, "Activating helper…")
	activateScript := fmt.Sprintf(`sh -c %s`, shellQuote(fmt.Sprintf(`
TMP="%s"
FINAL="%s"
chmod 700 "$TMP" || exit 1
mv -f "$TMP" "$FINAL" || exit 1
VER=$("$FINAL" --version 2>&1)
RC=$?
if [ "$RC" -ne 0 ]; then
  rm -f "$FINAL"
  echo "EXEC_FAIL:$VER" >&2
  exit 1
fi
printf '%%s\n' "$VER"
`, tmpPath, finalPath)))
	verOut, stderr, err := runner.RunSSH(ctx, nil, activateScript, 15*time.Second)
	if err != nil {
		msg := firstErr(stderr, err)
		if strings.Contains(strings.ToLower(msg), "permission denied") || strings.Contains(msg, "EXEC_FAIL:") {
			return info, fmt.Errorf("cannot execute helper in $HOME (filesystem may be mounted noexec): %s", strings.TrimPrefix(msg, "EXEC_FAIL:"))
		}
		return info, fmt.Errorf("failed activating helper: %s", msg)
	}
	actualVer := strings.TrimSpace(verOut)
	if actualVer != ver {
		return info, fmt.Errorf("helper reported unexpected version %q (expected %q)", actualVer, ver)
	}

	// Step 6: best-effort cleanup of older version directories not holding an active lock.
	report(97, "Cleaning up older helper versions…")
	cleanOldScript := fmt.Sprintf(`sh -c %s`, shellQuote(fmt.Sprintf(`
BASE="$HOME/.scarp-server"
for d in "$BASE"/*; do
  [ -d "$d" ] || continue
  name=$(basename "$d")
  [ "$name" = "%s" ] || [ "$name" = "cache" ] || [ "$name" = "logs" ] && continue
  if [ -f "$d/running.lock" ]; then
    pid=$(cat "$d/running.lock" 2>/dev/null || true)
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
      continue
    fi
  fi
  rm -rf -- "$d"
done
`, ver)))
	_, _, _ = runner.RunSSH(ctx, nil, cleanOldScript, 10*time.Second)

	info.HasMatchingBinary = true
	info.InstalledVersion = ver
	report(100, "Helper ready")
	return info, nil
}

// Remove deletes ~/.scarp-server completely after checking that $HOME is valid and non-root.
func Remove(ctx context.Context, runner SSHRunner) error {
	script := `sh -c ` + shellQuote(`
[ -n "$HOME" ] && [ "$HOME" != "/" ] || { echo "invalid HOME directory" >&2; exit 1; }
TARGET="$HOME/.scarp-server"
case "$TARGET" in
  "$HOME/.scarp-server") rm -rf -- "$TARGET" ;;
  *) echo "refusing to delete unexpected path" >&2; exit 1 ;;
esac
`)
	_, stderr, err := runner.RunSSH(ctx, nil, script, 15*time.Second)
	if err != nil {
		return fmt.Errorf("remove helper failed: %s", firstErr(stderr, err))
	}
	return nil
}

// RemoteBinaryPath returns the shell expression for the installed helper binary of version.
func RemoteBinaryPath(version string) string {
	return fmt.Sprintf(`"$HOME/.scarp-server/%s/scarp-server"`, sanitizeVersion(version))
}

func cleanupTmp(ctx context.Context, runner SSHRunner, tmpPath string) {
	cmd := fmt.Sprintf(`sh -c %s`, shellQuote(fmt.Sprintf(`rm -f -- "%s"`, tmpPath)))
	_, _, _ = runner.RunSSH(ctx, nil, cmd, 5*time.Second)
}

func sanitizeVersion(ver string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(ver) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "dev"
	}
	return b.String()
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func firstErr(stderr string, err error) string {
	if s := strings.TrimSpace(stderr); s != "" {
		return s
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

var _ = strconv.Itoa
