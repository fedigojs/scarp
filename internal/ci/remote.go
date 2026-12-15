package ci

import (
	"net/url"
	"strings"
)

// repoFullName is the owner/name path of a git remote URL, as forges and Woodpecker name the
// repository: "git@github.com:ksu-24/app.git", "ssh://git@host:2222/group/sub/app" and
// "https://host/owner/app" give "ksu-24/app", "group/sub/app", "owner/app". "" when the URL is
// not a hosted repository (a local path).
func repoFullName(remote string) string {
	remote = strings.TrimSpace(remote)
	var path string
	switch {
	case strings.Contains(remote, "://"):
		u, err := url.Parse(remote)
		if err != nil || u.Host == "" || u.Scheme == "file" {
			return ""
		}
		path = u.Path
	case strings.Contains(remote, ":") && !strings.HasPrefix(remote, "/"):
		// scp-like: [user@]host:path
		_, after, _ := strings.Cut(remote, ":")
		path = after
	default:
		return ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if strings.Count(path, "/") < 1 {
		return ""
	}
	return path
}

// remoteHost is the lowercased host of a git remote URL ("" for a local path).
func remoteHost(remote string) string {
	remote = strings.TrimSpace(remote)
	switch {
	case strings.Contains(remote, "://"):
		u, err := url.Parse(remote)
		if err != nil || u.Scheme == "file" {
			return ""
		}
		return strings.ToLower(u.Hostname())
	case strings.Contains(remote, ":") && !strings.HasPrefix(remote, "/"):
		host, _, _ := strings.Cut(remote, ":")
		if _, h, ok := strings.Cut(host, "@"); ok {
			host = h
		}
		return strings.ToLower(host)
	}
	return ""
}
