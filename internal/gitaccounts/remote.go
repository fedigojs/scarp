package gitaccounts

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"scarp/internal/gitsafe"
)

// remoteInfo is a parsed remote URL.
type remoteInfo struct {
	Name   string
	URL    string
	Scheme string // "https", "http", "ssh" or "file"
	Host   string // lower-case, without port
	Path   string // "owner/repo" (or "group/sub/repo"), without .git
}

// parseRemoteURL understands https://host/owner/repo(.git), ssh://user@host[:port]/owner/repo
// and scp-style user@host:owner/repo.
func parseRemoteURL(raw string) (remoteInfo, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return remoteInfo{}, false
	}
	info := remoteInfo{URL: raw}
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return remoteInfo{}, false
		}
		info.Scheme = strings.ToLower(u.Scheme)
		if strings.HasPrefix(info.Scheme, "git+") || info.Scheme == "git" {
			info.Scheme = "ssh"
		}
		info.Host = strings.ToLower(u.Hostname())
		info.Path = u.Path
	} else {
		// scp-like syntax: [user@]host:path. A path with a slash before the colon is local.
		colon := strings.Index(raw, ":")
		if colon <= 0 || strings.Contains(raw[:colon], "/") {
			return remoteInfo{Scheme: "file", URL: raw}, true
		}
		host := raw[:colon]
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
		info.Scheme = "ssh"
		info.Host = strings.ToLower(host)
		info.Path = raw[colon+1:]
	}
	info.Path = strings.TrimSuffix(strings.Trim(info.Path, "/"), ".git")
	return info, true
}

// gitEnv mirrors internal/git: never prompt, never take optional locks, stable output.
func gitEnv(extra ...string) []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	return append(env, extra...)
}

func runGit(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	// gitsafe options first: an untrusted repository's config must not name the programs this
	// git runs (ssh command, upload-pack, ext:: remotes), and the account's -c options win.
	full := append(gitsafe.Args(dir), "-C", dir)
	cmd := exec.CommandContext(ctx, "git", append(full, args...)...)
	cmd.WaitDelay = 3 * time.Second
	cmd.Env = gitEnv(env...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(msg)
	}
	return strings.TrimSpace(out.String()), nil
}

func gitQuick(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return runGit(ctx, dir, nil, args...)
}

// repoTopLevel returns the git work tree root for dir, or "" if dir is not in a repository.
func repoTopLevel(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	top, err := gitQuick(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return top
}

// mainWorktree returns the main work tree of the repository whose work tree is top: top itself
// for an ordinary checkout, the original checkout for a linked worktree, "" when it can't be told
// (a bare repository, or not a repository).
func mainWorktree(top string) string {
	common, err := gitQuick(top, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || common == "" || filepath.Base(common) != ".git" {
		return ""
	}
	return filepath.Dir(common)
}

// repoRemotes lists the repository's remotes, "origin" first.
func repoRemotes(root string) []remoteInfo {
	names, err := gitQuick(root, "remote")
	if err != nil || names == "" {
		return nil
	}
	var out []remoteInfo
	for _, name := range strings.Fields(names) {
		u, err := gitQuick(root, "remote", "get-url", name)
		if err != nil {
			continue
		}
		info, ok := parseRemoteURL(u)
		if !ok {
			continue
		}
		info.Name = name
		if name == "origin" {
			out = append([]remoteInfo{info}, out...)
		} else {
			out = append(out, info)
		}
	}
	return out
}

// applyIdentity writes the account's commit author into the repository's own config, so commits
// from Scarp and from a terminal in that repository use the same identity.
func applyIdentity(root string, acc Account) error {
	if acc.Name != "" {
		if _, err := gitQuick(root, "config", "--local", "user.name", acc.Name); err != nil {
			return err
		}
	}
	if acc.Email != "" {
		if _, err := gitQuick(root, "config", "--local", "user.email", acc.Email); err != nil {
			return err
		}
	}
	return nil
}
