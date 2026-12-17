package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// A frontend-only update replaces the UI of a running app: the new UI gets the full bindings,
// so it must be verified like a full update, must fit the running backend, and a refused or
// broken update must leave the UI that is in use untouched.

const testFP = "backend-fp-1"

type tarEntry struct {
	name string
	body string
	typ  byte // tar.TypeReg when 0
	link string
}

func frontendTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		hdr := &tar.Header{Name: e.name, Typeflag: typ, Mode: 0o644, Size: int64(len(e.body)), Linkname: e.link}
		if typ != tar.TypeReg {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			_, _ = tw.Write([]byte(e.body))
		}
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

// publishFrontend puts a frontend release (manifest, archive, checksums) on the fake server.
func publishFrontend(fr *fakeRelease, version, fp string, archive []byte) {
	manifest, _ := json.Marshal(FrontendManifest{Version: version, BackendFingerprint: fp})
	fr.files[FrontendManifestName] = manifest
	fr.files[FrontendAssetName] = archive
	fr.files["checksums.txt"] = []byte(sha256Hex(archive) + "  " + FrontendAssetName + "\n" +
		sha256Hex(manifest) + "  " + FrontendManifestName + "\n")
}

type liveFixture struct {
	svc      *Service
	assets   *FrontendAssets
	dir      string
	enabled  bool
	reloaded chan struct{}
	fr       *fakeRelease
}

func newLiveFixture(t *testing.T, binaryVersion string) *liveFixture {
	t.Helper()
	prevVer, prevFP := Version, BackendFingerprint
	Version, BackendFingerprint = binaryVersion, testFP
	t.Cleanup(func() { Version, BackendFingerprint = prevVer, prevFP })

	fr := newFakeRelease(t)
	f := &liveFixture{
		svc:      NewService(),
		assets:   NewFrontendAssets(fstest.MapFS{"index.html": {Data: []byte("built-in")}}),
		dir:      filepath.Join(t.TempDir(), "frontend-update"),
		enabled:  true,
		reloaded: make(chan struct{}, 4),
		fr:       fr,
	}
	f.svc.webBaseURL = fr.srv.URL + "/fedigojs/scarp"
	f.svc.httpClient = fr.srv.Client()
	f.svc.emitProgress = func(UpdateProgressEvent) {}
	SetLiveFrontend(f.svc, f.config())
	return f
}

func (f *liveFixture) config() LiveFrontendConfig {
	return LiveFrontendConfig{
		Assets:  f.assets,
		Dir:     f.dir,
		Enabled: func() bool { return f.enabled },
		Reload:  func() { f.reloaded <- struct{}{} },
	}
}

func (f *liveFixture) apply() error {
	return f.svc.ApplyFrontendUpdate(f.fr.url(FrontendManifestName), f.fr.url(FrontendAssetName), f.fr.url("checksums.txt"))
}

func served(t *testing.T, a *FrontendAssets) string {
	t.Helper()
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body, _ := io.ReadAll(rec.Body)
	return string(body)
}

