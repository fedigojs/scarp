package git

import (
	"slices"
	"sync/atomic"
)

// Preferences are the Git options from Settings that apply to every git command Scarp runs.
type Preferences struct {
	// PruneOnFetch removes remote-tracking branches deleted on the server (fetch --prune).
	PruneOnFetch bool
	// Signing: "" follows the user's git config, "always" / "never" override
	// commit.gpgSign and tag.gpgSign.
	Signing string
	// SkipHooks passes --no-verify to commit and push, so pre-commit, commit-msg and
	// pre-push hooks do not run.
	SkipHooks bool
	// FirstParentLog shows only the first-parent chain of each branch in the Git Log.
	FirstParentLog bool
	// CIOutsideStatuses reads the status check rollup for the CI column, so commit statuses from
	// outside CI (Woodpecker, Jenkins…) show next to GitHub Actions. Off: Actions runs only.
	CIOutsideStatuses bool
}

// DefaultPreferences matches what Scarp did before the settings existed.
func DefaultPreferences() Preferences {
	return Preferences{PruneOnFetch: true}
}

var preferences atomic.Pointer[Preferences]

// SetPreferences applies the Git settings (at startup and whenever Settings are saved). A
// package function so the frontend bindings don't expose it.
func SetPreferences(p Preferences) {
	preferences.Store(&p)
}

func currentPreferences() Preferences {
	if p := preferences.Load(); p != nil {
		return *p
	}
	return DefaultPreferences()
}

// signingArgs override the signing config for this command. They go into the command line
// only, so the Git console shows the command as the user would type it.
func signingArgs(p Preferences) []string {
	switch p.Signing {
	case "always":
		return []string{"-c", "commit.gpgSign=true", "-c", "tag.gpgSign=true"}
	case "never":
		return []string{"-c", "commit.gpgSign=false", "-c", "tag.gpgSign=false"}
	}
	return nil
}

// hookSubcommands run client hooks that --no-verify skips.
var hookSubcommands = map[string]bool{"commit": true, "push": true}

// withNoVerify adds --no-verify right after the subcommand of commit and push when hooks are
// switched off. It stays visible in the Git console, so it is clear the hooks were skipped.
func withNoVerify(p Preferences, args []string) []string {
	if !p.SkipHooks || slices.Contains(args, "--no-verify") {
		return args
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-c" || a == "-C" {
			i++
			continue
		}
		if len(a) > 0 && a[0] == '-' {
			continue
		}
		if !hookSubcommands[a] {
			return args
		}
		out := make([]string, 0, len(args)+1)
		out = append(out, args[:i+1]...)
		out = append(out, "--no-verify")
		return append(out, args[i+1:]...)
	}
	return args
}

// FetchArgs builds `git fetch --all` with the prune setting applied (also used for SSH projects).
func FetchArgs() []string {
	if currentPreferences().PruneOnFetch {
		return []string{"fetch", "--all", "--prune"}
	}
	return []string{"fetch", "--all"}
}
