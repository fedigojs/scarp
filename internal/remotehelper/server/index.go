package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"scarp/internal/remotehelper/protocol"
)

const (
	maxIndexedFileBytes = 1 << 20 // 1 MiB per text file for trigram indexing
	maxSearchLineLen    = 260
)

var ignoredDirs = map[string]bool{
	".git":          true,
	"node_modules":  true,
	"__pycache__":   true,
	".venv":         true,
	"venv":          true,
	"vendor":        true,
	"dist":          true,
	"build":         true,
	"target":        true,
	".next":         true,
	".svelte-kit":   true,
	".scarp-server": true,
}

type indexedFile struct {
	RelPath string `json:"r"`
	Name    string `json:"n"`
	Lower   string `json:"-"`
	Size    int64  `json:"s"`
	ModUnix int64  `json:"m"`
	HasTri  bool   `json:"-"`
}

type workspaceIndex struct {
	mu             sync.RWMutex
	id             string
	root           string
	trusted        bool
	files          []indexedFile
	byRel          map[string]int
	trigrams       map[uint32][]int // 3-byte lowercase trigram -> sorted unique file indices
	trigramFiles   int
	trigramDropped bool
	indexing       atomic.Bool
	ignorePatterns []string
	cancelWalk     context.CancelFunc
	watcher        *workspaceWatcher
}

func newWorkspaceIndex(id, root string, trusted bool) *workspaceIndex {
	return &workspaceIndex{
		id:       id,
		root:     root,
		trusted:  trusted,
		byRel:    make(map[string]int),
		trigrams: make(map[uint32][]int),
	}
}

func (w *workspaceIndex) loadGitignore() {
	data, err := os.ReadFile(filepath.Join(w.root, ".gitignore"))
	if err != nil {
		return
	}
	var pats []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		pats = append(pats, strings.TrimPrefix(line, "/"))
	}
	w.mu.Lock()
	w.ignorePatterns = pats
	w.mu.Unlock()
}

func (w *workspaceIndex) isIgnoredRel(rel string, isDir bool) bool {
	base := path.Base(rel)
	if isDir && ignoredDirs[base] {
		return true
	}
	if strings.HasPrefix(base, ".") && strings.Contains(base, ".scarp-") && strings.HasSuffix(base, ".tmp") {
		return true
	}
	w.mu.RLock()
	pats := w.ignorePatterns
	w.mu.RUnlock()
	for _, pat := range pats {
		dirOnly := strings.HasSuffix(pat, "/")
		p := strings.TrimSuffix(pat, "/")
		if dirOnly && !isDir {
			continue
		}
		if !strings.Contains(p, "/") {
			if ok, _ := path.Match(p, base); ok {
				return true
			}
		} else {
			if ok, _ := path.Match(p, rel); ok {
				return true
			}
			if isDir && strings.HasPrefix(rel, p+"/") {
				return true
			}
		}
	}
	return false
}

