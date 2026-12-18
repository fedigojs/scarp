package lsp

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"scarp/internal/cpupool"
)

const EventIndexProgress = "lsp:index-progress"

// IndexProgressEvent streams real-time workspace indexing progress to the frontend.
type IndexProgressEvent struct {
	WorkspaceRoot string `json:"workspaceRoot"`
	Done          int    `json:"done"`
	Total         int    `json:"total"`
	Symbols       int    `json:"symbols"`
	Finished      bool   `json:"finished"`
}

// IndexedSymbol is an in-memory record of a function, method, class, or type in the workspace.
type IndexedSymbol struct {
	Name     string
	Lower    string
	Kind     string
	Detail   string
	FilePath string
	RelPath  string
	Family   string
	Line     int
	Col      int
	Preview  string
	IsTest   bool
}

// IndexStats summarizes a completed workspace indexing pass.
type IndexStats struct {
	Files      int   `json:"files"`
	Symbols    int   `json:"symbols"`
	DurationMs int64 `json:"durationMs"`
}

// workspaceIndex keeps each symbol once, in byFile; byName and allSyms point into it.
// byFile slices are replaced, never modified in place, so the pointers stay valid.
type workspaceIndex struct {
	mu        sync.RWMutex
	root      string
	ready     bool
	byName    map[string][]*IndexedSymbol
	byFile    map[string][]IndexedSymbol
	allSyms   []*IndexedSymbol
	flatDirty bool
	// lastUsed is the UnixNano time of the last lookup, search or rebuild.
	lastUsed atomic.Int64

	// buildMu guards building: the full build in progress, if any. A second caller (Cmd+Click
	// while the background index runs) waits for that build instead of starting another one.
	buildMu  sync.Mutex
	building *indexBuild

	// saveMu guards savePending: the cache files waiting to be written (see saveCache).
	saveMu      sync.Mutex
	savePending []indexCacheEntry
	saveWG      sync.WaitGroup
}

type indexBuild struct {
	done  chan struct{}
	stats IndexStats
}

// build runs buildFull, or waits for the one already running and returns its stats.
func (idx *workspaceIndex) build(emit func(IndexProgressEvent)) IndexStats {
	idx.buildMu.Lock()
	if b := idx.building; b != nil {
		idx.buildMu.Unlock()
		<-b.done
		return b.stats
	}
	b := &indexBuild{done: make(chan struct{})}
	idx.building = b
	idx.buildMu.Unlock()

	defer func() {
		idx.buildMu.Lock()
		idx.building = nil
		idx.buildMu.Unlock()
		close(b.done)
	}()
	b.stats = idx.buildFull(emit)
	return b.stats
}

func newWorkspaceIndex(root string) *workspaceIndex {
	return &workspaceIndex{
		root:   filepath.Clean(root),
		byName: make(map[string][]*IndexedSymbol),
		byFile: make(map[string][]IndexedSymbol),
	}
}

// maxIndexedTextLen caps the signature detail and preview kept for a symbol.
const maxIndexedTextLen = 160

