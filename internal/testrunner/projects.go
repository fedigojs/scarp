package testrunner

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"scarp/internal/pyenv"
	"scarp/internal/tools"
)

// Sub-project kinds. A repository can hold several of each (backend/ with its own .venv,
// web/ with its own node_modules, services/*/go.mod, a Cargo workspace…); every test is run
// from the sub-project it belongs to, with that sub-project's own toolchain.
const (
	KindGo     = "go"
	KindJS     = "js"
	KindPython = "python"
	KindRust   = "rust"
	KindCustom = "custom"
)

// TestProject is one sub-project that owns tests.
type TestProject struct {
	ID      string `json:"id"`     // kind + ":" + relDir, or "custom:" + command id
	Kind    string `json:"kind"`   // go | js | python | rust | custom
	Dir     string `json:"dir"`    // absolute
	RelDir  string `json:"relDir"` // relative to the workspace root, "." for the root
	Name    string `json:"name"`   // label for the tree
	Runner  string `json:"runner"` // go test | vitest | jest | node --test | pytest | django | cargo test | custom
	Command string `json:"command,omitempty"`
}

// ProjectTests is everything found in a workspace.
type ProjectTests struct {
	Projects  []TestProject `json:"projects"`
	Items     []TestItem    `json:"items"`
	Truncated bool          `json:"truncated"` // the walk stopped early (very large repository)
}

// skipDirs are never walked: dependencies, build output, caches, virtualenvs.
var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"out": true, "coverage": true, "__pycache__": true, "venv": true,
	"site-packages": true, "testdata": true, "bower_components": true, "jspm_packages": true,
}

const (
	maxWalkEntries   = 300_000
	maxTestFiles     = 20_000
	maxTestFileBytes = 2 << 20
)

var pythonMarkers = []string{"pyproject.toml", "pytest.ini", "setup.cfg", "setup.py", "tox.ini", "manage.py"}

func skipDir(name string, path string) bool {
	if skipDirs[name] {
		return true
	}
	if strings.HasPrefix(name, ".") {
		return true // .git, .venv, .idea, .next, .tox…
	}
	// A virtualenv under any other name.
	return isFile(filepath.Join(path, "pyvenv.cfg"))
}

type candidate struct {
	path string
	kind string
}