func (f *liveFixture) wantNoReload(t *testing.T) {
	t.Helper()
	select {
	case <-f.reloaded:
		t.Fatal("windows were reloaded after a refused update")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestApplyFrontendUpdateSwapsTheUIAndReloads(t *testing.T) {
	f := newLiveFixture(t, "9.9.8")
	publishFrontend(f.fr, "9.9.9", testFP, frontendTarGz(t, []tarEntry{
		{name: "./index.html", body: "new ui"},
		{name: "./assets/", typ: tar.TypeDir},
		{name: "./assets/app.js", body: "console.log(1)"},
	}))

	if err := f.apply(); err != nil {
		t.Fatalf("ApplyFrontendUpdate: %v", err)
	}
	if got := served(t, f.assets); got != "new ui" {
		t.Fatalf("served %q after the update, want the new UI", got)
	}
	select {
	case <-f.reloaded:
	case <-time.After(2 * time.Second):
		t.Fatal("windows were not reloaded")
	}
	if v := f.svc.GetCurrentVersion(); v != "9.9.9" {
		t.Fatalf("version after the update = %q, want 9.9.9 (else the same update is offered again)", v)
	}

	// The next start of the same binary keeps the installed UI.
	next := NewService()
	assets := NewFrontendAssets(fstest.MapFS{"index.html": {Data: []byte("built-in")}})
	cfg := f.config()
	cfg.Assets = assets
	SetLiveFrontend(next, cfg)
	if got := served(t, assets); got != "new ui" {
		t.Fatalf("after a restart served %q, want the installed UI", got)
	}
}

// installed puts a previously installed frontend in place, as an earlier update left it.
func (f *liveFixture) installed(t *testing.T, version, fp, index string) {
	t.Helper()
	cur := filepath.Join(f.dir, frontendCurrentDir)
	if err := os.MkdirAll(cur, 0o755); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(FrontendManifest{Version: version, BackendFingerprint: fp})
	_ = os.WriteFile(filepath.Join(cur, frontendMetaFile), meta, 0o644)
	_ = os.WriteFile(filepath.Join(cur, "index.html"), []byte(index), 0o644)
}

func TestRefusedFrontendUpdateKeepsTheUIInUse(t *testing.T) {
	good := []tarEntry{{name: "index.html", body: "new ui"}}
	cases := []struct {
		name    string
		prepare func(t *testing.T, f *liveFixture)
		want    string
	}{
		{"archive checksum mismatch", func(t *testing.T, f *liveFixture) {
			publishFrontend(f.fr, "9.9.9", testFP, frontendTarGz(t, good))
			f.fr.files[FrontendAssetName] = frontendTarGz(t, []tarEntry{{name: "index.html", body: "tampered"}})
		}, "checksum mismatch"},
		{"manifest checksum mismatch", func(t *testing.T, f *liveFixture) {
			publishFrontend(f.fr, "9.9.9", testFP, frontendTarGz(t, good))
			f.fr.files[FrontendManifestName] = []byte(`{"version":"9.9.9","backendFingerprint":"` + testFP + `"} `)
		}, "checksum mismatch"},
		{"built for another backend", func(t *testing.T, f *liveFixture) {
			publishFrontend(f.fr, "9.9.9", "other-backend", frontendTarGz(t, good))
		}, "Update & Restart"},
		{"not newer", func(t *testing.T, f *liveFixture) {
			publishFrontend(f.fr, "9.9.7", testFP, frontendTarGz(t, good))
		}, "not newer"},
		{"path escapes the folder", func(t *testing.T, f *liveFixture) {
			publishFrontend(f.fr, "9.9.9", testFP, frontendTarGz(t, []tarEntry{
				{name: "index.html", body: "new ui"},
				{name: "../../escaped.html", body: "x"},
			}))
		}, "unsafe path"},
		{"symlink", func(t *testing.T, f *liveFixture) {
			publishFrontend(f.fr, "9.9.9", testFP, frontendTarGz(t, []tarEntry{
				{name: "index.html", body: "new ui"},
				{name: "assets", typ: tar.TypeSymlink, link: "/etc"},
			}))
		}, "not a plain file"},
		{"no index.html", func(t *testing.T, f *liveFixture) {
			publishFrontend(f.fr, "9.9.9", testFP, frontendTarGz(t, []tarEntry{{name: "app.js", body: "x"}}))
		}, "no index.html"},
		{"truncated archive", func(t *testing.T, f *liveFixture) {
			whole := frontendTarGz(t, good)
			publishFrontend(f.fr, "9.9.9", testFP, whole[:len(whole)/2])
		}, "frontend archive"},
		{"turned off", func(t *testing.T, f *liveFixture) {
			publishFrontend(f.fr, "9.9.9", testFP, frontendTarGz(t, good))
			f.enabled = false
		}, "turned off"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLiveFixture(t, "9.9.6")
			// An earlier frontend-only update is in use; a refused one must not touch it.
			f.installed(t, "9.9.7", testFP, "ui in use")
			SetLiveFrontend(f.svc, f.config())
			tc.prepare(t, f)

			err := f.apply()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want one mentioning %q", err, tc.want)
			}
			if got := served(t, f.assets); got != "ui in use" {
				t.Fatalf("served %q after a refused update, want the UI in use", got)
			}
			if b, _ := os.ReadFile(filepath.Join(f.dir, frontendCurrentDir, "index.html")); string(b) != "ui in use" {
				t.Fatalf("installed UI on disk = %q, want it untouched", b)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(f.dir), "escaped.html")); err == nil {
				t.Fatal("an archive entry was written outside the frontend folder")
			}
			if v := f.svc.GetCurrentVersion(); v != "9.9.7" {
				t.Fatalf("version = %q, want the one in use", v)
			}
			f.wantNoReload(t)
		})
	}
}