// ownedText returns a copy of s cut to maxIndexedTextLen bytes on a UTF-8 boundary.
// Copying matters: s is a substring of the whole file, and keeping it would keep
// the entire file content alive for as long as the index exists.
func ownedText(s string) string {
	if len(s) > maxIndexedTextLen {
		cut := maxIndexedTextLen
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return strings.Clone(s)
}

func shouldSkipIndexDir(name string) bool {
	if skipNavDirs[name] {
		return true
	}
	lower := strings.ToLower(name)
	switch lower {
	case ".ruff_cache", ".tox", ".eggs", ".cache", "env", ".pyenv", "site-packages",
		"staticfiles", "media", "htmlcov", "coverage", "logs", ".coverage",
		".gradle", ".mvn", "bower_components", ".parcel-cache", ".turbo":
		return true
	}
	if strings.HasSuffix(lower, ".egg-info") {
		return true
	}
	return false
}

// maxIndexedFileSize skips generated bundles and data files that happen to have a code extension.
const maxIndexedFileSize = 512 * 1024

func indexSingleFile(workspaceRoot, filePath string) []IndexedSymbol {
	fam := fileFamilyFromExt(filePath)
	if fam == "" {
		return nil
	}
	lang := langFromFamilyAndExt(fam, filepath.Ext(filePath))
	if !outlineLanguage(lang) {
		return nil
	}
	data, ok := readIndexedFile(filePath)
	if !ok {
		return nil
	}
	rel := filePath
	if r, rErr := filepath.Rel(workspaceRoot, filePath); rErr == nil {
		rel = filepath.ToSlash(r)
	}
	return indexContent(workspaceRoot, filePath, rel, fam, data)
}

// indexContent finds the symbols of a file read into data.
func indexContent(workspaceRoot, filePath, rel, fam string, data []byte) []IndexedSymbol {
	lang := langFromFamilyAndExt(fam, filepath.Ext(filePath))
	// No copy of the file: every string kept below is cloned out of it (ownedText,
	// strings.Clone), so nothing points into data once this function returns.
	content := unsafe.String(unsafe.SliceData(data), len(data)) //nolint:gosec // G103: read-only view of data, nothing kept (see above)

	isTest := isTestPath(rel)
	var out []IndexedSymbol
	scanOutline(lang, content, func(sym DocumentSymbolEntry, line string) {
		name := strings.Clone(sym.Name)
		lower := strings.ToLower(name)
		if lower == name {
			lower = name
		}
		out = append(out, IndexedSymbol{
			Name: name,
			// Kind is one of a few literals, never a piece of the file.
			Kind:     sym.Kind,
			Lower:    lower,
			Detail:   ownedText(sym.Detail),
			FilePath: filePath,
			RelPath:  rel,
			Family:   fam,
			Line:     sym.Line,
			Col:      sym.Col,
			Preview:  ownedText(strings.TrimSpace(line)),
			IsTest:   isTest,
		})
	})
	if cap(out) > len(out) {
		// The index keeps this slice for as long as the project is open: drop append's slack.
		out = append(make([]IndexedSymbol, 0, len(out)), out...)
	}
	return out
}

func isTestPath(rel string) bool {
	return strings.HasSuffix(rel, "_test.go") ||
		strings.Contains(rel, "/tests/") ||
		strings.HasPrefix(filepath.Base(rel), "test_") ||
		strings.Contains(rel, ".test.") ||
		strings.Contains(rel, ".spec.")
}

// readIndexedFile reads a regular file of at most maxIndexedFileSize bytes. It stats the open
// file rather than the path, so a file costs one path lookup instead of two.
func readIndexedFile(filePath string) ([]byte, bool) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxIndexedFileSize {
		return nil, false
	}
	data := make([]byte, info.Size())
	n, err := io.ReadFull(f, data)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, false
	}
	return data[:n], true
}

// indexJob is one file to index: its path, and its directory entry from the walk.
type indexJob struct {
	path string
	d    fs.DirEntry
}

// indexFileResult is what a worker found for one file. cache is the entry to save for it,
// nil when the file is not to be cached (unreadable, a symlink, or a language with no outline).
type indexFileResult struct {
	path   string
	syms   []IndexedSymbol
	cache  *indexCacheEntry
	reused bool
}

