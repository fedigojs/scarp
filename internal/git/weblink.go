package git

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// WebLink is a browser link to a file (and lines) on the repository's hosting site.
type WebLink struct {
	URL string `json:"url"`
	// Host is the kind of site: "GitHub", "GitLab", "Bitbucket" or "Gitea".
	Host string `json:"host"`
	// Note explains why the link may not show exactly the local lines (empty when it does).
	Note string `json:"note"`
}

// hostKind guesses the hosting software from the host name. Unknown hosts get GitHub-style
// links, which GitHub Enterprise and most mirrors understand.
func hostKind(host string) string {
	h := strings.ToLower(host)
	switch {
	case strings.Contains(h, "gitlab"):
		return "GitLab"
	case strings.Contains(h, "bitbucket"):
		return "Bitbucket"
	case strings.Contains(h, "gitea"), strings.Contains(h, "forgejo"), strings.Contains(h, "codeberg"):
		return "Gitea"
	}
	return "GitHub"
}

// webBaseFromRemote turns a remote URL into the repository's web address:
// git@github.com:o/r.git, ssh://git@host:2222/o/r.git and https://user:token@host/o/r.git all
// become https://host/o/r. Credentials and SSH ports never end up in the link.
func webBaseFromRemote(raw string) (base string, host string, err error) {
	raw = strings.TrimSpace(raw)
	if strings.ContainsAny(raw, " \t") || strings.Contains(raw, "::") {
		return "", "", fmt.Errorf("remote is not on a web host")
	}
	var path string
	switch {
	case strings.Contains(raw, "://"):
		u, perr := url.Parse(raw)
		if perr != nil || u.Hostname() == "" {
			return "", "", fmt.Errorf("cannot read remote URL")
		}
		switch u.Scheme {
		case "http", "https", "ssh", "git", "git+ssh", "ssh+git":
		default:
			return "", "", fmt.Errorf("remote is not on a web host")
		}
		host = u.Hostname()
		if (u.Scheme == "http" || u.Scheme == "https") && u.Port() != "" {
			host = u.Host
		}
		path = u.Path
	case strings.Contains(raw, ":") && !strings.HasPrefix(raw, "/"):
		// scp-like syntax: [user@]host:owner/repo.git
		hostPart, p, _ := strings.Cut(raw, ":")
		if i := strings.LastIndex(hostPart, "@"); i >= 0 {
			hostPart = hostPart[i+1:]
		}
		host, path = hostPart, p
	default:
		return "", "", fmt.Errorf("remote is a local path")
	}
	path = strings.Trim(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if host == "" || path == "" {
		return "", "", fmt.Errorf("cannot read remote URL")
	}
	scheme := "https"
	if strings.HasPrefix(raw, "http://") {
		scheme = "http"
	}
	return scheme + "://" + host + "/" + path, host, nil
}

// fileWebURL builds the link for one hosting kind. Lines are 1-based; 0 means none.
func fileWebURL(kind, base, rev, relPath string, line, endLine int) string {
	segs := strings.Split(strings.Trim(relPath, "/"), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	p := strings.Join(segs, "/")
	r := url.PathEscape(rev)
	if endLine < line {
		endLine = line
	}
	var u, anchor string
	switch kind {
	case "GitLab":
		u = base + "/-/blob/" + r + "/" + p
		if line > 0 {
			anchor = fmt.Sprintf("#L%d", line)
			if endLine > line {
				anchor += fmt.Sprintf("-%d", endLine)
			}
		}
	case "Bitbucket":
		u = base + "/src/" + r + "/" + p
		if line > 0 {
			anchor = fmt.Sprintf("#lines-%d", line)
			if endLine > line {
				anchor += fmt.Sprintf(":%d", endLine)
			}
		}
	case "Gitea":
		u = base + "/src/commit/" + r + "/" + p
		if line > 0 {
			anchor = fmt.Sprintf("#L%d", line)
			if endLine > line {
				anchor += fmt.Sprintf("-L%d", endLine)
			}
		}
	default:
		u = base + "/blob/" + r + "/" + p
		if line > 0 {
			anchor = fmt.Sprintf("#L%d", line)
			if endLine > line {
				anchor += fmt.Sprintf("-L%d", endLine)
			}
		}
	}
	return u + anchor
}

// GetFileWebLink returns a link to relPath (lines line..endLine, 0 for none) on the site the
// repository is hosted on. It points at the HEAD commit when that commit is on the remote, so
// the link keeps showing these lines; otherwise at the remote copy of the branch, with a note.
func (s *Service) GetFileWebLink(repoRoot string, relPath string, line int, endLine int) (*WebLink, error) {
	root, ok := resolveGitRoot(repoRoot)
	if !ok {
		return nil, errors.New("not a git repository")
	}
	relPath = strings.TrimSpace(relPath)
	if relPath == "" || strings.HasPrefix(relPath, "-") {
		return nil, errors.New("no file")
	}

	remote := ""
	if up, err := runGitOK(root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err == nil {
		if name, _, found := strings.Cut(strings.TrimSpace(up), "/"); found {
			remote = name
		}
	}
	remotes, _ := s.GetRemotes(root)
	var remoteURL string
	for _, want := range []string{remote, "origin"} {
		for _, r := range remotes {
			if want != "" && r.Name == want && remoteURL == "" {
				remote, remoteURL = r.Name, r.FetchURL
			}
		}
	}
	if remoteURL == "" && len(remotes) > 0 {
		remote, remoteURL = remotes[0].Name, remotes[0].FetchURL
	}
	if remoteURL == "" {
		return nil, errors.New("this repository has no remote")
	}
	base, host, err := webBaseFromRemote(remoteURL)
	if err != nil {
		return nil, fmt.Errorf("remote '%s': %w", remote, err)
	}
	kind := hostKind(host)

	note := ""
	rev := ""
	head, _ := runGitOK(root, "rev-parse", "HEAD")
	head = strings.TrimSpace(head)
	if head != "" {
		if out, err := runGitOK(root, "branch", "-r", "--contains", head, "--list", remote+"/*"); err == nil && strings.TrimSpace(out) != "" {
			rev = head
		}
	}
	if rev == "" {
		if up, err := runGitOK(root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err == nil && strings.HasPrefix(strings.TrimSpace(up), remote+"/") {
			rev = strings.TrimPrefix(strings.TrimSpace(up), remote+"/")
		} else if def, err := runGitOK(root, "symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD"); err == nil {
			rev = strings.TrimPrefix(strings.TrimSpace(def), remote+"/")
		} else {
			return nil, fmt.Errorf("the current commit is not on '%s' yet; push it first", remote)
		}
		note = fmt.Sprintf("Your commit is not pushed yet, so the link shows '%s' as it is on %s; its lines may differ.", rev, kind)
	} else if st, _ := runGitOK(root, "status", "--porcelain", "--", relPath); strings.TrimSpace(st) != "" {
		note = "The file has uncommitted changes, so the lines on " + kind + " may differ."
	}

	return &WebLink{URL: fileWebURL(kind, base, rev, relPath, line, endLine), Host: kind, Note: note}, nil
}
