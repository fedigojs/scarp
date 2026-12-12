package gitaccounts

const (
	envUsername = "SCARP_GIT_USERNAME"
	envToken    = "SCARP_GIT_TOKEN" //nolint:gosec // G101: an environment variable name, not a credential
)

// credentialHelper answers git's `get` with the account from the environment and ignores
// `store`/`erase`, so the token never reaches the user's own credential store. The token travels
// in the git process environment only: it is not part of argv, the remote URL or Scarp's Git
// console.
const credentialHelper = `!f() { test "$1" = get || exit 0; printf 'username=%s\npassword=%s\n' "$` +
	envUsername + `" "$` + envToken + `"; }; f`

// credentialArgs returns the git global options and extra environment that make git
// authenticate to acc.Host over HTTPS with token. The empty helper first resets any helpers from
// the user's config (osxkeychain, manager...) for that host only; other hosts are untouched.
func credentialArgs(acc Account, token string) (args []string, env []string) {
	if acc.Host == "" || token == "" {
		return nil, nil
	}
	key := "credential.https://" + acc.Host + ".helper"
	args = []string{"-c", key + "=", "-c", key + "=" + credentialHelper}
	env = []string{envUsername + "=" + gitUsername(acc), envToken + "=" + token}
	return args, env
}

// gitUsername is the HTTPS user name to send with the token.
func gitUsername(acc Account) string {
	if acc.Username != "" {
		return acc.Username
	}
	switch acc.Provider {
	case ProviderGitHub:
		return "x-access-token"
	case ProviderGitLab:
		return "oauth2"
	case ProviderBitbucket:
		return "x-bitbucket-api-token-auth"
	}
	if acc.Login != "" {
		return acc.Login
	}
	return "git"
}