// indexOneFile indexes a file, taking its symbols from the cache when the file's size and
// modification time match the cached ones.
func (idx *workspaceIndex) indexOneFile(j indexJob, cached map[string]*indexCacheEntry) indexFileResult {
	res := indexFileResult{path: j.path}
	fam := fileFamilyFromExt(j.path)
	if !outlineLanguage(langFromFamilyAndExt(fam, filepath.Ext(j.path))) {
		return res
	}
	if j.d.Type()&fs.ModeSymlink != 0 {
		res.syms = indexSingleFile(idx.root, j.path)
		return res
	}
	info, err := j.d.Info()
	if err != nil || !info.Mode().IsRegular() {
		return res
	}
	rel := j.path
	if r, rErr := filepath.Rel(idx.root, j.path); rErr == nil {
		rel = filepath.ToSlash(r)
	}
	size, mtime := info.Size(), info.ModTime().UnixNano()
	if e := cached[rel]; e != nil && e.Size == size && e.Mtime == mtime {
		res.syms = symbolsFromCache(idx.root, j.path, rel, fam, e)
		res.cache = e
		res.reused = true
		return res
	}
	// The stamp is taken before reading: a file changed in between is read again next time.
	if size > maxIndexedFileSize {
		res.cache = &indexCacheEntry{Rel: rel, Size: size, Mtime: mtime}
		return res
	}
	data, ok := readIndexedFile(j.path)
	if !ok {
		return res
	}
	res.syms = indexContent(idx.root, j.path, rel, fam, data)
	res.cache = &indexCacheEntry{Rel: rel, Size: size, Mtime: mtime, Syms: cacheSymsOf(res.syms)}
	return res
}

func (idx *workspaceIndex) buildFull(emit func(IndexProgressEvent)) IndexStats {
	start := time.Now()
	if emit != nil {
		emit(IndexProgressEvent{
			WorkspaceRoot: idx.root,
			Done:          0,
			Total:         0,
			Symbols:       0,
			Finished:      false,
		})
	}
	cached := loadIndexCache(idx.root)
	var files []indexJob
	_ = filepath.WalkDir(idx.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != idx.root && shouldSkipIndexDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if fileFamilyFromExt(p) == "" {
			return nil
		}
		files = append(files, indexJob{path: p, d: d})
		return nil
	})

	total := len(files)
	if emit != nil {
		emit(IndexProgressEvent{
			WorkspaceRoot: idx.root,
			Done:          0,
			Total:         total,
			Symbols:       0,
			Finished:      false,
		})
	}

	workers := cpupool.Size

	jobs := make(chan indexJob, 128)
	results := make(chan indexFileResult, 128)
	var doneCount atomic.Int64
	var symCount atomic.Int64

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				// The slot is shared app-wide, so several projects indexing at once don't
				// each take every core.
				var r indexFileResult
				_ = cpupool.Do(context.Background(), func() { r = idx.indexOneFile(j, cached) })
				doneCount.Add(1)
				symCount.Add(int64(len(r.syms)))
				results <- r
			}
		}()
	}

	// Stream throttled progress updates while workers run.
	stopProg := make(chan struct{})
	if emit != nil && total > 0 {
		go func() {
			ticker := time.NewTicker(55 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopProg:
					return
				case <-ticker.C:
					emit(IndexProgressEvent{
						WorkspaceRoot: idx.root,
						Done:          int(doneCount.Load()),
						Total:         total,
						Symbols:       int(symCount.Load()),
						Finished:      false,
					})
				}
			}
		}()
	}

	go func() {
		for _, j := range files {
			jobs <- j
		}
		close(jobs)
		wg.Wait()
		close(stopProg)
		close(results)
	}()

	byName := make(map[string][]*IndexedSymbol)
	byFile := make(map[string][]IndexedSymbol)
	var allSyms []*IndexedSymbol
	var toSave []indexCacheEntry
	reused := 0

	for r := range results {
		if r.cache != nil {
			toSave = append(toSave, *r.cache)
			if r.reused {
				reused++
			}
		}
		if len(r.syms) == 0 {
			continue
		}
		clean := filepath.Clean(r.path)
		byFile[clean] = r.syms
		for i := range r.syms {
			sym := &r.syms[i]
			byName[sym.Name] = append(byName[sym.Name], sym)
			allSyms = append(allSyms, sym)
		}
	}

	idx.mu.Lock()
	idx.byName = byName
	idx.byFile = byFile
	idx.allSyms = allSyms
	idx.flatDirty = false
	idx.ready = true
	idx.mu.Unlock()

	// Save only when something changed: the files read now, or files gone since.
	if reused != len(toSave) || len(cached) != reused {
		idx.saveCache(toSave)
	}

	if emit != nil {
		emit(IndexProgressEvent{
			WorkspaceRoot: idx.root,
			Done:          total,
			Total:         total,
			Symbols:       len(allSyms),
			Finished:      true,
		})
	}

	return IndexStats{
		Files:      total,
		Symbols:    len(allSyms),
		DurationMs: time.Since(start).Milliseconds(),
	}
}

