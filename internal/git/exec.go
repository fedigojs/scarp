package git

import (
	"os"
	"strings"
	"time"

	"scarp/internal/trust"
)

const (
	// localGitTimeout bounds purely local commands (status, log, diff, commit...). Generous on
	// purpose: huge monorepos can legitimately take a while, but nothing should hang forever.
	localGitTimeout = 2 * time.Minute
	// networkGitTimeout bounds commands that talk to a remote. Without a bound, a hidden SSH
	// passphrase / host-key prompt or a dead network leaves the UI spinning forever.
	networkGitTimeout = 5 * time.Minute
)

var networkSubcommands = map[string]bool{
	"fetch": true, "pull": true, "push": true, "clone": true, "ls-remote": true,
	"submodule": true, "remote": true, "lfs": true,
}

// talksToRemote reports whether a command contacts a remote and therefore needs credentials.
// Unlike networkSubcommands (used for timeouts) it excludes local bookkeeping such as
// `git remote add` or `git remote get-url`.
func talksToRemote(args []string) bool {
	sub := firstGitSubcommand(args)
	switch sub {
	case "fetch", "pull", "push", "ls-remote", "submodule", "lfs":
		return true
	case "remote":
		for i, a := range args {
			if a == "remote" {
				if i+1 < len(args) {
					switch args[i+1] {
					case "update", "prune", "show":
						return true
					}
				}
				break
			}
		}
	}
	return false
}

// firstGitSubcommand returns the git subcommand from an argument list, skipping global options
// such as `-c key=value` or `-C dir`.
func firstGitSubcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-c" || a == "-C" {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		return a
	}
	return ""
}

func gitTimeoutFor(args []string) time.Duration {
	if networkSubcommands[firstGitSubcommand(args)] {
		return networkGitTimeout
	}
	return localGitTimeout
}

// gitEnv is the environment for every git process Scarp starts.
//   - GIT_TERMINAL_PROMPT=0: never block on an invisible username/password prompt.
//   - GIT_OPTIONAL_LOCKS=0: background `git status` polling must not take index.lock, otherwise
//     the user's own commit (in Scarp or in a terminal) randomly fails with
//     "Unable to create '.git/index.lock': File exists".
//   - LC_ALL=C: stable, parseable output.
func gitEnv(extra ...string) []string {
	env := append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0",
		"LC_ALL=C",
	)
	return append(env, extra...)
}

// restrictedArgs are git options for repositories the user has not trusted. Scarp runs git
// status on its own as soon as a project opens; a repository's .git/config can name a program
// in core.fsmonitor that every status then runs (a downloaded or shared folder brings its .git
// along). Until the project is trusted that setting is switched off.
func restrictedArgs(repoRoot string) []string {
	if trust.Shared().IsTrusted(repoRoot) {
		return nil
	}
	return []string{"-c", "core.fsmonitor=false"}
}
