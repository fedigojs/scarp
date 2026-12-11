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
