package lsp

import (
	"encoding/gob"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func writeFileAt(t *testing.T, path, body string, mtime time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func buildIndex(t *testing.T, root string) *workspaceIndex {
	t.Helper()
	idx := newWorkspaceIndex(root)
	idx.build(nil)
	idx.saveWG.Wait()
	return idx
}

func indexNames(idx *workspaceIndex) []string {
	var names []string
	for name := range idx.byName {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// A file whose size and modification time did not change is taken from the cache, not read:
// the proof is a file changed behind the stamp's back keeping its old symbols.
func TestIndexCacheReusesUnchangedFiles(t *testing.T) {
	root := t.TempDir()
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := filepath.Join(root, "a.go")
	writeFileAt(t, a, "package p\n\nfunc Alpha() {}\n", stamp)
	writeFileAt(t, filepath.Join(root, "b.go"), "package p\n\nfunc Beta() {}\n", stamp)

	if got := indexNames(buildIndex(t, root)); !reflect.DeepEqual(got, []string{"Alpha", "Beta"}) {
		t.Fatalf("first build: %v", got)
	}

	// Same size, same time, other content: the cache must win.
	writeFileAt(t, a, "package p\n\nfunc Gamma() {}\n", stamp)
	if got := indexNames(buildIndex(t, root)); !reflect.DeepEqual(got, []string{"Alpha", "Beta"}) {
		t.Fatalf("unchanged stamp was read again: %v", got)
	}

	// A new modification time: the file is read again.
	writeFileAt(t, a, "package p\n\nfunc Gamma() {}\n", stamp.Add(time.Second))
	if got := indexNames(buildIndex(t, root)); !reflect.DeepEqual(got, []string{"Beta", "Gamma"}) {
		t.Fatalf("changed file kept old symbols: %v", got)
	}

	// A file of another size with the same time is read again too.
	writeFileAt(t, a, "package p\n\nfunc Delta() {}\n\nfunc Epsilon() {}\n", stamp.Add(time.Second))
	if got := indexNames(buildIndex(t, root)); !reflect.DeepEqual(got, []string{"Beta", "Delta", "Epsilon"}) {
		t.Fatalf("resized file kept old symbols: %v", got)
	}
}

func TestIndexCacheDropsDeletedFiles(t *testing.T) {
	root := t.TempDir()
	writeFileAt(t, filepath.Join(root, "a.go"), "package p\nfunc Alpha() {}\n", time.Now())
	writeFileAt(t, filepath.Join(root, "b.go"), "package p\nfunc Beta() {}\n", time.Now())
	buildIndex(t, root)

	if err := os.Remove(filepath.Join(root, "b.go")); err != nil {
		t.Fatal(err)
	}
	if got := indexNames(buildIndex(t, root)); !reflect.DeepEqual(got, []string{"Alpha"}) {
		t.Fatalf("deleted file still indexed: %v", got)
	}
	if c := loadIndexCache(root); len(c) != 1 || c["a.go"] == nil {
		t.Fatalf("cache still lists the deleted file: %v", c)
	}
}

// The cached symbols are the same, field for field, as those parsed from the files.
func TestIndexCacheGivesSameSymbols(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	writeFileAt(t, filepath.Join(root, "m.py"), "class Model:\n    def save(self):\n        pass\n", now)
	writeFileAt(t, filepath.Join(root, "tests", "test_m.py"), "def test_save():\n    pass\n", now)
	writeFileAt(t, filepath.Join(root, "w.ts"), "export class Widget {}\nexport const make = () => 1\n", now)
	writeFileAt(t, filepath.Join(root, "s.go"), "package p\n\ntype Store struct{}\n\nfunc (s *Store) Put() {}\n", now)

	fresh := buildIndex(t, root)
	cached := buildIndex(t, root)
	if !reflect.DeepEqual(fresh.byFile, cached.byFile) {
		t.Fatalf("cached symbols differ:\nfresh  %+v\ncached %+v", fresh.byFile, cached.byFile)
	}
}

// A damaged or old cache is ignored and rebuilt, never trusted.
func TestIndexCacheIgnoresBadFile(t *testing.T) {
	root := t.TempDir()
	writeFileAt(t, filepath.Join(root, "a.go"), "package p\nfunc Alpha() {}\n", time.Now())
	buildIndex(t, root)

	p := indexCachePath(root)
	if err := os.WriteFile(p, []byte("not a gob"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := indexNames(buildIndex(t, root)); !reflect.DeepEqual(got, []string{"Alpha"}) {
		t.Fatalf("damaged cache: %v", got)
	}
	if loadIndexCache(root) == nil {
		t.Fatal("damaged cache was not replaced")
	}

	// A cache of another version: same stamp, but the files are read again.
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := filepath.Join(root, "a.go")
	writeFileAt(t, a, "package p\nfunc Alpha() {}\n", stamp)
	buildIndex(t, root)
	saveIndexCacheVersion(t, root, indexCacheVersion+1)
	writeFileAt(t, a, "package p\nfunc Omega() {}\n", stamp)
	if got := indexNames(buildIndex(t, root)); !reflect.DeepEqual(got, []string{"Omega"}) {
		t.Fatalf("cache of another version was used: %v", got)
	}
}

func saveIndexCacheVersion(t *testing.T, root string, version int) {
	t.Helper()
	c := loadIndexCache(root)
	var files []indexCacheEntry
	for _, e := range c {
		files = append(files, *e)
	}
	f, err := os.Create(indexCachePath(root))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := gob.NewEncoder(f).Encode(indexCacheFile{Version: version, Root: root, Files: files}); err != nil {
		t.Fatal(err)
	}
}

func TestPruneIndexCache(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-2 * indexCacheMaxAge)
	writeFileAt(t, filepath.Join(dir, "old.gob"), "x", old)
	writeFileAt(t, filepath.Join(dir, "new.gob"), "x", time.Now())
	writeFileAt(t, filepath.Join(dir, ".tmp-123"), "x", time.Now().Add(-2*time.Hour))
	pruneIndexCache(dir, time.Now().Add(-indexCacheMaxAge))
	entries, _ := os.ReadDir(dir)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if !reflect.DeepEqual(left, []string{"new.gob"}) {
		t.Fatalf("left %v", left)
	}
}

// referenceOutline is fallbackOutline as it was before the per-line prefix test: every regexp
// on every line. The fast one must find exactly the same symbols.
func referenceOutline(language string, content string) []DocumentSymbolEntry {
	out := []DocumentSymbolEntry{}
	for idx, line := range strings.Split(content, "\n") {
		if sym, ok := outlineLine(language, line, idx+1); ok {
			out = append(out, sym)
		}
	}
	return out
}

func TestFallbackOutlineMatchesEveryRegexpOnEveryLine(t *testing.T) {
	samples := map[string]string{
		"go": "package p\nfunc A() {}\nfunc (s *S) B(x int) {}\ntype T struct{}\ntype U = int\n" +
			"  func notTop() {}\nfunction\ntypes := 1\nfunc\n",
		"python": "class A:\n\tdef m(self):\n  async def n(self):\n\f def odd():\nasync  def f():\n" +
			"classes = 1\ndefault = 2\n  # def comment():\n",
		"typescript": "export default async function main() {}\n\t export abstract class Base {}\n" +
			"interface I {}\nexport type T = 1\nconst f = async () => 1\nexport const g = (a) => a\n" +
			"  constant = 1\ndefault function x() {}\nfunction y () {}\nexporter = 1\n",
		"svelte":   "<script>\n  export const load = () => {}\n  function go() {}\n</script>\n",
		"rust":     "pub(crate) fn a() {}\npub async fn b() {}\nfn c() {}\n  impl Foo {}\npub enum E {}\ntrait T {}\nstruct S;\npublic fn x\n",
		"markdown": "# Title\n## Sub\r\n##### Too deep\n#nospace\n text # not\n",
		"cpp":      "int main() {}\nclass C {};\n",
	}
	// Also every source line of this package, which has plenty of near misses.
	files, _ := filepath.Glob("*.go")
	var all strings.Builder
	for _, f := range files {
		b, _ := os.ReadFile(f)
		all.Write(b)
	}
	samples["go"] += all.String()
	for _, lang := range []string{"python", "typescript", "rust", "markdown"} {
		samples[lang] += all.String()
	}

	for lang, content := range samples {
		got := fallbackOutline(lang, content)
		want := referenceOutline(lang, content)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: fast outline found %d symbols, every-regexp outline %d", lang, len(got), len(want))
		}
	}
}
