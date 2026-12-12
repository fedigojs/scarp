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

// credentialArgs returns the git global options and extra environment for network commands of a
// project bound to acc. The empty helper first resets every credential helper from the user's
// config (osxkeychain, manager...) for all hosts, so git never falls back to credentials Scarp does
// not control; then only acc.Host gets the account's token. Without a token HTTPS remotes get no
// credentials at all (SSH remotes still use the user's SSH key).
func credentialArgs(acc Account, token string) (args []string, env []string) {
	args = []string{"-c", "credential.helper="}
	if acc.Host == "" || token == "" {
		return args, nil
	}
	args = append(args, "-c", "credential.https://"+acc.Host+".helper="+credentialHelper)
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
