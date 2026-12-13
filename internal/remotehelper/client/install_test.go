package client_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"scarp/internal/remotehelper/bundle"
	"scarp/internal/remotehelper/client"
)

type fakeSSH struct {
	handler func(stdin []byte, cmd string) (string, string, error)
	cmds    []string
}

func (f *fakeSSH) RunSSH(_ context.Context, stdin []byte, remoteCmd string, _ time.Duration) (string, string, error) {
	f.cmds = append(f.cmds, remoteCmd)
	return f.handler(stdin, remoteCmd)
}

func TestInstallFreshAndChecksumGuard(t *testing.T) {
	data := []byte("fake-static-elf-binary")
	sum := sha256.Sum256(data)
	goodHex := hex.EncodeToString(sum[:])

	bin := &bundle.Binary{
		Arch:    "amd64",
		Version: "1.5.0",
		SHA256:  goodHex,
		Data:    data,
	}

	// 1. Fresh install succeeds cleanly.
	runner := &fakeSSH{
		handler: func(stdin []byte, cmd string) (string, string, error) {
			switch {
			case strings.Contains(cmd, "uname -sm"):
				return "OS\tLinux x86_64\nHOME\t/home/dev\n", "", nil
			case strings.Contains(cmd, "df -Pk"):
				return "", "", nil
			case strings.Contains(cmd, "cat >"):
				if string(stdin) != string(data) {
					return "", "short upload", errors.New("short upload")
				}
				return "", "", nil
			case strings.Contains(cmd, "sha256sum"):
				return goodHex + "\n", "", nil
			case strings.Contains(cmd, `mv -f "$TMP" "$FINAL"`):
				return "1.5.0\n", "", nil
			default:
				return "", "", nil
			}
		},
	}

	info, err := client.Install(context.Background(), runner, bin, nil)
	if err != nil {
		t.Fatalf("Install fresh failed: %v", err)
	}
	if !info.HasMatchingBinary || info.InstalledVersion != "1.5.0" {
		t.Fatalf("unexpected PlatformInfo: %+v", info)
	}

	// 2. Checksum mismatch MUST delete .tmp and NEVER run chmod/mv/--version.
	deletedTmp := false
	executedActivate := false
	badRunner := &fakeSSH{
		handler: func(_ []byte, cmd string) (string, string, error) {
			switch {
			case strings.Contains(cmd, "uname -sm"):
				return "OS\tLinux x86_64\nHOME\t/home/dev\n", "", nil
			case strings.Contains(cmd, "sha256sum"):
				return "0000000000000000000000000000000000000000000000000000000000000000\n", "", nil
			case strings.Contains(cmd, "rm -f --"):
				deletedTmp = true
				return "", "", nil
			case strings.Contains(cmd, `mv -f "$TMP" "$FINAL"`):
				executedActivate = true
				return "", "", nil
			default:
				return "", "", nil
			}
		},
	}
	if _, err := client.Install(context.Background(), badRunner, bin, nil); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
	if !deletedTmp {
		t.Fatal("expected temp binary to be deleted on checksum mismatch")
	}
	if executedActivate {
		t.Fatal("SECURITY BUG: binary was chmodded/executed despite checksum mismatch")
	}

	// 3. Unsupported platform (FreeBSD) returns ErrUnsupportedPlatform.
	freebsd := &fakeSSH{
		handler: func(_ []byte, _ string) (string, string, error) {
			return "OS\tFreeBSD amd64\nHOME\t/home/dev\n", "", nil
		},
	}
	if info, err := client.Install(context.Background(), freebsd, bin, nil); !errors.Is(err, client.ErrUnsupportedPlatform) {
		t.Fatalf("expected ErrUnsupportedPlatform, got info=%+v err=%v", info, err)
	}

	// 4. noexec $HOME detected cleanly.
	noexec := &fakeSSH{
		handler: func(_ []byte, cmd string) (string, string, error) {
			switch {
			case strings.Contains(cmd, "uname -sm"):
				return "OS\tLinux x86_64\nHOME\t/home/dev\n", "", nil
			case strings.Contains(cmd, "sha256sum"):
				return goodHex + "\n", "", nil
			case strings.Contains(cmd, `mv -f "$TMP" "$FINAL"`):
				return "", "EXEC_FAIL:Permission denied", errors.New("exit 1")
			default:
				return "", "", nil
			}
		},
	}
	if _, err := client.Install(context.Background(), noexec, bin, nil); err == nil || !strings.Contains(err.Error(), "noexec") {
		t.Fatalf("expected noexec detection error, got %v", err)
	}

	// 5. Remove deletes ~/.scarp-server safely.
	removed := false
	rmRunner := &fakeSSH{
		handler: func(_ []byte, cmd string) (string, string, error) {
			if strings.Contains(cmd, `rm -rf -- "$TARGET"`) && strings.Contains(cmd, `$HOME/.scarp-server`) {
				removed = true
			}
			return "", "", nil
		},
	}
	if err := client.Remove(context.Background(), rmRunner); err != nil || !removed {
		t.Fatalf("Remove failed: err=%v removed=%v", err, removed)
	}
}
