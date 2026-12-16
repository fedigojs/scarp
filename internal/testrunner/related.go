package testrunner

import (
	"errors"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// RelatedTestsRequest asks which test files cover a set of changed files (uncommitted edits,
// a branch's diff, or the file open in the editor).
type RelatedTestsRequest struct {
	WorkspaceRoot string   `json:"workspaceRoot"`
	Changed       []string `json:"changed"`   // absolute paths
	TestFiles     []string `json:"testFiles"` // absolute paths of the tree's test files
}

// RelatedTest is one test file and why it is related to the changes.
type RelatedTest struct {
	File    string   `json:"file"`
	Reasons []string `json:"reasons"`
}

// RelatedTests finds the test files that a change may break, without running any of the
// project's code. A test file is related when it changed itself, imports a changed module
// (Python, JS/TS), shares a package with a changed file (Go), sits in the same crate (Rust),
// belongs to the same Django app, lies under a changed conftest.py, or is named after a changed
// file (test_models.py for models.py).
func (s *Service) RelatedTests(req RelatedTestsRequest) ([]RelatedTest, error) {
	root := req.WorkspaceRoot
	if root == "" || strings.Contains(root, "://") {
		return nil, errors.New("related tests need a local project")
	}
	return relatedTests(filepath.Clean(root), req.Changed, req.TestFiles), nil
}

type relatedSet struct {
	order   []string
	reasons map[string][]string
}

func (r *relatedSet) add(file, reason string) {
	list, ok := r.reasons[file]
	if !ok {
		r.order = append(r.order, file)
	}
	for _, x := range list {
		if x == reason {
			return
		}
	}
	r.reasons[file] = append(list, reason)
}

func relatedTests(root string, changed, testFiles []string) []RelatedTest {
	set := &relatedSet{reasons: map[string][]string{}}
	var tests []string
	isTest := map[string]bool{}
	for _, f := range testFiles {
		f = filepath.Clean(f)
		if within(f, root) && !isTest[f] {
			isTest[f] = true
			tests = append(tests, f)
		}
	}
	var srcs []string
	for _, c := range changed {
		c = filepath.Clean(c)
		if !within(c, root) {
			continue
		}
		if isTest[c] {
			set.add(c, "changed")
			continue
		}
		srcs = append(srcs, c)
	}
	if len(srcs) > 0 {
		pyRelated(root, srcs, tests, set)
		jsRelated(srcs, tests, set)
		goRelated(srcs, tests, set)
		rustRelated(root, srcs, tests, set)
		nameRelated(root, srcs, tests, set)
	}
	out := make([]RelatedTest, 0, len(set.order))
	for _, f := range set.order {
		out = append(out, RelatedTest{File: f, Reasons: set.reasons[f]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out
}

func base(path string) string { return filepath.Base(path) }

// ---------- Python ----------

var (
	pyFromImport = regexp.MustCompile(`(?m)^[ \t]*from[ \t]+(\.*[\w.]*)[ \t]+import[ \t]+(\([^)]*\)|[^\n#;]+)`)
	pyImport     = regexp.MustCompile(`(?m)^[ \t]*import[ \t]+([^\n#;]+)`)
)

// pyModule is the dotted module of a .py file relative to the Python sub-project folder.
func pyModule(projectDir, file string) string {
	rel := strings.TrimSuffix(relTo(projectDir, file), ".py")
	rel = strings.TrimSuffix(rel, "/__init__")
	if rel == "__init__" {
		return ""
	}
	return strings.ReplaceAll(rel, "/", ".")
}

// pyImports lists the modules a Python file imports, as absolute dotted names. For
// `from a import b` both a and a.b are listed (b may be a submodule).
func pyImports(projectDir, file, content string) []string {
	pkg := pyModule(projectDir, filepath.Dir(file)+"/__init__.py")
	var out []string
	for _, m := range pyFromImport.FindAllStringSubmatch(content, -1) {
		mod := m[1]
		if strings.HasPrefix(mod, ".") {
			dots := len(mod) - len(strings.TrimLeft(mod, "."))
			parts := []string{}
			if pkg != "" {
				parts = strings.Split(pkg, ".")
			}
			up := dots - 1
			if up > len(parts) {
				continue
			}
			parts = parts[:len(parts)-up]
			if rest := strings.TrimLeft(mod, "."); rest != "" {
				parts = append(parts, rest)
			}
			mod = strings.Join(parts, ".")
		}
		if mod != "" {
			out = append(out, mod)
		}
		for _, name := range splitNames(strings.Trim(m[2], "()")) {
			if name == "*" {
				continue
			}
			if mod == "" {
				out = append(out, name)
			} else {
				out = append(out, mod+"."+name)
			}
		}
	}
	for _, m := range pyImport.FindAllStringSubmatch(content, -1) {
		out = append(out, splitNames(m[1])...)
	}
	return out
}

// splitNames splits "a, b as c,\n d" into a, b, d.
func splitNames(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if i := strings.IndexAny(p, " \t\n"); i >= 0 {
			p = p[:i]
		}
		p = strings.Trim(p, "\\")
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// djangoApp is the Django app a file belongs to: the nearest folder with an apps.py, or for a
// test under tests/<app>/… the folder after tests. "" when there is none.
func djangoApp(projectDir, file string, test bool) string {
	dir := filepath.Dir(file)
	for within(dir, projectDir) {
		if isFile(filepath.Join(dir, "apps.py")) {
			return filepath.Base(dir)
		}
		if dir == projectDir {
			break
		}
		dir = filepath.Dir(dir)
	}
	if test {
		parts := strings.Split(relTo(projectDir, filepath.Dir(file)), "/")
		for i, p := range parts {
			if p == "tests" && i+1 < len(parts) {
				return parts[i+1]
			}
		}
	}
	return ""
}

func pyRelated(root string, srcs, tests []string, set *relatedSet) {
	type changedMod struct {
		project, module, app string
	}
	var mods []changedMod
	var conftests []string
	for _, c := range srcs {
		if !strings.HasSuffix(c, ".py") {
			continue
		}
		if base(c) == "conftest.py" {
			conftests = append(conftests, c)
			continue
		}
		p := projectFor(root, KindPython, c).Dir
		mods = append(mods, changedMod{p, pyModule(p, c), djangoApp(p, c, false)})
	}
	if len(mods) == 0 && len(conftests) == 0 {
		return
	}
	for _, t := range tests {
		if !strings.HasSuffix(t, ".py") {
			continue
		}
		for _, c := range conftests {
			if within(t, filepath.Dir(c)) {
				set.add(t, "conftest "+relTo(root, c))
			}
		}
		if len(mods) == 0 {
			continue
		}
		p := projectFor(root, KindPython, t).Dir
		app := djangoApp(p, t, true)
		var imports []string
		if data, err := readSmall(t); err == nil {
			imports = pyImports(p, t, string(data))
		}
		for _, m := range mods {
			if m.project != p {
				continue
			}
			if m.module != "" {
				for _, imp := range imports {
					if imp == m.module || strings.HasPrefix(imp, m.module+".") {
						set.add(t, "imports "+m.module)
						break
					}
				}
			}
			if m.app != "" && m.app == app {
				set.add(t, "app "+m.app)
			}
		}
	}
}

// ---------- JS / TS ----------

var jsImport = regexp.MustCompile(`(?:from\s*|import\s*\(\s*|require\s*\(\s*|vi\.mock\s*\(\s*|jest\.mock\s*\(\s*|^\s*import\s+)["']([^"'\n]+)["']`)

var jsExts = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", ".svelte", ".vue"}

func isJSFile(path string) bool {
	ext := filepath.Ext(path)
	for _, e := range jsExts {
		if ext == e {
			return true
		}
	}
	return false
}

// jsResolve maps a relative import specifier to the file it names, trying extensions and
// index files the way bundlers do. "" for bare package imports.
func jsResolve(from, spec string) []string {
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return nil
	}
	p := filepath.Join(filepath.Dir(from), filepath.FromSlash(spec))
	cands := []string{p}
	stem := p
	if ext := filepath.Ext(p); ext == ".js" || ext == ".mjs" || ext == ".cjs" || ext == ".jsx" {
		stem = strings.TrimSuffix(p, ext) // TS ESM imports name the .js output
	}
	for _, e := range jsExts {
		cands = append(cands, stem+e, filepath.Join(p, "index"+e))
	}
	return cands
}

func jsRelated(srcs, tests []string, set *relatedSet) {
	changed := map[string]bool{}
	for _, c := range srcs {
		if isJSFile(c) {
			changed[c] = true
		}
	}
	if len(changed) == 0 {
		return
	}
	for _, t := range tests {
		if !isJSFile(t) {
			continue
		}
		data, err := readSmall(t)
		if err != nil {
			continue
		}
		for _, m := range jsImport.FindAllStringSubmatch(string(data), -1) {
			for _, cand := range jsResolve(t, m[1]) {
				if changed[cand] {
					set.add(t, "imports "+base(cand))
					break
				}
			}
		}
	}
}

// ---------- Go / Rust ----------

func goRelated(srcs, tests []string, set *relatedSet) {
	dirs := map[string]bool{}
	for _, c := range srcs {
		if strings.HasSuffix(c, ".go") {
			dirs[filepath.Dir(c)] = true
		}
	}
	for _, t := range tests {
		if isGoTestFile(base(t)) && dirs[filepath.Dir(t)] {
			set.add(t, "same package")
		}
	}
}

func rustRelated(root string, srcs, tests []string, set *relatedSet) {
	crates := map[string]bool{}
	for _, c := range srcs {
		if strings.HasSuffix(c, ".rs") {
			crates[projectFor(root, KindRust, c).Dir] = true
		}
	}
	if len(crates) == 0 {
		return
	}
	for _, t := range tests {
		if strings.HasSuffix(t, ".rs") && crates[projectFor(root, KindRust, t).Dir] {
			set.add(t, "same crate")
		}
	}
}

// ---------- names ----------

// testStem is the name a test file is named after: models for test_models.py, models_test.go,
// models.test.ts. "" when the file does not follow such a convention.
func testStem(file string) string {
	name := base(file)
	switch {
	case strings.HasSuffix(name, ".py"):
		n := strings.TrimSuffix(name, ".py")
		if s, ok := strings.CutPrefix(n, "test_"); ok {
			return s
		}
		if s, ok := strings.CutSuffix(n, "_test"); ok {
			return s
		}
	case strings.HasSuffix(name, "_test.go"):
		return strings.TrimSuffix(name, "_test.go")
	default:
		for _, mid := range []string{".test.", ".spec."} {
			if i := strings.Index(name, mid); i > 0 {
				return name[:i]
			}
		}
	}
	return ""
}

func nameRelated(root string, srcs, tests []string, set *relatedSet) {
	type src struct{ stem, ext, project, app string }
	var list []src
	for _, c := range srcs {
		ext := filepath.Ext(c)
		stem := strings.TrimSuffix(base(c), ext)
		// Go and Rust tests sit next to their code: the package and crate rules cover them.
		if stem == "" || stem == "__init__" || stem == "index" || !(ext == ".py" || isJSFile(c)) {
			continue
		}
		s := src{stem: stem, ext: ext}
		if ext == ".py" {
			s.project = projectFor(root, KindPython, c).Dir
			s.app = djangoApp(s.project, c, false)
		}
		list = append(list, s)
	}
	for _, t := range tests {
		stem := testStem(t)
		if stem == "" {
			continue
		}
		for _, s := range list {
			if s.stem != stem {
				continue
			}
			if s.ext == ".py" {
				if !strings.HasSuffix(t, ".py") {
					continue
				}
				p := projectFor(root, KindPython, t).Dir
				// test_utils.py in another app says nothing about this utils.py.
				if p != s.project || (s.app != "" && djangoApp(p, t, true) != s.app) {
					continue
				}
			} else if !isJSFile(t) {
				continue
			}
			set.add(t, "named after "+s.stem+s.ext)
		}
	}
}