// build walks the workspace root, populates the file list and builds the trigram index
// with bounded parallelism and memory guardrails.
func (w *workspaceIndex) build(ctx context.Context, maxMemoryMB int, cacheDir string) {
	w.indexing.Store(true)
	defer w.indexing.Store(false)

	w.loadGitignore()

	// Fast path: load cached file list so Go to File answers immediately while re-walking.
	if cacheDir != "" {
		w.loadCache(cacheDir)
	}

	var walked []indexedFile
	_ = filepath.WalkDir(w.root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil
		}
		if p == w.root {
			return nil
		}
		rel, rerr := filepath.Rel(w.root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if w.isIgnoredRel(rel, true) {
				return filepath.SkipDir
			}
			return nil
		}
		// Never follow symlinks escaping the root during indexing.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if w.isIgnoredRel(rel, false) {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil || !info.Mode().IsRegular() {
			return nil
		}
		walked = append(walked, indexedFile{
			RelPath: rel,
			Name:    path.Base(rel),
			Lower:   strings.ToLower(rel),
			Size:    info.Size(),
			ModUnix: info.ModTime().Unix(),
		})
		return nil
	})
	if ctx.Err() != nil {
		return
	}

	byRel := make(map[string]int, len(walked))
	for i := range walked {
		byRel[walked[i].RelPath] = i
	}

	w.mu.Lock()
	w.files = walked
	w.byRel = byRel
	w.trigrams = make(map[uint32][]int)
	w.trigramFiles = 0
	w.trigramDropped = false
	w.mu.Unlock()

	// Save file list cache asynchronously.
	if cacheDir != "" {
		w.saveCache(cacheDir, walked)
	}

	// Build trigram inverted index with bounded parallelism (half the cores, max 4).
	workers := runtime.NumCPU() / 2
	if workers < 1 {
		workers = 1
	}
	if workers > 4 {
		workers = 4
	}
	if maxMemoryMB <= 0 {
		maxMemoryMB = 256
	}
	memLimitBytes := uint64(maxMemoryMB) * 1024 * 1024

	type triItem struct {
		fileIdx int
		tris    []uint32
	}
	jobs := make(chan int, workers*4)
	results := make(chan triItem, workers*4)

	var wg sync.WaitGroup
	var dropped atomic.Bool

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil || dropped.Load() {
					return
				}
				f := walked[idx]
				if f.Size <= 0 || f.Size > maxIndexedFileBytes {
					continue
				}
				raw, rerr := os.ReadFile(filepath.Join(w.root, filepath.FromSlash(f.RelPath)))
				if rerr != nil || bytes.IndexByte(raw, 0) != -1 {
					continue
				}
				tris := extractUniqueTrigrams(raw)
				if len(tris) == 0 {
					continue
				}
				select {
				case results <- triItem{fileIdx: idx, tris: tris}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for i := range walked {
			if ctx.Err() != nil || dropped.Load() {
				return
			}
			select {
			case jobs <- i:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	localTris := make(map[uint32][]int, 4096)
	triCount := 0
	checkEvery := 0
	for item := range results {
		if ctx.Err() != nil {
			return
		}
		checkEvery++
		if checkEvery%128 == 0 {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			if ms.HeapAlloc > memLimitBytes {
				dropped.Store(true)
				localTris = nil
				break
			}
		}
		walked[item.fileIdx].HasTri = true
		triCount++
		for _, tg := range item.tris {
			localTris[tg] = append(localTris[tg], item.fileIdx)
		}
	}

	if ctx.Err() != nil {
		return
	}

	if dropped.Load() {
		w.mu.Lock()
		w.trigrams = nil
		w.trigramFiles = 0
		w.trigramDropped = true
		w.mu.Unlock()
		return
	}

	for tg, list := range localTris {
		sort.Ints(list)
		localTris[tg] = list
	}

	w.mu.Lock()
	// Only install if file list hasn't been replaced by a newer reindex.
	if len(w.files) == len(walked) {
		for i := range walked {
			w.files[i].HasTri = walked[i].HasTri
		}
		w.trigrams = localTris
		w.trigramFiles = triCount
		w.trigramDropped = false
	}
	w.mu.Unlock()
}

// upsertFile updates or inserts a single file in the workspace index after a write/create/watch event.
func (w *workspaceIndex) upsertFile(absPath string) {
	rel, err := filepath.Rel(w.root, absPath)
	if err != nil {
		return
	}
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "..") || w.isIgnoredRel(rel, false) {
		return
	}
	info, err := os.Lstat(absPath)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	var tris []uint32
	hasTri := false
	if info.Size() > 0 && info.Size() <= maxIndexedFileBytes {
		if raw, rerr := os.ReadFile(absPath); rerr == nil && bytes.IndexByte(raw, 0) == -1 {
			tris = extractUniqueTrigrams(raw)
			hasTri = len(tris) > 0
		}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	idx, exists := w.byRel[rel]
	entry := indexedFile{
		RelPath: rel,
		Name:    path.Base(rel),
		Lower:   strings.ToLower(rel),
		Size:    info.Size(),
		ModUnix: info.ModTime().Unix(),
		HasTri:  hasTri && !w.trigramDropped && w.trigrams != nil,
	}
	if exists {
		w.files[idx] = entry
	} else {
		idx = len(w.files)
		w.files = append(w.files, entry)
		w.byRel[rel] = idx
	}
	if entry.HasTri {
		for _, tg := range tris {
			list := w.trigrams[tg]
			pos := sort.SearchInts(list, idx)
			if pos == len(list) || list[pos] != idx {
				list = append(list, 0)
				copy(list[pos+1:], list[pos:])
				list[pos] = idx
				w.trigrams[tg] = list
			}
		}
		if !exists {
			w.trigramFiles++
		}
	}
}

func (w *workspaceIndex) removeFile(absPath string) {
	rel, err := filepath.Rel(w.root, absPath)
	if err != nil {
		return
	}
	rel = filepath.ToSlash(rel)
	w.mu.Lock()
	defer w.mu.Unlock()
	if idx, ok := w.byRel[rel]; ok {
		w.files[idx].RelPath = ""
		w.files[idx].Name = ""
		w.files[idx].Lower = ""
		w.files[idx].HasTri = false
		delete(w.byRel, rel)
	}
}

// queryFiles performs fast fuzzy matching on the in-memory file list.
func (w *workspaceIndex) queryFiles(query string, limit int) protocol.IndexFilesResult {
	if limit <= 0 || limit > 8000 {
		limit = 200
	}
	q := strings.ToLower(strings.TrimSpace(query))

	w.mu.RLock()
	files := make([]indexedFile, 0, len(w.files))
	for _, f := range w.files {
		if f.RelPath != "" {
			files = append(files, f)
		}
	}
	w.mu.RUnlock()

	total := len(files)
	if q == "" {
		if len(files) > limit {
			files = files[:limit]
		}
		out := make([]protocol.IndexedFileEntry, len(files))
		for i, f := range files {
			out[i] = protocol.IndexedFileEntry{
				Name:    f.Name,
				Path:    filepath.Join(w.root, filepath.FromSlash(f.RelPath)),
				RelPath: f.RelPath,
			}
		}
		return protocol.IndexFilesResult{
			Files:      out,
			TotalFiles: total,
			Indexing:   w.indexing.Load(),
		}
	}

	type scored struct {
		entry protocol.IndexedFileEntry
		score int
	}
	matches := make([]scored, 0, 64)
	for _, f := range files {
		sc, ok := fuzzyScore(q, f.Lower, strings.ToLower(f.Name))
		if !ok {
			continue
		}
		matches = append(matches, scored{
			entry: protocol.IndexedFileEntry{
				Name:    f.Name,
				Path:    filepath.Join(w.root, filepath.FromSlash(f.RelPath)),
				RelPath: f.RelPath,
				Score:   sc,
			},
			score: sc,
		})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return len(matches[i].entry.RelPath) < len(matches[j].entry.RelPath)
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]protocol.IndexedFileEntry, len(matches))
	for i := range matches {
		out[i] = matches[i].entry
	}
	return protocol.IndexFilesResult{
		Files:      out,
		TotalFiles: total,
		Indexing:   w.indexing.Load(),
	}
}

func fuzzyScore(query, lowerRel, lowerName string) (int, bool) {
	if lowerName == query {
		return 10000, true
	}
	if strings.HasPrefix(lowerName, query) {
		return 5000 - len(lowerName), true
	}
	if idx := strings.Index(lowerName, query); idx >= 0 {
		return 3000 - idx*10 - len(lowerName), true
	}
	if idx := strings.Index(lowerRel, query); idx >= 0 {
		return 2000 - idx*2 - len(lowerRel), true
	}
	// Subsequence fuzzy match across relative path.
	qi := 0
	score := 0
	consecutive := 0
	for i := 0; i < len(lowerRel) && qi < len(query); i++ {
		if lowerRel[i] == query[qi] {
			score += 10 + consecutive*8
			if i == 0 || lowerRel[i-1] == '/' || lowerRel[i-1] == '_' || lowerRel[i-1] == '-' || lowerRel[i-1] == '.' {
				score += 15
			}
			consecutive++
			qi++
		} else {
			consecutive = 0
		}
	}
	if qi != len(query) {
		return 0, false
	}
	return score - len(lowerRel), true
}

// searchText executes a literal or regex search using the trigram index when applicable,
// falling back to direct scan for unindexed files or short/regex queries.
func (w *workspaceIndex) searchText(ctx context.Context, p protocol.SearchTextParams) (*protocol.SearchTextResult, error) {
	query := p.Query
	if strings.TrimSpace(query) == "" {
		return &protocol.SearchTextResult{Files: []protocol.SearchFileResult{}}, nil
	}
	maxResults := p.MaxResults
	if maxResults <= 0 || maxResults > 1000 {
		maxResults = 300
	}

	var re *regexp.Regexp
	if p.Regex {
		pat := query
		if !p.CaseSensitive {
			pat = "(?i)" + pat
		}
		var err error
		re, err = regexp.Compile(pat)
		if err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "invalid regex: "+err.Error())
		}
	}

	includeGlob := strings.TrimSpace(p.Include)
	excludeGlob := strings.TrimSpace(p.Exclude)

	// Narrow candidate files via trigram index for literal queries >= 3 bytes.
	var candidates []indexedFile
	usedTrigrams := false

	w.mu.RLock()
	if !p.Regex && len(query) >= 3 && !w.trigramDropped && len(w.trigrams) > 0 {
		qTris := extractUniqueTrigrams([]byte(query))
		if len(qTris) > 0 {
			usedTrigrams = true
			matchedSet := intersectTrigrams(w.trigrams, qTris)
			seen := make(map[int]bool, len(matchedSet))
			for _, idx := range matchedSet {
				if idx >= 0 && idx < len(w.files) && w.files[idx].RelPath != "" {
					candidates = append(candidates, w.files[idx])
					seen[idx] = true
				}
			}
			// Also include any files not yet indexed in the trigram map so results are never missed.
			for i, f := range w.files {
				if f.RelPath != "" && !f.HasTri && !seen[i] {
					candidates = append(candidates, f)
				}
			}
		}
	}
	if !usedTrigrams {
		candidates = make([]indexedFile, 0, len(w.files))
		for _, f := range w.files {
			if f.RelPath != "" {
				candidates = append(candidates, f)
			}
		}
	}
	w.mu.RUnlock()

	qCompare := query
	if !p.CaseSensitive {
		qCompare = strings.ToLower(query)
	}

	resp := &protocol.SearchTextResult{
		Files:        make([]protocol.SearchFileResult, 0, 16),
		UsedTrigrams: usedTrigrams,
	}

	for _, f := range candidates {
		if ctx.Err() != nil {
			return nil, protocol.NewRPCError(protocol.CodeCancelled, protocol.ErrCancelled, "search cancelled")
		}
		if includeGlob != "" && !matchGlob(includeGlob, f.RelPath, f.Name) {
			continue
		}
		if excludeGlob != "" && matchGlob(excludeGlob, f.RelPath, f.Name) {
			continue
		}
		if f.Size > maxIndexedFileBytes*2 {
			continue
		}
		absPath := filepath.Join(w.root, filepath.FromSlash(f.RelPath))
		raw, err := os.ReadFile(absPath)
		if err != nil || bytes.IndexByte(raw, 0) != -1 {
			continue
		}

		// Fast whole-file skip before splitting into lines.
		if !p.Regex {
			if p.CaseSensitive {
				if !bytes.Contains(raw, []byte(query)) {
					continue
				}
			} else if !bytes.Contains(bytes.ToLower(raw), []byte(qCompare)) {
				continue
			}
		}

		var fileMatches []protocol.SearchMatch
		sc := bufio.NewScanner(bytes.NewReader(raw))
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		lineNum := 0
		for sc.Scan() {
			lineNum++
			line := sc.Text()
			var mStart, mEnd int
			found := false
			if p.Regex {
				if loc := re.FindStringIndex(line); loc != nil {
					mStart, mEnd, found = loc[0], loc[1], true
				}
			} else {
				hay := line
				if !p.CaseSensitive {
					hay = strings.ToLower(line)
				}
				if idx := strings.Index(hay, qCompare); idx >= 0 {
					mStart, mEnd, found = idx, idx+len(qCompare), true
				}
			}
			if !found {
				continue
			}

			display := line
			if len(display) > maxSearchLineLen {
				display = display[:maxSearchLineLen]
				if mStart > len(display) {
					mStart, mEnd = 0, 0
				} else if mEnd > len(display) {
					mEnd = len(display)
				}
			}
			fileMatches = append(fileMatches, protocol.SearchMatch{
				Line:       lineNum,
				Col:        mStart + 1,
				LineText:   display,
				MatchStart: mStart,
				MatchEnd:   mEnd,
			})
			resp.TotalMatches++
			if resp.TotalMatches >= maxResults {
				resp.Truncated = true
				break
			}
		}

		if len(fileMatches) > 0 {
			resp.Files = append(resp.Files, protocol.SearchFileResult{
				Path:    absPath,
				RelPath: f.RelPath,
				Name:    f.Name,
				Matches: fileMatches,
			})
		}
		if resp.Truncated {
			break
		}
	}

	return resp, nil
}

