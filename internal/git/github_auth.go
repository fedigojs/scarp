package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"scarp/internal/fsutil"
	"scarp/internal/gitaccounts"
	"scarp/internal/tools"
)

// GitHub token resolution, in order: GITHUB_TOKEN / GH_TOKEN env, a token saved in Scarp
// (<UserConfigDir>/scarp/github-token, 0600), a github.com account from Settings → Git accounts
// (kept in the system keychain) and finally `gh auth token`. The token never
// leaves the Go side.

var (
	ghCLIMu        sync.Mutex
	ghCLIToken     string
	ghCLICheckedAt time.Time
)

const ghCLIRecheck = 30 * time.Second

func githubTokenFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "scarp", "github-token"), nil
}

func readStoredGitHubToken() string {
	p, err := githubTokenFile()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func writeStoredGitHubToken(token string) error {
	p, err := githubTokenFile()
	if err != nil {
		return err
	}
	if token == "" {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomic(p, []byte(token+"\n"), 0o600); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}

func ghCLIAuthToken() string {
	ghCLIMu.Lock()
	defer ghCLIMu.Unlock()
	if ghCLIToken != "" || time.Since(ghCLICheckedAt) < ghCLIRecheck {
		return ghCLIToken
	}
	ghCLICheckedAt = time.Now()
	ghBin := tools.FindBinary("gh")
	if ghBin == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, ghBin, "auth", "token", "--hostname", "github.com").Output()
	if err == nil {
		ghCLIToken = strings.TrimSpace(string(out))
	}
	return ghCLIToken
}

// githubToken returns the token and where it came from ("env", "scarp", "account", "gh" or "").
func githubToken() (string, string) {
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		return tok, "env"
	}
	if tok := strings.TrimSpace(os.Getenv("GH_TOKEN")); tok != "" {
		return tok, "env"
	}
	if tok := readStoredGitHubToken(); tok != "" {
		return tok, "scarp"
	}
	if tok := gitaccounts.TokenForHost("github.com"); tok != "" {
		return tok, "account"
	}
	if tok := ghCLIAuthToken(); tok != "" {
		return tok, "gh"
	}
	return "", ""
}

// projectAPIToken is gitaccounts.APIToken; a variable so tests can stand in for the keychain.
var projectAPIToken = gitaccounts.APIToken

// githubTokenFor returns the token for GitHub API calls about the repository at root. A project
// bound to a Git account uses that account's token and nothing else ("project"), so pull
// requests and comments are never posted as a different identity. Only projects using the
// system Git setup (or no accounts at all) fall back to the environment, Scarp's stored token,
// another account on github.com or the gh CLI.
func githubTokenFor(root string) (token, source, account string, err error) {
	tok, name, use, err := projectAPIToken(root, "github.com")
	if err != nil {
		return "", "", name, err
	}
	if use {
		return tok, "project", name, nil
	}
	tok, src := githubToken()
	return tok, src, "", nil
}
