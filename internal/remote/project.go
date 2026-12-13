package remote

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"scarp/internal/remotehelper/protocol"
	"scarp/internal/workspace"
)

// RemoteProjectInfo describes a resolved directory on an SSH host opened as a full Scarp project tab.
type RemoteProjectInfo struct {
	Host      string `json:"host"`
	Root      string `json:"root"` // resolved absolute POSIX path on remote host
	Name      string `json:"name"`
	IsGitRepo bool   `json:"isGitRepo"`
}

// ResolveRemoteProject resolves remotePath (supporting ~), checks that it is a directory, and detects Git.
func (s *Service) ResolveRemoteProject(alias string, remotePath string) (*RemoteProjectInfo, error) {
	target := strings.TrimSpace(remotePath)
	if target == "" {
		target = "~"
	}
	var body string
	if target == "~" || strings.HasPrefix(target, "~/") {
		sub := strings.TrimPrefix(strings.TrimPrefix(target, "~"), "/")
		body = fmt.Sprintf(`D="$HOME"
if [ -n %s ]; then D="$HOME/%s"; fi
cd -- "$D" 2>/dev/null || { echo "ERR:cannot open directory" >&2; exit 1; }
printf '%%s\n' "$PWD"
if command -v git >/dev/null 2>&1 && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then echo 1; else echo 0; fi`,
			shellQuote(sub), strings.ReplaceAll(sub, `"`, `\"`))
	} else {
		body = fmt.Sprintf(`cd -- %s 2>/dev/null || { echo "ERR:cannot open directory" >&2; exit 1; }
printf '%%s\n' "$PWD"
if command -v git >/dev/null 2>&1 && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then echo 1; else echo 0; fi`,
			shellQuote(target))
	}

	script := "sh -c " + shellQuote(body)
	out, _, err := s.runSSH(context.Background(), alias, nil, script, 15*time.Second)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	resolved := target
	isGit := false
	if len(lines) >= 1 && strings.TrimSpace(lines[0]) != "" {
		resolved = strings.TrimSpace(lines[0])
	}
	if len(lines) >= 2 && strings.TrimSpace(lines[1]) == "1" {
		isGit = true
	}
	name := path.Base(resolved)
	if name == "" || name == "/" || name == "." {
		name = alias
	}
	return &RemoteProjectInfo{
		Host:      alias,
		Root:      resolved,
		Name:      name,
		IsGitRepo: isGit,
	}, nil
}

// QuickOpenRemoteFiles lists up to limit project files under remoteRoot on alias for Cmd+P / Double Shift.
// Entry paths are returned in canonical "ssh://<alias><absPath>" form so ide.openFile opens them seamlessly.
func (s *Service) QuickOpenRemoteFiles(alias string, remoteRoot string, limit int) ([]workspace.QuickOpenEntry, error) {
	return s.QuickOpenRemoteFilesQuery(alias, remoteRoot, "", limit)
}

// QuickOpenRemoteFilesQuery performs fast server-side fuzzy Go to File via scarp-server when running,
// falling back seamlessly to plain SSH listing when the helper is absent.
func (s *Service) QuickOpenRemoteFilesQuery(alias string, remoteRoot string, query string, limit int) ([]workspace.QuickOpenEntry, error) {
	if limit <= 0 || limit > 8000 {
		limit = 3000
	}
	if cli, wsID := s.helperForWorkspace(alias, remoteRoot); cli != nil && wsID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		res, err := cli.IndexFiles(ctx, wsID, query, limit)
		cancel()
		if err == nil && res != nil {
			entries := make([]workspace.QuickOpenEntry, 0, len(res.Files))
			for _, f := range res.Files {
				entries = append(entries, workspace.QuickOpenEntry{
					Name:    f.Name,
					Path:    fmt.Sprintf("ssh://%s%s", alias, f.Path),
					RelPath: f.RelPath,
				})
			}
			return entries, nil
		}
	}
	script := fmt.Sprintf(`
cd -- %s 2>/dev/null || exit 1
if command -v rg >/dev/null 2>&1; then
  rg --files --hidden --glob '!.git' --glob '!node_modules' --glob '!__pycache__' --glob '!.venv' --glob '!venv' --glob '!vendor' --glob '!dist' --glob '!build' --glob '!target' 2>/dev/null | head -n %d
else
  find . \( -name .git -o -name node_modules -o -name __pycache__ -o -name .venv -o -name venv -o -name vendor -o -name dist -o -name build -o -name target -o -name .next -o -name .svelte-kit \) -prune -o -type f -print 2>/dev/null | sed 's|^\./||' | head -n %d
fi
`, shellQuote(remoteRoot), limit, limit)

	out, _, err := s.runSSH(context.Background(), alias, nil, script, 20*time.Second)
	if err != nil {
		return nil, err
	}
	return parseQuickOpenRemote(alias, remoteRoot, out), nil
}

