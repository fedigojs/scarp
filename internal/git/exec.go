package git

import (
	"os"
	"strings"
	"time"

	"scarp/internal/gitsafe"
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

// restrictedArgs are git options for repositories the user has not trusted: settings in the
// repository's own config that would run a program (fsmonitor, filters, hooks, ...) are
// switched off until the project is trusted. See internal/gitsafe.
func restrictedArgs(repoRoot string) []string {
	return gitsafe.Args(repoRoot)
}

// extDiffSubcommands produce diffs that honor diff.external and diff.<driver>.command.
var extDiffSubcommands = map[string]bool{
	"diff": true, "log": true, "show": true, "format-patch": true, "whatchanged": true,
}

// withNoExtDiff adds --no-ext-diff right after the subcommand of diff-producing commands. Scarp
// parses git's own diff format, so a user's external diff tool (diff.external) must not replace
// it, and in an untrusted repository diff.<driver>.command must not run.
func withNoExtDiff(args []string) []string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-c" || a == "-C" {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		at := -1
		switch {
		case extDiffSubcommands[a]:
			at = i + 1
		case a == "stash" && i+1 < len(args) && args[i+1] == "show":
			at = i + 2
		}
		if at < 0 {
			return args
		}
		out := make([]string, 0, len(args)+1)
		out = append(out, args[:at]...)
		out = append(out, "--no-ext-diff")
		return append(out, args[at:]...)
	}
	return args
}
