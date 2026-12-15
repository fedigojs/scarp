package workspace

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"scarp/internal/cpupool"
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

// SearchInWorkspace runs a fast concurrent text/regex search across workspaceRoot. ctx is the
// call's context: when the frontend cancels the call (the user typed a newer query), the walk
// and the workers stop and nothing is returned, with no error: Wails reports a cancelled call
// that still fails as an unhandled rejection, and nobody waits for this answer anymore.
func (s *Service) SearchInWorkspace(
	ctx context.Context,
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
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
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

	workers := cpupool.Size

	var mu sync.Mutex
	var results []SearchFileResult
	totalMatches := 0
	truncated := false

	searchFile := func(filePath string) {
		fi, err := os.Stat(filePath)
		if err != nil || fi.Size() > 2*1024*1024 {
			return
		}
		raw, err := os.ReadFile(filePath)
		if err != nil || isBinaryData(raw) {
			return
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
			return
		}

		rel := relPathFrom(root, filePath)
		mu.Lock()
		defer mu.Unlock()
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
			return
		}
		results = append(results, SearchFileResult{
			Path:    filePath,
			RelPath: rel,
			Name:    filepath.Base(filePath),
			Matches: matches,
		})
		totalMatches += len(matches)
	}

	jobs := make(chan string, 128)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for filePath := range jobs {
				mu.Lock()
				done := truncated
				mu.Unlock()
				if done || ctx.Err() != nil {
					continue
				}
				// The slot is shared app-wide with other searches and symbol indexing.
				_ = cpupool.Do(ctx, func() { searchFile(filePath) })
			}
		}()
	}

feed:
	for _, p := range candidatePaths {
		select {
		case jobs <- p:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); errors.Is(err, context.Canceled) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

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