func parseQuickOpenRemote(alias, remoteRoot, out string) []workspace.QuickOpenEntry {
	baseRoot := strings.TrimRight(remoteRoot, "/")
	entries := make([]workspace.QuickOpenEntry, 0, 128)
	for _, line := range strings.Split(out, "\n") {
		rel := strings.TrimSpace(line)
		rel = strings.TrimPrefix(rel, "./")
		if rel == "" {
			continue
		}
		abs := baseRoot + "/" + rel
		entries = append(entries, workspace.QuickOpenEntry{
			Name:    path.Base(rel),
			Path:    fmt.Sprintf("ssh://%s%s", alias, abs),
			RelPath: rel,
		})
	}
	return entries
}

// SearchRemoteInProject runs ripgrep (or POSIX grep fallback) across remoteRoot on alias.
func (s *Service) SearchRemoteInProject(
	alias string,
	remoteRoot string,
	query string,
	isRegex bool,
	caseSensitive bool,
	includeGlob string,
	maxResults int,
) (*workspace.SearchResponse, error) {
	if strings.TrimSpace(query) == "" {
		return &workspace.SearchResponse{Files: []workspace.SearchFileResult{}}, nil
	}
	if maxResults <= 0 || maxResults > 1000 {
		maxResults = 300
	}

	if cli, wsID := s.helperForWorkspace(alias, remoteRoot); cli != nil && wsID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		res, err := cli.SearchText(ctx, protocol.SearchTextParams{
			WorkspaceID:   wsID,
			Query:         query,
			Regex:         isRegex,
			CaseSensitive: caseSensitive,
			Include:       includeGlob,
			MaxResults:    maxResults,
		})
		cancel()
		if err == nil && res != nil {
			out := &workspace.SearchResponse{
				Files:        make([]workspace.SearchFileResult, 0, len(res.Files)),
				TotalMatches: res.TotalMatches,
				Truncated:    res.Truncated,
			}
			for _, f := range res.Files {
				matches := make([]workspace.SearchMatch, 0, len(f.Matches))
				for _, m := range f.Matches {
					matches = append(matches, workspace.SearchMatch{
						Line:       m.Line,
						Col:        m.Col,
						LineText:   m.LineText,
						MatchStart: m.MatchStart,
						MatchEnd:   m.MatchEnd,
					})
				}
				out.Files = append(out.Files, workspace.SearchFileResult{
					Path:    fmt.Sprintf("ssh://%s%s", alias, f.Path),
					RelPath: f.RelPath,
					Name:    f.Name,
					Matches: matches,
				})
			}
			return out, nil
		}
	}

	var rgFlags []string
	rgFlags = append(rgFlags, "--no-heading", "--with-filename", "--line-number", "--column", "--color=never",
		"--glob", "!.git", "--glob", "!node_modules", "--glob", "!__pycache__", "--glob", "!.venv", "--glob", "!vendor", "--glob", "!dist", "--glob", "!build", "--glob", "!target")
	if !isRegex {
		rgFlags = append(rgFlags, "-F")
	}
	if !caseSensitive {
		rgFlags = append(rgFlags, "-i")
	}
	if g := strings.TrimSpace(includeGlob); g != "" {
		rgFlags = append(rgFlags, "--glob", g)
	}
	quotedRg := make([]string, len(rgFlags))
	for i, f := range rgFlags {
		quotedRg[i] = shellQuote(f)
	}

	var grepFlags []string
	grepFlags = append(grepFlags, "-rnI",
		"--exclude-dir=.git", "--exclude-dir=node_modules", "--exclude-dir=__pycache__",
		"--exclude-dir=.venv", "--exclude-dir=vendor", "--exclude-dir=dist", "--exclude-dir=build", "--exclude-dir=target")
	if !isRegex {
		grepFlags = append(grepFlags, "-F")
	} else {
		grepFlags = append(grepFlags, "-E")
	}
	if !caseSensitive {
		grepFlags = append(grepFlags, "-i")
	}
	if g := strings.TrimSpace(includeGlob); g != "" {
		grepFlags = append(grepFlags, "--include="+g)
	}
	quotedGrep := make([]string, len(grepFlags))
	for i, f := range grepFlags {
		quotedGrep[i] = shellQuote(f)
	}

	script := fmt.Sprintf(`
cd -- %s 2>/dev/null || exit 1
if command -v rg >/dev/null 2>&1; then
  rg %s -- %s . 2>/dev/null | head -n %d || true
else
  grep %s -- %s . 2>/dev/null | head -n %d || true
fi
`, shellQuote(remoteRoot), strings.Join(quotedRg, " "), shellQuote(query), maxResults+1,
		strings.Join(quotedGrep, " "), shellQuote(query), maxResults+1)

	out, _, err := s.runSSH(context.Background(), alias, nil, script, 25*time.Second)
	if err != nil {
		return nil, err
	}
	return parseRemoteSearchOutput(alias, remoteRoot, query, caseSensitive, out, maxResults), nil
}