func matchGlob(pattern, rel, name string) bool {
	if ok, _ := path.Match(pattern, name); ok {
		return true
	}
	if ok, _ := path.Match(pattern, rel); ok {
		return true
	}
	trimmed := strings.TrimPrefix(pattern, "**/")
	if trimmed != pattern {
		if ok, _ := path.Match(trimmed, name); ok {
			return true
		}
		if ok, _ := path.Match(trimmed, rel); ok {
			return true
		}
	}
	return false
}

func extractUniqueTrigrams(b []byte) []uint32 {
	if len(b) < 3 {
		return nil
	}
	seen := make(map[uint32]struct{}, 64)
	out := make([]uint32, 0, 64)
	for i := 0; i <= len(b)-3; i++ {
		c0, c1, c2 := asciiLower(b[i]), asciiLower(b[i+1]), asciiLower(b[i+2])
		tg := uint32(c0)<<16 | uint32(c1)<<8 | uint32(c2)
		if _, ok := seen[tg]; !ok {
			seen[tg] = struct{}{}
			out = append(out, tg)
		}
	}
	return out
}

func asciiLower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func intersectTrigrams(index map[uint32][]int, qTris []uint32) []int {
	lists := make([][]int, 0, len(qTris))
	for _, tg := range qTris {
		l := index[tg]
		if len(l) == 0 {
			return nil
		}
		lists = append(lists, l)
	}
	sort.Slice(lists, func(i, j int) bool { return len(lists[i]) < len(lists[j]) })
	cur := lists[0]
	for _, next := range lists[1:] {
		cur = intersectSortedInts(cur, next)
		if len(cur) == 0 {
			return nil
		}
	}
	return cur
}

