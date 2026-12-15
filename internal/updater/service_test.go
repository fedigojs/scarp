package updater

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.1", "1.0.0", 1},
		{"v1.2.0", "1.1.9", 1},
		{"2.0.0", "1.9.9", 1},
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"1.0.0", "1.0.1", -1},
		{"1.0.1-beta.1", "1.0.0", 1},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.a, tc.b); got != tc.want {
			t.Fatalf("compareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestPickReleaseAssetAndChecksum(t *testing.T) {
	assets := []githubAsset{
		{Name: "Scarp-darwin-amd64.zip", Size: 100, BrowserDownloadURL: "https://example.com/amd64.zip"},
		{Name: "Scarp-darwin-arm64.zip", Size: 200, BrowserDownloadURL: "https://example.com/arm64.zip"},
		{Name: "Scarp-linux-amd64.tar.gz", Size: 180, BrowserDownloadURL: "https://example.com/linux-amd64.tar.gz"},
		{Name: "Scarp-windows-amd64-setup.exe", Size: 150, BrowserDownloadURL: "https://example.com/windows-setup.exe"},
		{Name: "Scarp-windows-amd64.zip", Size: 130, BrowserDownloadURL: "https://example.com/windows-amd64.zip"},
		{Name: "checksums.txt", Size: 10, BrowserDownloadURL: "https://example.com/checksums.txt"},
	}
	a, chk := pickReleaseAsset(assets, "darwin", "arm64")
	if a == nil || a.Name != "Scarp-darwin-arm64.zip" {
		t.Fatalf("expected arm64 asset, got %+v", a)
	}
	if chk != "https://example.com/checksums.txt" {
		t.Fatalf("unexpected checksums URL: %q", chk)
	}

	la, lchk := pickReleaseAsset(assets, "linux", "amd64")
	if la == nil || la.Name != "Scarp-linux-amd64.tar.gz" {
		t.Fatalf("expected linux amd64 tar.gz asset, got %+v", la)
	}
	if lchk != "https://example.com/checksums.txt" {
		t.Fatalf("unexpected linux checksums URL: %q", lchk)
	}

	// Windows updates replace scarp.exe from the zip, never run the installer.
	if wa, _ := pickReleaseAsset(assets, "windows", "amd64"); wa == nil || wa.Name != "Scarp-windows-amd64.zip" {
		t.Fatalf("expected windows amd64 zip asset, got %+v", wa)
	}

	sum := strings.Repeat("DEADBEEF", 8)
	body := "abcd1234  Scarp-darwin-amd64.zip\n" + sum + "  Scarp-darwin-arm64.zip\n"
	if got := parseChecksumForAsset(body, "Scarp-darwin-arm64.zip"); got != strings.ToLower(sum) {
		t.Fatalf("parseChecksumForAsset = %q, want %s", got, strings.ToLower(sum))
	}
	// A line that is not a SHA-256 digest is no entry at all.
	if got := parseChecksumForAsset(body, "Scarp-darwin-amd64.zip"); got != "" {
		t.Fatalf("short digest must be ignored, got %q", got)
	}
}

func TestCheckForUpdatesAgainstMockGitHub(t *testing.T) {
	prevVer := Version
	Version = "1.0.0"
	defer func() { Version = prevVer }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/latest" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(githubRelease{
			TagName: "v1.2.0",
			Name:    "Scarp 1.2.0",
			Body:    "- New 3-Way Merge\n- Auto-updater",
			HTMLURL: "https://github.com/fedigojs/scarp/releases/tag/v1.2.0",
			Assets: []githubAsset{
				{Name: "Scarp-darwin-arm64.zip", Size: 25_000_000, BrowserDownloadURL: "https://example.com/arm64.zip"},
				{Name: "Scarp-darwin-amd64.zip", Size: 25_000_000, BrowserDownloadURL: "https://example.com/amd64.zip"},
				{Name: "Scarp-linux-amd64.tar.gz", Size: 22_000_000, BrowserDownloadURL: "https://example.com/linux-amd64.tar.gz"},
				{Name: "Scarp-linux-arm64.tar.gz", Size: 22_000_000, BrowserDownloadURL: "https://example.com/linux-arm64.tar.gz"},
				{Name: "Scarp-windows-amd64.zip", Size: 13_000_000, BrowserDownloadURL: "https://example.com/windows-amd64.zip"},
				{Name: "Scarp-windows-amd64-setup.exe", Size: 15_000_000, BrowserDownloadURL: "https://example.com/windows-amd64-setup.exe"},
				{Name: "checksums.txt", Size: 256, BrowserDownloadURL: "https://example.com/checksums.txt"},
			},
		})
	}))
	defer srv.Close()

	svc := NewService()
	svc.apiBaseURL = srv.URL
	svc.httpClient = srv.Client()

	info, err := svc.CheckForUpdates()
	if err != nil {
		t.Fatalf("CheckForUpdates failed: %v", err)
	}
	if !info.Available || info.LatestVersion != "1.2.0" || info.CurrentVersion != "1.0.0" {
		t.Fatalf("unexpected UpdateInfo: %+v", *info)
	}
	if info.AssetURL == "" || info.ChecksumsURL == "" {
		t.Fatalf("expected asset & checksums URLs, got %+v", *info)
	}
}

func TestCheckForUpdatesFallsBackOnRateLimit403(t *testing.T) {
	prevVer := Version
	Version = "1.0.3"
	defer func() { Version = prevVer }()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer apiSrv.Close()

	var webSrv *httptest.Server
	webSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, webSrv.URL+"/releases/tag/v1.0.4", http.StatusFound)
		default:
			if r.Method == http.MethodHead {
				w.Header().Set("Content-Length", "12345678")
				w.WriteHeader(http.StatusOK)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer webSrv.Close()

	svc := NewService()
	svc.apiBaseURL = apiSrv.URL
	svc.webBaseURL = webSrv.URL
	svc.httpClient = webSrv.Client()

	info, err := svc.CheckForUpdates()
	if err != nil {
		t.Fatalf("expected web redirect fallback on 403, got error: %v", err)
	}
	if !info.Available || info.LatestVersion != "1.0.4" || info.CurrentVersion != "1.0.3" {
		t.Fatalf("unexpected fallback UpdateInfo: %+v", *info)
	}
	if info.AssetURL == "" || info.AssetSize != 12345678 {
		t.Fatalf("expected fallback asset URL & size, got %+v", *info)
	}
}
