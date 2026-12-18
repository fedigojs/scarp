package lsp

import (
	"bufio"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"scarp/internal/applog"
)

// The symbol index is kept on disk between runs, one file per project, so opening a project
// reads and parses only the files that changed since the last build instead of every file.
// A file is taken from the cache when its size and modification time are the same as when
// it was parsed.

// indexCacheVersion changes whenever the outline rules or the format change, so an old cache
// is rebuilt instead of giving symbols the current rules would not find.
const indexCacheVersion = 1

// indexCacheMaxAge: a project not opened for this long loses its cache file.
const indexCacheMaxAge = 30 * 24 * time.Hour

// indexCacheDir returns the folder of the cache files, or "" to keep no cache. Tests point it
// at a temporary folder.
var indexCacheDir = func() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, "scarp", "symbol-index")
}

type indexCacheFile struct {
	Version int
	Root    string
	Files   []indexCacheEntry
}

// indexCacheEntry is one indexed file: its stamp when parsed, and its symbols (none for a
// file with no symbols or one too large to index).
type indexCacheEntry struct {
	Rel   string
	Size  int64
	Mtime int64
	Syms  []indexCacheSym
}

type indexCacheSym struct {
	Name    string
	Kind    string
	Detail  string
	Preview string
	Line    int // gob writes integers as varints, so a narrower type would not save space
	Col     int
}

func indexCachePath(root string) string {
	dir := indexCacheDir()
	if dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(dir, hex.EncodeToString(sum[:12])+".gob")
}

// loadIndexCache returns the cached files of root by relative path, or nil.
func loadIndexCache(root string) map[string]*indexCacheEntry {
	p := indexCachePath(root)
	if p == "" {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	var c indexCacheFile
	if err := gob.NewDecoder(bufio.NewReader(f)).Decode(&c); err != nil {
		applog.Warn("lsp", "symbol index cache unreadable, rebuilding", "root", root, "error", err)
		return nil
	}
	if c.Version != indexCacheVersion || c.Root != root {
		return nil
	}
	out := make(map[string]*indexCacheEntry, len(c.Files))
	for i := range c.Files {
		out[c.Files[i].Rel] = &c.Files[i]
	}
	return out
}

// saveIndexCache writes the cache atomically: a crash halfway leaves the old file or none,
// never a torn one.
func saveIndexCache(root string, files []indexCacheEntry) {
	p := indexCachePath(root)
	if p == "" {
		return
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	w := bufio.NewWriterSize(tmp, 256*1024)
	err = gob.NewEncoder(w).Encode(indexCacheFile{Version: indexCacheVersion, Root: root, Files: files})
	if err == nil {
		err = w.Flush()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), p)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		applog.Warn("lsp", "could not save the symbol index cache", "root", root, "error", err)
		return
	}
	pruneIndexCache(dir, time.Now().Add(-indexCacheMaxAge))
}

// pruneIndexCache removes the caches of projects not indexed since before, and temporary
// files a crash left behind.
func pruneIndexCache(dir string, before time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() {
			continue
		}
		stale := info.ModTime().Before(before)
		if strings.HasPrefix(e.Name(), ".tmp-") {
			stale = info.ModTime().Before(time.Now().Add(-time.Hour))
		}
		if stale {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// canonicalKind returns the literal for a cached kind, so a hundred thousand symbols share a
// handful of strings instead of holding one copy each.
func canonicalKind(k string) string {
	switch k {
	case "function":
		return "function"
	case "method":
		return "method"
	case "class":
		return "class"
	case "type":
		return "type"
	case "section":
		return "section"
	}
	return k
}

func symbolsFromCache(root, filePath, rel, fam string, e *indexCacheEntry) []IndexedSymbol {
	if len(e.Syms) == 0 {
		return nil
	}
	isTest := isTestPath(rel)
	out := make([]IndexedSymbol, len(e.Syms))
	for i, cs := range e.Syms {
		lower := strings.ToLower(cs.Name)
		if lower == cs.Name {
			lower = cs.Name
		}
		out[i] = IndexedSymbol{
			Name:     cs.Name,
			Lower:    lower,
			Kind:     canonicalKind(cs.Kind),
			Detail:   cs.Detail,
			FilePath: filePath,
			RelPath:  rel,
			Family:   fam,
			Line:     cs.Line,
			Col:      cs.Col,
			Preview:  cs.Preview,
			IsTest:   isTest,
		}
	}
	return out
}

func cacheSymsOf(syms []IndexedSymbol) []indexCacheSym {
	if len(syms) == 0 {
		return nil
	}
	out := make([]indexCacheSym, len(syms))
	for i, s := range syms {
		out[i] = indexCacheSym{
			Name:    s.Name,
			Kind:    s.Kind,
			Detail:  s.Detail,
			Preview: s.Preview,
			Line:    s.Line,
			Col:     s.Col,
		}
	}
	return out
}
