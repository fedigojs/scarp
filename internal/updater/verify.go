package updater

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
)

// releaseAssetHosts are the hosts GitHub serves release downloads from (github.com redirects
// to one of the *.githubusercontent.com CDNs).
var releaseAssetHosts = map[string]bool{
	"github.com":                            true,
	"objects.githubusercontent.com":         true,
	"release-assets.githubusercontent.com":  true,
	"github-releases.githubusercontent.com": true,
}

// validateReleaseURL accepts only https release-download URLs of this repository.
// URLs under the configured webBaseURL are also accepted (used by tests with a mock server).
func (s *Service) validateReleaseURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if base := strings.TrimRight(s.webBaseURL, "/"); base != "" && !strings.HasPrefix(base, "https://github.com/") {
		// Non-default base (tests / self-hosted mirror): require the same origin and a release path.
		if bu, err := url.Parse(base); err == nil && u.Scheme == bu.Scheme && u.Host == bu.Host &&
			strings.HasPrefix(u.Path, bu.Path+"/releases/download/") {
			return nil
		}
		return errors.New("URL is not a release asset of the configured repository")
	}
	if u.Scheme != "https" || u.Host != "github.com" || u.User != nil {
		return errors.New("only https://github.com release assets are allowed")
	}
	prefix := fmt.Sprintf("/%s/%s/releases/download/", defaultOwner, defaultRepo)
	if !strings.HasPrefix(u.Path, prefix) || strings.Contains(u.Path, "..") {
		return fmt.Errorf("URL must start with https://github.com%s", prefix)
	}
	return nil
}

// checkReleaseRedirect keeps redirects on GitHub's release CDN and over https.
func (s *Service) checkReleaseRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if len(via) > 0 && via[0].URL.Scheme == "http" && req.URL.Host == via[0].URL.Host {
		return nil // mock servers in tests
	}
	if req.URL.Scheme != "https" || !releaseAssetHosts[req.URL.Hostname()] {
		return fmt.Errorf("redirect to untrusted host %q blocked", req.URL.Host)
	}
	return nil
}

// verifySameAppIdentity makes sure the downloaded bundle is Scarp and, if the installed app is
// signed with a Developer ID, that both are signed by the same team.
func verifySameAppIdentity(installedApp string, newApp string) error {
	curID, curTeam := bundleSigningIdentity(installedApp)
	newID, newTeam := bundleSigningIdentity(newApp)
	return compareAppIdentity(curID, curTeam, newID, newTeam)
}

// compareAppIdentity holds the rules of verifySameAppIdentity. An ad-hoc install (no team)
// accepts any team, which is how it moves to a Developer ID release; from then on the team is
// pinned, so neither an ad-hoc nor another team's bundle can replace it.
func compareAppIdentity(curID, curTeam, newID, newTeam string) error {
	if curID != "" && newID != curID {
		return fmt.Errorf("downloaded bundle identifier %q does not match installed %q", newID, curID)
	}
	if curTeam != "" && newTeam != curTeam {
		return fmt.Errorf("downloaded bundle is signed by team %q, installed app by %q", newTeam, curTeam)
	}
	return nil
}

// bundleSigningIdentity returns (Identifier, TeamIdentifier) from `codesign -dv`. Ad-hoc
// signatures report "TeamIdentifier=not set", which is returned as "".
func bundleSigningIdentity(app string) (string, string) {
	out, _ := exec.Command("codesign", "-dv", "--verbose=2", filepath.Clean(app)).CombinedOutput()
	return parseCodesignIdentity(string(out))
}

func parseCodesignIdentity(out string) (id string, team string) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "Identifier="); ok {
			id = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "TeamIdentifier="); ok {
			v = strings.TrimSpace(v)
			if v != "not set" {
				team = v
			}
		}
	}
	return id, team
}
