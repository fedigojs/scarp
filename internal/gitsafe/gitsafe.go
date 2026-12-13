// Package gitsafe keeps git from running programs that an untrusted repository names in its own
// configuration.
//
// A folder that arrives with its .git (a zip, a shared drive, a copied project) brings
// .git/config and .git/hooks along. Git runs programs from there on ordinary commands: filters
// on status and checkout, textconv on diff and blame, merge drivers, hooks on commit, an ssh
// command or upload-pack on fetch. Scarp runs git by itself as soon as a project opens, so
// until the user trusts the project every such setting from the repository's own config files
// is replaced with a harmless value. The user's global and system settings stay in effect.
package gitsafe

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"scarp/internal/trust"
)

// Args returns git options to put in front of every other option when Scarp runs git in
// repoRoot. They come first so that Scarp's own -c options (Git accounts) still win. Nil for a
// trusted repository.
func Args(repoRoot string) []string {
	if repoRoot == "" || trust.Shared().IsTrusted(repoRoot) {
		return nil
	}
	args := []string{
		"-c", "core.fsmonitor=false",
		// Hooks are files inside .git; pointing git at an empty path disables all of them.
		"-c", "core.hooksPath=" + os.DevNull,
	}
	return append(args, cachedOverrides(repoRoot)...)
}

// mergeFileDriver does what git's built-in text merge does, so a merge in an untrusted project
// still merges instead of running the repository's own driver.
const mergeFileDriver = "git merge-file -L ours -L base -L theirs %A %O %B"

// Settings that name a single program, and the value to use when the user's own config does
// not set them either. Keys are as `git config --list` prints them (lower-case).
var programDefaults = map[string]string{
	"core.sshcommand":           "ssh",
	"core.askpass":              "",
	"core.editor":               "true",
	"sequence.editor":           "true",
	"core.alternaterefscommand": "",
	"gpg.program":               "gpg",
	"gpg.openpgp.program":       "gpg",
	"gpg.x509.program":          "gpgsm",
	"gpg.ssh.program":           "ssh-keygen",
	"gpg.ssh.defaultkeycommand": "",
}

type entry struct {
	scope string // system, global, local, worktree, command
	key   string // section and name lower-case, subsection as written
	value string
}

func fromRepo(e entry) bool { return e.scope == "local" || e.scope == "worktree" }

// overrides turns the repository's config entries into -c options that neutralize every
// setting git would run as a program.
func overrides(entries []entry) []string {
	var out []string
	done := map[string]bool{}
	set := func(key, value string) {
		out = append(out, "-c", key+"="+value)
	}
	first := func(key string) bool {
		if done[key] {
			return false
		}
		done[key] = true
		return true
	}
	// userValues are the values of key from the user's own (system/global) config, in order.
	userValues := func(key string) []string {
		var vals []string
		for _, e := range entries {
			if !fromRepo(e) && e.scope != "command" && e.key == key {
				vals = append(vals, e.value)
			}
		}
		return vals
	}
	userValue := func(key, fallback string) string {
		if vals := userValues(key); len(vals) > 0 {
			return vals[len(vals)-1]
		}
		return fallback
	}

	for _, e := range entries {
		if !fromRepo(e) {
			continue
		}
		section, sub, name := splitKey(e.key)
		switch {
		case section == "filter" && sub != "":
			// An empty command means "no filter"; required=false keeps git from failing then.
			if first("filter." + sub) {
				prefix := "filter." + sub + "."
				set(prefix+"clean", "")
				set(prefix+"smudge", "")
				set(prefix+"process", "")
				set(prefix+"required", "false")
			}
		case section == "diff" && sub != "" && name == "textconv":
			// diff.<driver>.command and diff.external are covered by --no-ext-diff, which
			// Scarp passes to every diff-producing command (internal/git).
			if first(e.key) {
				set(e.key, "cat")
			}
		case section == "merge" && sub != "" && name == "driver":
			if first(e.key) {
				set(e.key, mergeFileDriver)
			}
		case section == "credential" && name == "helper":
			// An empty value clears the helper list; then the user's own helpers come back.
			if first(e.key) {
				set(e.key, "")
				for _, v := range userValues(e.key) {
					set(e.key, v)
				}
			}
		case section == "remote" && sub != "" && (name == "uploadpack" || name == "receivepack"):
			// Over a local path or file:// git runs this program here, and the first value
			// wins, so a later -c cannot replace it. Refuse local remotes instead (over ssh
			// it runs on the server).
			done["block file"] = true
		case section == "submodule" && sub != "" && name == "update" && strings.HasPrefix(e.value, "!"):
			set(e.key, "checkout")
		case e.key == "core.gitproxy":
			// The proxy list is first-match-wins, so a later -c cannot replace the
			// repository's entry. Refuse git:// instead.
			done["block git"] = true
		case section == "protocol" && name == "allow":
			// ext:: runs any command; the repository must not be able to allow it (directly,
			// or through protocol.allow plus a url.insteadOf rewrite).
			if sub == "" {
				set(e.key, userValue(e.key, "user"))
			} else {
				set(e.key, userValue(e.key, protocolDefault(sub)))
			}
			done["protocol.ext"] = true
		default:
			if fallback, ok := programDefaults[e.key]; ok && first(e.key) {
				set(e.key, userValue(e.key, fallback))
			}
		}
	}
	// protocol.<name>.allow wins over protocol.allow, so this keeps ext:: refused whatever
	// the repository set.
	if done["protocol.ext"] {
		set("protocol.ext.allow", userValue("protocol.ext.allow", "never"))
	}
	// Last, so nothing above (or the user's own config) allows them again.
	if done["block file"] {
		set("protocol.file.allow", "never")
	}
	if done["block git"] {
		set("protocol.git.allow", "never")
	}
	return out
}