// saveCache writes the cache in the background; saves of one project never overlap, and a
// newer one waiting replaces an older one that has not started.
func (idx *workspaceIndex) saveCache(files []indexCacheEntry) {
	idx.saveMu.Lock()
	pending := idx.savePending != nil
	idx.savePending = files
	idx.saveMu.Unlock()
	if pending {
		return
	}
	idx.saveWG.Add(1)
	go func() {
		defer idx.saveWG.Done()
		for {
			idx.saveMu.Lock()
			next := idx.savePending
			idx.saveMu.Unlock()
			saveIndexCache(idx.root, next)
			idx.saveMu.Lock()
			if sameEntries(idx.savePending, next) {
				idx.savePending = nil
				idx.saveMu.Unlock()
				return
			}
			idx.saveMu.Unlock()
		}
	}()
}

// sameEntries tells whether two save requests are the same slice.
func sameEntries(a, b []indexCacheEntry) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

// updateFile incrementally updates the index for a single modified/created/deleted file.
func (idx *workspaceIndex) updateFile(filePath string) {
	clean := filepath.Clean(filePath)
	nextSyms := indexSingleFile(idx.root, clean)

	idx.mu.Lock()
	defer idx.mu.Unlock()
	if !idx.ready {
		return
	}
	if oldSyms, ok := idx.byFile[clean]; ok {
		for _, old := range oldSyms {
			list := idx.byName[old.Name]
			filtered := list[:0]
			for _, item := range list {
				if filepath.Clean(item.FilePath) != clean {
					filtered = append(filtered, item)
				}
			}
			if len(filtered) == 0 {
				delete(idx.byName, old.Name)
			} else {
				idx.byName[old.Name] = filtered
			}
		}
		delete(idx.byFile, clean)
	}

	if len(nextSyms) > 0 {
		idx.byFile[clean] = nextSyms
		for i := range nextSyms {
			sym := &nextSyms[i]
			idx.byName[sym.Name] = append(idx.byName[sym.Name], sym)
		}
	}
	idx.flatDirty = true
}

func (idx *workspaceIndex) lookupByName(symbol string, fam string, currentFile string, chain []string) []ReferenceLocation {
	idx.mu.RLock()
	candidates := idx.byName[symbol]
	if len(candidates) == 0 {
		idx.mu.RUnlock()
		return nil
	}
	copied := make([]IndexedSymbol, len(candidates))
	for i, c := range candidates {
		copied[i] = *c
	}
	idx.mu.RUnlock()

	var scored []scoredLocation
	for _, sym := range copied {
		if fam != "" && sym.Family != "" && sym.Family != fam {
			continue
		}
		score := 100
		if sym.Kind == "function" || sym.Kind == "class" {
			score += 15
		}
		if len(chain) == 0 {
			if sameCleanPath(sym.FilePath, currentFile) {
				score += 200
			} else {
				score += commonDirDepth(sym.FilePath, currentFile) * 18
			}
		} else {
			relLower := strings.ToLower(sym.RelPath)
			pathSegs := strings.FieldsFunc(relLower, func(r rune) bool {
				return r == '/' || r == '.'
			})
			for ci, seg := range chain {
				segLower := strings.ToLower(seg)
				segHit := false
				for _, ps := range pathSegs {
					if ps == segLower {
						segHit = true
						break
					}
				}
				if segHit {
					score += 320 + ci*60
				} else if strings.Contains(relLower, segLower) {
					score += 140
				}
			}
			score += commonDirDepth(sym.FilePath, currentFile) * 6
		}
		if sym.IsTest {
			score -= 40
		}
		scored = append(scored, scoredLocation{
			loc: ReferenceLocation{
				FilePath: sym.FilePath,
				RelPath:  sym.RelPath,
				Line:     sym.Line,
				Col:      sym.Col,
				Preview:  sym.Preview,
			},
			score: score,
		})
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].loc.RelPath != scored[j].loc.RelPath {
			return scored[i].loc.RelPath < scored[j].loc.RelPath
		}
		return scored[i].loc.Line < scored[j].loc.Line
	})

	limit := len(scored)
	if limit > 30 {
		limit = 30
	}
	out := make([]ReferenceLocation, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, scored[i].loc)
	}
	return out
}

