package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The install pipeline must refuse anything it cannot verify and must leave the installed app
// untouched when it refuses. These tests run it against a fake release server and a fake
// install target; the real app and /Applications are never involved.

const releasePath = "/fedigojs/scarp/releases/download/v9.9.9/"

type fakeRelease struct {
	t         *testing.T
	srv       *httptest.Server
	files     map[string][]byte // name -> body served under releasePath
	redirects map[string]string // name -> absolute URL to redirect to
}

func newFakeRelease(t *testing.T) *fakeRelease {
	t.Helper()
	fr := &fakeRelease{t: t, files: map[string][]byte{}, redirects: map[string]string{}}
	fr.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, releasePath)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if to, ok := fr.redirects[name]; ok {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		body, ok := fr.files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(fr.srv.Close)
	return fr
}

func (fr *fakeRelease) url(name string) string { return fr.srv.URL + releasePath + name }

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// installFixture is a service wired to the fake server, with an install target in a temp dir.
type installFixture struct {
	svc       *Service
	target    string
	relaunch  []string
	lastEvent UpdateProgressEvent
}

func newInstallFixture(t *testing.T, fr *fakeRelease, target string) *installFixture {
	t.Helper()
	f := &installFixture{svc: NewService(), target: target}
	f.svc.webBaseURL = fr.srv.URL + "/fedigojs/scarp"
	f.svc.findInstallTarget = func() (string, error) { return f.target, nil }
	f.svc.relaunch = func(p string) { f.relaunch = append(f.relaunch, p) }
	// The app as main.go wires it: an allowed quit shuts down, which starts the new version.
	f.svc.quit = func() { RelaunchOnShutdown(f.svc) }
	f.svc.emitProgress = func(ev UpdateProgressEvent) { f.lastEvent = ev }
	return f
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fakeLinuxTarget(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "scarp")
	if err := os.WriteFile(p, []byte("old build"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// Refusals happen before anything OS-specific, so they run on every platform.
func TestInstallRefusesUnverifiedDownloads(t *testing.T) {
	asset := "scarp-linux-amd64.tar.gz"
	archive := tarGz(t, map[string]string{"scarp": "new build"})
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))
	t.Cleanup(evil.Close)

	cases := []struct {
		name      string
		checksums string // "" = not served
		redirect  string
		wantErr   string
	}{
		{"checksum mismatch", sha256Hex([]byte("other")) + "  " + asset + "\n", "", "checksum mismatch"},
		{"no entry for asset", sha256Hex(archive) + "  scarp-linux-arm64.tar.gz\n", "", "no entry"},
		{"malformed digest", "abc123  " + asset + "\n", "", "no entry"},
		{"checksums missing", "", "", "HTTP 404"},
		{"redirect off the release CDN", sha256Hex(archive) + "  " + asset + "\n", evil.URL + "/x.tar.gz", "untrusted host"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fr := newFakeRelease(t)
			fr.files[asset] = archive
			if c.checksums != "" {
				fr.files["checksums.txt"] = []byte(c.checksums)
			}
			if c.redirect != "" {
				fr.redirects[asset] = c.redirect
			}
			f := newInstallFixture(t, fr, fakeLinuxTarget(t))

			err := f.svc.DownloadAndInstallUpdate(fr.url(asset), asset, fr.url("checksums.txt"))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("want error containing %q, got %v", c.wantErr, err)
			}
			if got, _ := os.ReadFile(f.target); string(got) != "old build" {
				t.Fatalf("installed app changed after a refused update: %q", got)
			}
			if len(f.relaunch) != 0 {
				t.Fatal("refused update must not relaunch")
			}
			if f.lastEvent.Stage != "error" {
				t.Fatalf("UI must get an error event, last was %+v", f.lastEvent)
			}
		})
	}
}

func TestInstallRefusesForeignURLsBeforeDownloading(t *testing.T) {
	fr := newFakeRelease(t)
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	t.Cleanup(other.Close)
	f := newInstallFixture(t, fr, fakeLinuxTarget(t))

	for _, assetURL := range []string{
		other.URL + releasePath + "scarp-linux-amd64.tar.gz",         // another host
		fr.srv.URL + "/attacker/scarp/releases/download/v1/x.tar.gz", // another repository
	} {
		if err := f.svc.DownloadAndInstallUpdate(assetURL, "scarp-linux-amd64.tar.gz", fr.url("checksums.txt")); err == nil {
			t.Errorf("%s must be refused", assetURL)
		}
	}
	if err := f.svc.DownloadAndInstallUpdate(fr.url("x.tar.gz"), "x.tar.gz", other.URL+releasePath+"checksums.txt"); err == nil {
		t.Error("checksums from another host must be refused")
	}
	if hits != 0 {
		t.Fatalf("foreign server was contacted %d times", hits)
	}
}

func TestInstallLinuxReplacesBinary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux install path")
	}
	asset := "scarp-linux-amd64.tar.gz"
	archive := tarGz(t, map[string]string{"scarp-1.2.3/scarp": "new build", "scarp-1.2.3/README": "x"})
	fr := newFakeRelease(t)
	fr.files[asset] = archive
	fr.files["checksums.txt"] = []byte(sha256Hex(archive) + "  " + asset + "\n")
	target := fakeLinuxTarget(t)
	f := newInstallFixture(t, fr, target)

	if err := f.svc.DownloadAndInstallUpdate(fr.url(asset), asset, fr.url("checksums.txt")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != "new build" {
		t.Fatalf("binary not replaced: %q", got)
	}
	if st, _ := os.Stat(target); st.Mode().Perm()&0o100 == 0 {
		t.Fatalf("new binary is not executable: %v", st.Mode())
	}
	if entries, _ := os.ReadDir(filepath.Dir(target)); len(entries) != 1 {
		t.Fatalf("leftovers next to the binary: %v", entries)
	}
	if len(f.relaunch) != 1 || f.relaunch[0] != target {
		t.Fatalf("relaunch = %v", f.relaunch)
	}
}

func TestInstallLinuxRefusesArchiveWithoutBinary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux install path")
	}
	asset := "scarp-linux-amd64.tar.gz"
	archive := tarGz(t, map[string]string{"notscarp": "x"})
	fr := newFakeRelease(t)
	fr.files[asset] = archive
	fr.files["checksums.txt"] = []byte(sha256Hex(archive) + "  " + asset + "\n")
	f := newInstallFixture(t, fr, fakeLinuxTarget(t))

	if err := f.svc.DownloadAndInstallUpdate(fr.url(asset), asset, fr.url("checksums.txt")); err == nil {
		t.Fatal("archive without the binary must be refused")
	}
	if got, _ := os.ReadFile(f.target); string(got) != "old build" {
		t.Fatalf("installed binary changed: %q", got)
	}
}