func protocolDefault(name string) string {
	switch strings.ToLower(name) {
	case "http", "https", "ssh", "git":
		return "always"
	case "ext":
		return "never"
	}
	return "user"
}

// splitKey splits "section.sub.section.name" into its parts; the subsection may contain dots.
func splitKey(key string) (section, sub, name string) {
	i := strings.IndexByte(key, '.')
	j := strings.LastIndexByte(key, '.')
	if i < 0 {
		return key, "", ""
	}
	if i == j {
		return key[:i], "", key[i+1:]
	}
	return key[:i], key[i+1 : j], key[j+1:]
}

// --- reading and caching the config ---

type stamp struct {
	path  string
	mod   time.Time
	size  int64
	exist bool
}

func stampOf(path string) stamp {
	st := stamp{path: path}
	if fi, err := os.Stat(path); err == nil {
		st.mod, st.size, st.exist = fi.ModTime(), fi.Size(), true
	}
	return st
}

type cacheEntry struct {
	files []stamp
	args  []string
}

func (c cacheEntry) fresh() bool {
	if len(c.files) == 0 {
		return false
	}
	for _, f := range c.files {
		if stampOf(f.path) != f {
			return false
		}
	}
	return true
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cacheEntry{}
)

// cachedOverrides reads the repository's config once and again only after one of its config
// files changes: git status polling runs git often.
func cachedOverrides(repoRoot string) []string {
	cacheMu.Lock()
	c, ok := cache[repoRoot]
	cacheMu.Unlock()
	if ok && c.fresh() {
		return c.args
	}
	entries, files, err := readConfig(repoRoot)
	if err != nil {
		return nil
	}
	c = cacheEntry{files: files, args: overrides(entries)}
	cacheMu.Lock()
	cache[repoRoot] = c
	cacheMu.Unlock()
	return c.args
}

// readConfig lists every config entry git sees in repoRoot (includes resolved), plus stamps of
// the repository's config files so the cache can tell when to read again. Listing config runs
// no programs.
func readConfig(repoRoot string) ([]entry, []stamp, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "config", "--list", "--show-scope", "--show-origin", "-z")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return nil, nil, err
	}
	var entries []entry
	seen := map[string]bool{}
	var files []stamp
	addFile := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			files = append(files, stampOf(p))
		}
	}
	// Records are scope NUL origin NUL key LF value NUL.
	parts := bytes.Split(out, []byte{0})
	for i := 0; i+2 < len(parts); i += 3 {
		scope, origin, kv := string(parts[i]), string(parts[i+1]), string(parts[i+2])
		key, value, _ := strings.Cut(kv, "\n")
		e := entry{scope: scope, key: key, value: value}
		entries = append(entries, e)
		if fromRepo(e) {
			if p, ok := strings.CutPrefix(origin, "file:"); ok {
				if !filepath.IsAbs(p) {
					p = filepath.Join(repoRoot, p)
				}
				addFile(filepath.Clean(p))
			}
		}
	}
	return entries, files, nil
}