// discoverProject walks root and parses every test file it finds.
func discoverProject(root string) (*ProjectTests, error) {
	root = filepath.Clean(root)
	markers := map[string]map[string]bool{} // dir -> kind set
	addMarker := func(dir, kind string) {
		if markers[dir] == nil {
			markers[dir] = map[string]bool{}
		}
		markers[dir][kind] = true
	}
	var files []candidate
	entries := 0
	truncated := false

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != root {
				return fs.SkipDir
			}
			return nil
		}
		entries++
		if entries > maxWalkEntries || len(files) >= maxTestFiles {
			truncated = true
			return fs.SkipAll
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && skipDir(name, path) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		dir := filepath.Dir(path)
		switch {
		case name == "go.mod":
			addMarker(dir, KindGo)
		case name == "package.json":
			addMarker(dir, KindJS)
		case name == "Cargo.toml":
			if cargoHasPackage(path) {
				addMarker(dir, KindRust)
			}
		default:
			for _, m := range pythonMarkers {
				if name == m {
					addMarker(dir, KindPython)
				}
			}
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case isGoTestFile(name):
			files = append(files, candidate{path, KindGo})
		case isPyTestFile(name):
			files = append(files, candidate{path, KindPython})
		case isJSTestFile(rel):
			files = append(files, candidate{path, KindJS})
		case strings.HasSuffix(name, ".rs"):
			files = append(files, candidate{path, KindRust})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	nearest := func(file, kind string) (string, bool) {
		dir := filepath.Dir(file)
		for {
			if markers[dir][kind] {
				return dir, true
			}
			if dir == root || len(dir) <= len(root) {
				return "", false
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				return "", false
			}
			dir = parent
		}
	}

	out := &ProjectTests{Projects: []TestProject{}, Items: []TestItem{}, Truncated: truncated}
	projects := map[string]*TestProject{}
	getProject := func(kind, dir string) *TestProject {
		id := projectID(root, kind, dir)
		if p, ok := projects[id]; ok {
			return p
		}
		p := newProject(root, kind, dir)
		projects[id] = &p
		return &p
	}

	for _, c := range files {
		dir, ok := nearest(c.path, c.kind)
		if !ok {
			switch c.kind {
			case KindPython:
				dir = root // plain folder of test_*.py files: pytest from the root
			case KindRust:
				continue // .rs outside any crate
			default:
				dir = root
			}
		}
		if c.kind == KindJS && isInsideNodeModules(root, c.path) {
			continue
		}
		data, err := readSmall(c.path)
		if err != nil {
			continue
		}
		content := string(data)
		var items []TestItem
		p := getProject(c.kind, dir)
		switch c.kind {
		case KindGo:
			items = parseGo(c.path, content, false)
		case KindPython:
			items = parsePython(c.path, content)
		case KindJS:
			items = parseJS(c.path, content, p.Runner)
		case KindRust:
			if !strings.Contains(content, "test") {
				continue
			}
			items = parseRust(dir, c.path, content)
		}
		for _, it := range items {
			if it.Kind != "func" {
				continue
			}
			it.ProjectID = p.ID
			it.Runner = p.Runner
			out.Items = append(out.Items, it)
		}
	}

	used := map[string]bool{}
	for _, it := range out.Items {
		used[it.ProjectID] = true
	}
	for id, p := range projects {
		if used[id] {
			out.Projects = append(out.Projects, *p)
		}
	}
	sort.Slice(out.Projects, func(i, j int) bool {
		if out.Projects[i].RelDir != out.Projects[j].RelDir {
			return out.Projects[i].RelDir < out.Projects[j].RelDir
		}
		return out.Projects[i].Kind < out.Projects[j].Kind
	})
	return out, nil
}

func isInsideNodeModules(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return strings.Contains("/"+filepath.ToSlash(rel), "/node_modules/")
}

func readSmall(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxTestFileBytes {
		return nil, fs.ErrInvalid
	}
	return os.ReadFile(path)
}

func projectID(root, kind, dir string) string {
	return kind + ":" + relDir(root, dir)
}

func relDir(root, dir string) string {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "" {
		return "."
	}
	return filepath.ToSlash(rel)
}

// newProject describes the sub-project of kind in dir, choosing its runner.
func newProject(root, kind, dir string) TestProject {
	rel := relDir(root, dir)
	name := rel
	if rel == "." {
		name = filepath.Base(root)
	}
	p := TestProject{ID: kind + ":" + rel, Kind: kind, Dir: dir, RelDir: rel, Name: name}
	switch kind {
	case KindGo:
		p.Runner = "go test"
	case KindRust:
		p.Runner = "cargo test"
	case KindJS:
		p.Runner = jsRunnerFor(root, dir)
	case KindPython:
		p.Runner = pythonRunnerFor(root, dir)
	}
	return p
}

// projectFor finds the sub-project of kind that owns file (the nearest marker folder between
// the file and root), for runs started from the editor gutter.
func projectFor(root, kind, file string) TestProject {
	root = filepath.Clean(root)
	has := func(dir string) bool {
		switch kind {
		case KindGo:
			return isFile(filepath.Join(dir, "go.mod"))
		case KindJS:
			return isFile(filepath.Join(dir, "package.json")) && !strings.Contains(filepath.ToSlash(dir)+"/", "/node_modules/")
		case KindRust:
			return cargoHasPackage(filepath.Join(dir, "Cargo.toml"))
		case KindPython:
			for _, m := range pythonMarkers {
				if isFile(filepath.Join(dir, m)) {
					return true
				}
			}
		}
		return false
	}
	dir := filepath.Dir(file)
	for within(dir, root) {
		if has(dir) {
			return newProject(root, kind, dir)
		}
		if dir == root {
			break
		}
		dir = filepath.Dir(dir)
	}
	return newProject(root, kind, root)
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// cargoHasPackage reports whether a Cargo.toml defines a crate (a [package] section), not only
// a [workspace]. Workspace members are found as crates by the walk itself.
func cargoHasPackage(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "[package]" {
			return true
		}
	}
	return false
}

type packageJSON struct {
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

func readPackageJSON(dir string) (*packageJSON, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil, false
	}
	var p packageJSON
	if json.Unmarshal(data, &p) != nil {
		return nil, false
	}
	return &p, true
}

// jsRunnerFor picks vitest or jest for the package in dir: its own package.json first, then
// the packages above it (a workspace root that hoists the runner), then installed binaries.
// Plain node --test otherwise.
func jsRunnerFor(root, dir string) string {
	d := dir
	for within(d, root) {
		if p, ok := readPackageJSON(d); ok {
			for _, deps := range []map[string]string{p.DevDependencies, p.Dependencies} {
				if _, ok := deps["vitest"]; ok {
					return "vitest"
				}
				if _, ok := deps["jest"]; ok {
					return "jest"
				}
			}
			test := p.Scripts["test"]
			if strings.Contains(test, "vitest") {
				return "vitest"
			}
			if strings.Contains(test, "jest") {
				return "jest"
			}
		}
		if d == root {
			break
		}
		d = filepath.Dir(d)
	}
	if findNodeBin(root, dir, "vitest") != "" {
		return "vitest"
	}
	if findNodeBin(root, dir, "jest") != "" {
		return "jest"
	}
	return "node --test"
}

// findNodeBin finds node_modules/.bin/name in dir or a folder above it, up to root.
func findNodeBin(root, dir, name string) string {
	d := dir
	for within(d, root) {
		p := filepath.Join(d, "node_modules", ".bin", name)
		if isFile(p) {
			return p
		}
		if d == root {
			break
		}
		d = filepath.Dir(d)
	}
	return ""
}

// pythonRunnerFor is "pytest" unless the project is a Django project without pytest installed,
// then "django" (manage.py test).
func pythonRunnerFor(root, dir string) string {
	if !isFile(filepath.Join(dir, "manage.py")) {
		return "pytest"
	}
	if venv := pyenv.FindVenv(dir, root); venv != "" {
		if isFile(filepath.Join(venv, "bin", "pytest")) {
			return "pytest"
		}
		return "django"
	}
	if tools.FindBinary("pytest") != "" {
		return "pytest"
	}
	return "django"
}