func (idx *workspaceIndex) search(query string, limit int) []WorkspaceSymbolEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []WorkspaceSymbolEntry{}
	}

	idx.mu.Lock()
	if idx.flatDirty {
		flat := make([]*IndexedSymbol, 0, len(idx.allSyms))
		for _, syms := range idx.byFile {
			for i := range syms {
				flat = append(flat, &syms[i])
			}
		}
		idx.allSyms = flat
		idx.flatDirty = false
	}
	all := idx.allSyms
	idx.mu.Unlock()

	type scoredSym struct {
		entry WorkspaceSymbolEntry
		score int
	}
	var results []scoredSym

	for _, sym := range all {
		if !strings.Contains(sym.Lower, q) {
			continue
		}
		sc := matchSymbolScore(sym.Name, q)
		if sc <= 0 {
			continue
		}
		if sym.IsTest {
			sc -= 15
		}
		results = append(results, scoredSym{
			entry: WorkspaceSymbolEntry{
				Name:     sym.Name,
				Kind:     sym.Kind,
				Detail:   sym.Detail,
				FilePath: sym.FilePath,
				RelPath:  sym.RelPath,
				Line:     sym.Line,
				Col:      sym.Col,
			},
			score: sc,
		})
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].score != results[j].score {
			return results[i].score > results[j].score
		}
		if len(results[i].entry.Name) != len(results[j].entry.Name) {
			return len(results[i].entry.Name) < len(results[j].entry.Name)
		}
		return results[i].entry.RelPath < results[j].entry.RelPath
	})

	if len(results) > limit {
		results = results[:limit]
	}
	out := make([]WorkspaceSymbolEntry, 0, len(results))
	for _, r := range results {
		out = append(out, r.entry)
	}
	return out
}

// ==================== Service methods ====================

func (s *Service) getOrBuildIndex(workspaceRoot string) *workspaceIndex {
	clean := filepath.Clean(workspaceRoot)
	s.mu.Lock()
	if s.indexes == nil {
		s.indexes = make(map[string]*workspaceIndex)
	}
	idx, ok := s.indexes[clean]
	if !ok {
		idx = newWorkspaceIndex(clean)
		s.indexes[clean] = idx
	}
	s.mu.Unlock()

	idx.lastUsed.Store(time.Now().UnixNano())
	s.startIndexJanitor()

	idx.mu.RLock()
	ready := idx.ready
	idx.mu.RUnlock()
	if !ready {
		idx.build(s.dispatchIndexProgress)
	}
	return idx
}

// indexIdleTimeout is how long an index may go unused before it is dropped from memory.
// A dropped index is rebuilt on the next lookup, which takes well under a second.
const indexIdleTimeout = 20 * time.Minute

// startIndexJanitor drops indexes nobody has used for indexIdleTimeout, such as the
// index of a project left open in a background tab.
func (s *Service) startIndexJanitor() {
	s.janitorOnce.Do(func() {
		go func() {
			t := time.NewTicker(time.Minute)
			defer t.Stop()
			for range t.C {
				s.dropIdleIndexes(time.Now().Add(-indexIdleTimeout))
			}
		}()
	})
}

func (s *Service) dropIdleIndexes(before time.Time) int {
	cutoff := before.UnixNano()
	s.mu.Lock()
	defer s.mu.Unlock()
	dropped := 0
	for root, idx := range s.indexes {
		if idx.lastUsed.Load() < cutoff {
			delete(s.indexes, root)
			dropped++
		}
	}
	return dropped
}