func intersectSortedInts(a, b []int) []int {
	out := make([]int, 0, min(len(a), len(b)))
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			out = append(out, a[i])
			i++
			j++
		case a[i] < b[j]:
			i++
		default:
			j++
		}
	}
	return out
}

// Disk cache persistence (~/.scarp-server/cache/<hash>/files.json) with size cap eviction.
func (w *workspaceIndex) cacheFilePath(cacheDir string) string {
	sum := sha256.Sum256([]byte(w.root))
	return filepath.Join(cacheDir, hex.EncodeToString(sum[:8]), "files.json")
}

func (w *workspaceIndex) loadCache(cacheDir string) {
	raw, err := os.ReadFile(w.cacheFilePath(cacheDir))
	if err != nil {
		return
	}
	var cached []indexedFile
	if err := json.Unmarshal(raw, &cached); err != nil || len(cached) == 0 {
		return
	}
	byRel := make(map[string]int, len(cached))
	for i := range cached {
		cached[i].Lower = strings.ToLower(cached[i].RelPath)
		byRel[cached[i].RelPath] = i
	}
	w.mu.Lock()
	if len(w.files) == 0 {
		w.files = cached
		w.byRel = byRel
	}
	w.mu.Unlock()
}

func (w *workspaceIndex) saveCache(cacheDir string, files []indexedFile) {
	p := w.cacheFilePath(cacheDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	raw, err := json.Marshal(files)
	if err != nil {
		return
	}
	_, _ = writeAtomicSameDir(p, raw, 0o600)
	pruneCacheDir(cacheDir, 200<<20)
}

func pruneCacheDir(cacheDir string, maxBytes int64) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	type item struct {
		path string
		size int64
		mod  time.Time
	}
	var items []item
	var total int64
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(cacheDir, e.Name())
		fp := filepath.Join(p, "files.json")
		if info, serr := os.Stat(fp); serr == nil {
			items = append(items, item{path: p, size: info.Size(), mod: info.ModTime()})
			total += info.Size()
		}
	}
	if total <= maxBytes {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.Before(items[j].mod) })
	for _, it := range items {
		if total <= maxBytes {
			break
		}
		_ = os.RemoveAll(it.path)
		total -= it.size
	}
}
