package lsp

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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

type workspaceIndex struct {
	mu        sync.RWMutex
	root      string
	ready     bool
	byName    map[string][]IndexedSymbol
	byFile    map[string][]IndexedSymbol
	allSyms   []IndexedSymbol
	flatDirty bool
}

func newWorkspaceIndex(root string) *workspaceIndex {
	return &workspaceIndex{
		root:   filepath.Clean(root),
		byName: make(map[string][]IndexedSymbol),
		byFile: make(map[string][]IndexedSymbol),
	}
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

func indexSingleFile(workspaceRoot, filePath string) []IndexedSymbol {
	fam := fileFamilyFromExt(filePath)
	if fam == "" {
		return nil
	}
	info, err := os.Stat(filePath)
	if err != nil || info.IsDir() || info.Size() > 512*1024 {
		return nil
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil
	}
	content := string(data)
	lang := langFromFamilyAndExt(fam, filepath.Ext(filePath))
	outline := fallbackOutline(lang, content)
	if len(outline) == 0 {
		return nil
	}

	rel := filePath
	if r, rErr := filepath.Rel(workspaceRoot, filePath); rErr == nil {
		rel = filepath.ToSlash(r)
	}
	isTest := strings.HasSuffix(rel, "_test.go") ||
		strings.Contains(rel, "/tests/") ||
		strings.HasPrefix(filepath.Base(rel), "test_") ||
		strings.Contains(rel, ".test.") ||
		strings.Contains(rel, ".spec.")

	lines := strings.Split(content, "\n")
	out := make([]IndexedSymbol, 0, len(outline))
	for _, sym := range outline {
		preview := ""
		if sym.Line >= 1 && sym.Line <= len(lines) {
			preview = strings.TrimSpace(lines[sym.Line-1])
		}
		out = append(out, IndexedSymbol{
			Name:     sym.Name,
			Lower:    strings.ToLower(sym.Name),
			Kind:     sym.Kind,
			Detail:   sym.Detail,
			FilePath: filePath,
			RelPath:  rel,
			Family:   fam,
			Line:     sym.Line,
			Col:      sym.Col,
			Preview:  preview,
			IsTest:   isTest,
		})
	}
	return out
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
	var files []string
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
		files = append(files, p)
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

	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 8 {
		workers = 8
	}

	type fileResult struct {
		path string
		syms []IndexedSymbol
	}

	jobs := make(chan string, 128)
	results := make(chan fileResult, 128)
	var doneCount atomic.Int64
	var symCount atomic.Int64

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for fp := range jobs {
				syms := indexSingleFile(idx.root, fp)
				doneCount.Add(1)
				if len(syms) > 0 {
					symCount.Add(int64(len(syms)))
					results <- fileResult{path: fp, syms: syms}
				}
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
		for _, fp := range files {
			jobs <- fp
		}
		close(jobs)
		wg.Wait()
		close(stopProg)
		close(results)
	}()

	byName := make(map[string][]IndexedSymbol, len(files)*4)
	byFile := make(map[string][]IndexedSymbol, len(files))
	allSyms := make([]IndexedSymbol, 0, len(files)*6)

	for r := range results {
		clean := filepath.Clean(r.path)
		byFile[clean] = r.syms
		for _, sym := range r.syms {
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
		for _, sym := range nextSyms {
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
	copy(copied, candidates)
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
		flat := make([]IndexedSymbol, 0, len(idx.allSyms))
		for _, syms := range idx.byFile {
			flat = append(flat, syms...)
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

	idx.mu.RLock()
	ready := idx.ready
	idx.mu.RUnlock()
	if !ready {
		idx.buildFull(s.dispatchIndexProgress)
	}
	return idx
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

	stats := idx.buildFull(s.dispatchIndexProgress)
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
		// Each IndexedSymbol struct header ~160 bytes + string payloads; stored in byFile, byName, and allSyms.
		const symOverhead = 180
		for fp, list := range idx.byFile {
			est += int64(len(fp)) + 64
			for _, sym := range list {
				syms++
				payload := int64(len(sym.Name) + len(sym.Lower) + len(sym.Kind) + len(sym.Detail) + len(sym.FilePath) + len(sym.RelPath) + len(sym.Family) + len(sym.Preview))
				// Count struct copies across byFile, byName, and allSyms slices (string data is shared in Go).
				est += payload + symOverhead*3
			}
		}
		est += int64(len(idx.byName)) * 64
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