// IndexWorkspace builds (or refreshes) the in-memory symbol index for workspaceRoot in parallel.
// Called automatically in the background when a project opens so Cmd+Click and Double Shift are instant!
func (s *Service) IndexWorkspace(workspaceRoot string) (*IndexStats, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return &IndexStats{}, nil
	}
	clean := filepath.Clean(workspaceRoot)
	s.mu.Lock()
	if s.indexes == nil {
		s.indexes = make(map[string]*workspaceIndex)
	}
	idx, ok := s.indexes[clean]
	if !ok {
		idx = newWorkspaceIndex(clean)
		s.indexes[clean] = idx
	}
	s.mu.Unlock()
	idx.lastUsed.Store(time.Now().UnixNano())
	s.startIndexJanitor()

	stats := idx.build(s.dispatchIndexProgress)
	return &stats, nil
}

// UpdateFileIndex incrementally re-indexes a single changed file (called on save / fsnotify).
func (s *Service) UpdateFileIndex(workspaceRoot string, filePath string) {
	if workspaceRoot == "" || filePath == "" {
		return
	}
	clean := filepath.Clean(workspaceRoot)
	s.mu.Lock()
	idx := s.indexes[clean]
	s.mu.Unlock()
	if idx != nil {
		idx.updateFile(filePath)
	}
}

// IndexMemoryInfo summarizes in-memory symbol index size for a single workspace.
type IndexMemoryInfo struct {
	WorkspaceRoot  string
	Files          int
	Symbols        int
	EstimatedBytes int64
}

// RunningServerProc describes a live LSP child process spawned by Scarp.
type RunningServerProc struct {
	WorkspaceRoot string
	ServerName    string
	PID           int
}

// SnapshotIndexMemory returns memory estimates for all loaded workspace symbol indexes.
func (s *Service) SnapshotIndexMemory() map[string]IndexMemoryInfo {
	s.mu.Lock()
	idxs := make(map[string]*workspaceIndex, len(s.indexes))
	for k, v := range s.indexes {
		idxs[k] = v
	}
	s.mu.Unlock()

	out := make(map[string]IndexMemoryInfo, len(idxs))
	for root, idx := range idxs {
		idx.mu.RLock()
		files := len(idx.byFile)
		var syms int
		var est int64
		// Each symbol struct is stored once (byFile); byName and allSyms hold pointers.
		// Strings owned by a symbol are counted; FilePath/RelPath are shared per file.
		symSize := int64(unsafe.Sizeof(IndexedSymbol{}))
		for fp, list := range idx.byFile {
			est += int64(len(fp))*2 + 96 // path strings + map entry
			for i := range list {
				sym := &list[i]
				syms++
				est += symSize + 16 // struct + pointers in byName and allSyms
				est += int64(len(sym.Name) + len(sym.Detail) + len(sym.Preview))
				if sym.Lower != sym.Name {
					est += int64(len(sym.Lower))
				}
			}
		}
		est += int64(len(idx.byName)) * 64 // map buckets and slice headers
		idx.mu.RUnlock()

		out[root] = IndexMemoryInfo{
			WorkspaceRoot:  root,
			Files:          files,
			Symbols:        syms,
			EstimatedBytes: est,
		}
	}
	return out
}

// SnapshotRunningServers returns active LSP child processes and their PIDs.
func (s *Service) SnapshotRunningServers() []RunningServerProc {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RunningServerProc, 0, len(s.clients))
	for _, c := range s.clients {
		if c == nil || c.cmd == nil || c.cmd.Process == nil {
			continue
		}
		out = append(out, RunningServerProc{
			WorkspaceRoot: filepath.Clean(c.workspaceRoot),
			ServerName:    c.serverName,
			PID:           c.cmd.Process.Pid,
		})
	}
	return out
}

// DropWorkspaceIndex evicts the in-memory symbol index for workspaceRoot.
func (s *Service) DropWorkspaceIndex(workspaceRoot string) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return
	}
	clean := filepath.Clean(workspaceRoot)
	s.mu.Lock()
	delete(s.indexes, clean)
	s.mu.Unlock()
}
