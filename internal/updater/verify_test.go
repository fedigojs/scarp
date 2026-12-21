package updater

import (
	"net/http"
	"net/url"
	"testing"
)

func TestValidateReleaseURL(t *testing.T) {
	s := NewService()
	ok := []string{
		"https://github.com/fedigojs/scarp/releases/download/v1.0.5/Scarp-darwin-universal.zip",
		"https://github.com/fedigojs/scarp/releases/download/v1.0.5/checksums.txt",
	}
	bad := []string{
		"http://github.com/fedigojs/scarp/releases/download/v1/x.zip",
		"https://evil.com/fedigojs/scarp/releases/download/v1/x.zip",
		"https://github.com/attacker/scarp/releases/download/v1/x.zip",
		"https://github.com.evil.com/fedigojs/scarp/releases/download/v1/x.zip",
		"https://user@github.com/fedigojs/scarp/releases/download/v1/x.zip",
		"https://github.com/fedigojs/scarp/releases/download/../../../attacker/x.zip",
		"file:///tmp/x.zip",
		"",
	}
	for _, u := range ok {
		if err := s.validateReleaseURL(u); err != nil {
			t.Errorf("expected %q to be allowed: %v", u, err)
		}
	}
	for _, u := range bad {
		if err := s.validateReleaseURL(u); err == nil {
			t.Errorf("expected %q to be rejected", u)
		}
	}
}

func TestCheckReleaseRedirect(t *testing.T) {
	s := NewService()
	mk := func(raw string) *http.Request {
		u, _ := url.Parse(raw)
		return &http.Request{URL: u}
	}
	via := []*http.Request{mk("https://github.com/fedigojs/scarp/releases/download/v1/x.zip")}
	if err := s.checkReleaseRedirect(mk("https://objects.githubusercontent.com/abc"), via); err != nil {
		t.Fatalf("CDN redirect should be allowed: %v", err)
	}
	if err := s.checkReleaseRedirect(mk("https://evil.com/x.zip"), via); err == nil {
		t.Fatal("redirect to foreign host must be blocked")
	}
	if err := s.checkReleaseRedirect(mk("http://objects.githubusercontent.com/abc"), via); err == nil {
		t.Fatal("downgrade to http must be blocked")
	}
}

func TestDownloadAndInstallRejectsUntrustedInput(t *testing.T) {
	s := NewService()
	cases := [][3]string{
		{"https://evil.com/x.zip", "x.zip", "https://github.com/fedigojs/scarp/releases/download/v1/checksums.txt"},
		{"https://github.com/fedigojs/scarp/releases/download/v1/x.zip", "x.zip", ""},
		{"https://github.com/fedigojs/scarp/releases/download/v1/x.zip", "../x.zip", "https://github.com/fedigojs/scarp/releases/download/v1/checksums.txt"},
	}
	for _, c := range cases {
		if err := s.DownloadAndInstallUpdate(c[0], c[1], c[2]); err == nil {
			t.Errorf("expected rejection for %v", c)
		}
	}
}

func TestParseCodesignIdentity(t *testing.T) {
	id, team := parseCodesignIdentity("Executable=/x\nIdentifier=com.fedigojs.scarp\nFormat=app bundle\nTeamIdentifier=not set\n")
	if id != "com.fedigojs.scarp" || team != "" {
		t.Fatalf("got %q %q", id, team)
	}
	_, team = parseCodesignIdentity("Identifier=a\nTeamIdentifier=ABCDE12345\n")
	if team != "ABCDE12345" {
		t.Fatalf("team %q", team)
	}
}

// The move from ad-hoc releases to Developer ID ones: an ad-hoc install must take the first
// Developer ID build, and a Developer ID install must refuse anything not signed by its team.
func TestCompareAppIdentity(t *testing.T) {
	const id, team, other = "dev.scarp.ide", "ABCDE12345", "ZYXWV98765"
	cases := []struct {
		name                           string
		curID, curTeam, newID, newTeam string
		ok                             bool
	}{
		{"ad hoc to ad hoc", id, "", id, "", true},
		{"ad hoc to Developer ID", id, "", id, team, true},
		{"Developer ID to the same team", id, team, id, team, true},
		{"Developer ID to ad hoc", id, team, id, "", false},
		{"Developer ID to another team", id, team, id, other, false},
		{"another app, same team", id, team, "com.example.other", team, false},
		{"another app from an ad hoc install", id, "", "com.example.other", team, false},
	}
	for _, c := range cases {
		err := compareAppIdentity(c.curID, c.curTeam, c.newID, c.newTeam)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
	}
}

func TestParseCodesignIdentityDeveloperID(t *testing.T) {
	out := `Executable=/Applications/Scarp.app/Contents/MacOS/scarp
Identifier=dev.scarp.ide
Format=app bundle with Mach-O thin (arm64)
CodeDirectory v=20500 size=39150 flags=0x10000(runtime) hashes=1213+7 location=embedded
Signature size=9046
Authority=Developer ID Application: Example (ABCDE12345)
Authority=Developer ID Certification Authority
Authority=Apple Root CA
Timestamp=21 Dec 2026 at 12:00:00
Notarization Ticket=stapled
TeamIdentifier=ABCDE12345
Runtime Version=15.0.0
`
	id, team := parseCodesignIdentity(out)
	if id != "dev.scarp.ide" || team != "ABCDE12345" {
		t.Fatalf("got %q %q", id, team)
	}
}
