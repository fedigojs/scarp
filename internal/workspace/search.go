package workspace

import (
	"bufio"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// SearchMatch represents a single matching line inside a file.
type SearchMatch struct {
	Line       int    `json:"line"`
	Col        int    `json:"col"`
	LineText   string `json:"lineText"`
	MatchStart int    `json:"matchStart"`
	MatchEnd   int    `json:"matchEnd"`
}

// SearchFileResult groups all matches for one file.
type SearchFileResult struct {
	Path    string        `json:"path"`
	RelPath string        `json:"relPath"`
	Name    string        `json:"name"`
	Matches []SearchMatch `json:"matches"`
}

// SearchResponse summarizes a project-wide search.
type SearchResponse struct {
	Files        []SearchFileResult `json:"files"`
	TotalMatches int                `json:"totalMatches"`
	Truncated    bool               `json:"truncated"`
}

// ReplaceResult reports how many files and occurrences were replaced.
type ReplaceResult struct {
	FilesChanged int `json:"filesChanged"`
	Replacements int `json:"replacements"`
}

// SearchInWorkspace runs a fast concurrent text/regex search across workspaceRoot.
func (s *Service) SearchInWorkspace(
	workspaceRoot string,
	query string,
	isRegex bool,
	caseSensitive bool,
	includeGlob string,
	maxResults int,
) (*SearchResponse, error) {
	if strings.TrimSpace(query) == "" {
		return &SearchResponse{Files: []SearchFileResult{}}, nil
	}
	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return nil, err
	}
	if maxResults <= 0 {
		maxResults = 1500
	}

	re, err := buildSearchRegexp(query, isRegex, caseSensitive)
	if err != nil {
		return nil, err
	}

	glob := strings.TrimSpace(includeGlob)
	var candidatePaths []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if ignoredQuickOpenDirs[name] || name == ".task" {
				return filepath.SkipDir
			}
			return nil
		}
		if name == ".DS_Store" {
			return nil
		}
		if glob != "" {
			rel, _ := filepath.Rel(root, p)
			relSlash := filepath.ToSlash(rel)
			okName, _ := filepath.Match(glob, name)
			okRel, _ := filepath.Match(glob, relSlash)
			if !okName && !okRel {
				return nil
			}
		}
		candidatePaths = append(candidatePaths, p)
		return nil
	})

	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}

	jobs := make(chan string, 128)
	var mu sync.Mutex
	var results []SearchFileResult
	totalMatches := 0
	truncated := false

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for filePath := range jobs {
				mu.Lock()
				done := truncated
				mu.Unlock()
				if done {
					continue
				}

				fi, err := os.Stat(filePath)
				if err != nil || fi.Size() > 2*1024*1024 {
					continue
				}
				raw, err := os.ReadFile(filePath)
				if err != nil || isBinaryData(raw) {
					continue
				}

				var matches []SearchMatch
				scanner := bufio.NewScanner(bytes.NewReader(raw))
				scanner.Buffer(make([]byte, 64*1024), 1024*1024)
				lineNo := 0
				for scanner.Scan() {
					lineNo++
					line := scanner.Text()
					loc := re.FindStringIndex(line)
					if loc == nil {
						continue
					}
					display := line
					start, end := loc[0], loc[1]
					if len(display) > 260 {
						display = display[:260]
						if start > 260 {
							start = 260
						}
						if end > 260 {
							end = 260
						}
					}
					matches = append(matches, SearchMatch{
						Line:       lineNo,
						Col:        loc[0] + 1,
						LineText:   display,
						MatchStart: start,
						MatchEnd:   end,
					})
					if len(matches) >= 200 {
						break
					}
				}

				if len(matches) == 0 {
					continue
				}

				rel := relPathFrom(root, filePath)
				mu.Lock()
				if totalMatches+len(matches) > maxResults {
					rem := maxResults - totalMatches
					if rem > 0 {
						matches = matches[:rem]
						results = append(results, SearchFileResult{
							Path:    filePath,
							RelPath: rel,
							Name:    filepath.Base(filePath),
							Matches: matches,
						})
						totalMatches += len(matches)
					}
					truncated = true
				} else {
					results = append(results, SearchFileResult{
						Path:    filePath,
						RelPath: rel,
						Name:    filepath.Base(filePath),
						Matches: matches,
					})
					totalMatches += len(matches)
				}
				mu.Unlock()
			}
		}()
	}

	for _, p := range candidatePaths {
		jobs <- p
	}
	close(jobs)
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		return results[i].RelPath < results[j].RelPath
	})

	return &SearchResponse{
		Files:        results,
		TotalMatches: totalMatches,
		Truncated:    truncated,
	}, nil
}

// ReplaceInWorkspace replaces all matches of query with replacement across targetRelPaths.
func (s *Service) ReplaceInWorkspace(
	workspaceRoot string,
	query string,
	replacement string,
	isRegex bool,
	caseSensitive bool,
	targetRelPaths []string,
) (*ReplaceResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("search query is empty")
	}
	root, err := s.resolveWorkspaceRoot(workspaceRoot)
	if err != nil {
		return nil, err
	}
	re, err := buildSearchRegexp(query, isRegex, caseSensitive)
	if err != nil {
		return nil, err
	}

	res := &ReplaceResult{}
	for _, rel := range targetRelPaths {
		resolved, err := resolveInsideRoot(root, rel)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(resolved)
		if err != nil || isBinaryData(raw) {
			continue
		}
		orig := string(raw)
		count := len(re.FindAllStringIndex(orig, -1))
		if count == 0 {
			continue
		}
		var updated string
		if isRegex {
			updated = re.ReplaceAllString(orig, replacement)
		} else {
			updated = re.ReplaceAllLiteralString(orig, replacement)
		}
		if updated == orig {
			continue
		}
		if _, err := s.WriteFile(root, resolved, updated); err != nil {
			return res, err
		}
		res.FilesChanged++
		res.Replacements += count
	}

	return res, nil
}

func buildSearchRegexp(query string, isRegex bool, caseSensitive bool) (*regexp.Regexp, error) {
	pattern := query
	if !isRegex {
		pattern = regexp.QuoteMeta(query)
	}
	if !caseSensitive {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}