func parseRemoteSearchOutput(alias, remoteRoot, query string, caseSensitive bool, out string, maxResults int) *workspace.SearchResponse {
	baseRoot := strings.TrimRight(remoteRoot, "/")
	resp := &workspace.SearchResponse{
		Files: make([]workspace.SearchFileResult, 0, 16),
	}
	byFile := make(map[string]int)
	qCompare := query
	if !caseSensitive {
		qCompare = strings.ToLower(query)
	}

	for _, rawLine := range strings.Split(out, "\n") {
		if rawLine == "" {
			continue
		}
		if resp.TotalMatches >= maxResults {
			resp.Truncated = true
			break
		}
		// rg:   ./path/file.go:12:5:line text
		// grep: ./path/file.go:12:line text
		c1 := strings.IndexByte(rawLine, ':')
		if c1 <= 0 {
			continue
		}
		rel := strings.TrimPrefix(rawLine[:c1], "./")
		rest := rawLine[c1+1:]
		c2 := strings.IndexByte(rest, ':')
		if c2 <= 0 {
			continue
		}
		lineNum, err := strconv.Atoi(rest[:c2])
		if err != nil || lineNum <= 0 {
			continue
		}
		rest2 := rest[c2+1:]
		col := 1
		lineText := rest2
		if c3 := strings.IndexByte(rest2, ':'); c3 > 0 {
			if maybeCol, colErr := strconv.Atoi(rest2[:c3]); colErr == nil && maybeCol > 0 {
				col = maybeCol
				lineText = rest2[c3+1:]
			}
		}

		// Compute match highlight offsets
		mStart := col - 1
		mEnd := mStart + len(query)
		if mStart < 0 || mStart > len(lineText) {
			hay := lineText
			if !caseSensitive {
				hay = strings.ToLower(lineText)
			}
			if idx := strings.Index(hay, qCompare); idx >= 0 {
				mStart = idx
				mEnd = idx + len(query)
				col = idx + 1
			} else {
				mStart = 0
				mEnd = 0
			}
		}
		if mEnd > len(lineText) {
			mEnd = len(lineText)
		}

		if len(lineText) > 260 {
			lineText = lineText[:260]
			if mStart > len(lineText) {
				mStart = 0
				mEnd = 0
			} else if mEnd > len(lineText) {
				mEnd = len(lineText)
			}
		}

		fileIdx, ok := byFile[rel]
		if !ok {
			fileIdx = len(resp.Files)
			byFile[rel] = fileIdx
			abs := baseRoot + "/" + rel
			resp.Files = append(resp.Files, workspace.SearchFileResult{
				Path:    fmt.Sprintf("ssh://%s%s", alias, abs),
				RelPath: rel,
				Name:    path.Base(rel),
				Matches: make([]workspace.SearchMatch, 0, 4),
			})
		}
		resp.Files[fileIdx].Matches = append(resp.Files[fileIdx].Matches, workspace.SearchMatch{
			Line:       lineNum,
			Col:        col,
			LineText:   lineText,
			MatchStart: mStart,
			MatchEnd:   mEnd,
		})
		resp.TotalMatches++
	}
	return resp
}