func TestApplyFrontendUpdateTakesOnlyThisReleasesFiles(t *testing.T) {
	f := newLiveFixture(t, "9.9.8")
	publishFrontend(f.fr, "9.9.9", testFP, frontendTarGz(t, []tarEntry{{name: "index.html", body: "new ui"}}))
	other := strings.Replace(f.fr.url(FrontendAssetName), "/v9.9.9/", "/v1.0.0/", 1)

	for name, call := range map[string]func() error{
		"archive of another release": func() error {
			return f.svc.ApplyFrontendUpdate(f.fr.url(FrontendManifestName), other, f.fr.url("checksums.txt"))
		},
		"not the frontend archive": func() error {
			return f.svc.ApplyFrontendUpdate(f.fr.url(FrontendManifestName), f.fr.url("Scarp-darwin-arm64.zip"), f.fr.url("checksums.txt"))
		},
		"foreign host": func() error {
			return f.svc.ApplyFrontendUpdate("https://evil.example/fedigojs/scarp/releases/download/v9.9.9/frontend.json",
				f.fr.url(FrontendAssetName), f.fr.url("checksums.txt"))
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if got := served(t, f.assets); got != "built-in" {
		t.Fatalf("served %q, want the built-in UI", got)
	}
	f.wantNoReload(t)
}

func TestInstalledFrontendIsUsedOnlyWhileItFits(t *testing.T) {
	cases := []struct {
		name    string
		version string
		fp      string
		enabled bool
		want    string
	}{
		{"newer, same backend", "9.9.9", testFP, true, "installed"},
		{"a full update came since", "9.9.8", testFP, true, "built-in"},
		{"other backend", "9.9.9", "other-backend", true, "built-in"},
		{"setting turned off", "9.9.9", testFP, false, "built-in"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLiveFixture(t, "9.9.8")
			f.installed(t, tc.version, tc.fp, "installed")
			f.enabled = tc.enabled
			svc := NewService()
			SetLiveFrontend(svc, f.config())
			if got := served(t, f.assets); got != tc.want {
				t.Fatalf("served %q, want %q", got, tc.want)
			}
			if tc.want == "built-in" {
				if _, err := os.Stat(f.dir); !os.IsNotExist(err) {
					t.Fatal("a stale installed frontend was kept on disk")
				}
				if v := svc.GetCurrentVersion(); v != "9.9.8" {
					t.Fatalf("version = %q, want the binary's", v)
				}
			}
		})
	}
}

func TestCheckForUpdatesOffersFrontendOnlyWhenTheBackendMatches(t *testing.T) {
	cases := []struct {
		name    string
		fp      string
		enabled bool
		want    bool
	}{
		{"same backend", testFP, true, true},
		{"other backend", "other-backend", true, false},
		{"setting off", testFP, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newLiveFixture(t, "9.9.8")
			f.enabled = tc.enabled
			publishFrontend(f.fr, "9.9.9", tc.fp, frontendTarGz(t, []tarEntry{{name: "index.html", body: "x"}}))
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(githubRelease{
					TagName: "v9.9.9",
					Assets: []githubAsset{
						{Name: FrontendManifestName, BrowserDownloadURL: f.fr.url(FrontendManifestName)},
						{Name: FrontendAssetName, BrowserDownloadURL: f.fr.url(FrontendAssetName)},
						{Name: "checksums.txt", BrowserDownloadURL: f.fr.url("checksums.txt")},
					},
				})
			}))
			defer api.Close()
			f.svc.apiBaseURL = api.URL

			info, err := f.svc.CheckForUpdates()
			if err != nil {
				t.Fatalf("CheckForUpdates: %v", err)
			}
			if !info.Available || info.FrontendOnly != tc.want {
				t.Fatalf("available=%v frontendOnly=%v, want frontendOnly=%v", info.Available, info.FrontendOnly, tc.want)
			}
		})
	}
}
