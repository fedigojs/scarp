// Package pyenv finds the Python interpreter a project uses. In a repository that holds several
// projects (backend/.venv, worker/.venv…) the right interpreter is the one nearest to the file
// or folder in question, not the one at the repository root, so every lookup walks upward from
// a start folder to the workspace root. Used by language servers, the debugger, the test runner
// and Run Configurations so they all agree on which Python a sub-project runs with.
package pyenv

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"scarp/internal/tools"
)

// venvNames are the folder names treated as a project's virtualenv, in order of preference.
var venvNames = []string{".venv", "venv", "env"}

// Interpreter is one Python a project could run with.
type Interpreter struct {
	Path    string `json:"path"`    // absolute path of the python executable
	Kind    string `json:"kind"`    // "venv" | "poetry" | "pyenv" | "system"
	Version string `json:"version"` // "3.13.6" when known without running it, else ""
	Dir     string `json:"dir"`     // the folder that owns it (venv's parent, poetry project…)
}

// PythonIn returns the python executable of virtualenv dir ("" if dir is not a virtualenv).
func PythonIn(dir string) string {
	cands := []string{filepath.Join(dir, "bin", "python"), filepath.Join(dir, "bin", "python3")}
	if runtime.GOOS == "windows" {
		cands = []string{filepath.Join(dir, "Scripts", "python.exe")}
	}
	for _, p := range cands {
		if isExecutable(p) {
			return p
		}
	}
	return ""
}

// FindVenv returns the nearest virtualenv folder for start: start itself, then each parent up
// to and including root. When start is outside root only start and root are checked. "" if none.
func FindVenv(start, root string) string {
	for _, dir := range walkUp(start, root) {
		for _, name := range venvNames {
			v := filepath.Join(dir, name)
			if PythonIn(v) != "" {
				return v
			}
		}
	}
	return ""
}

// ProjectPython returns the interpreter that code in start runs with by default: the nearest
// virtualenv, else a Poetry environment kept outside the project, else the pyenv version the
// project pins, else "" (the caller falls back to python3 on PATH).
func ProjectPython(start, root string) string {
	if v := FindVenv(start, root); v != "" {
		return PythonIn(v)
	}
	home, _ := os.UserHomeDir()
	for _, dir := range walkUp(start, root) {
		if p := poetryPython(dir, home); p != "" {
			return p
		}
	}
	for _, dir := range walkUp(start, root) {
		if p := pyenvPython(dir, home); p != "" {
			return p
		}
	}
	return ""
}

// Detect lists the interpreters worth offering for start, best first: every virtualenv from
// start up to root, Poetry environments, the pinned pyenv version, then system Pythons.
func Detect(start, root string) []Interpreter {
	home, _ := os.UserHomeDir()
	var out []Interpreter
	seen := map[string]bool{}
	add := func(it Interpreter) {
		if it.Path == "" {
			return
		}
		key := it.Path
		if real, err := filepath.EvalSymlinks(it.Path); err == nil && it.Kind == "system" {
			key = real
		}
		if seen[key] || seen[it.Path] {
			return
		}
		seen[key], seen[it.Path] = true, true
		out = append(out, it)
	}
	dirs := walkUp(start, root)
	for _, dir := range dirs {
		for _, name := range venvNames {
			v := filepath.Join(dir, name)
			if py := PythonIn(v); py != "" {
				add(Interpreter{Path: py, Kind: "venv", Version: venvVersion(v), Dir: dir})
			}
		}
	}
	for _, dir := range dirs {
		if py := poetryPython(dir, home); py != "" {
			add(Interpreter{Path: py, Kind: "poetry", Version: venvVersion(filepath.Dir(filepath.Dir(py))), Dir: dir})
		}
	}
	for _, dir := range dirs {
		if py := pyenvPython(dir, home); py != "" {
			add(Interpreter{Path: py, Kind: "pyenv", Version: pinnedVersion(dir), Dir: dir})
		}
	}
	for _, name := range []string{"python3", "python"} {
		for _, d := range tools.AugmentedPATHDirs() {
			if p := filepath.Join(d, name); isExecutable(p) {
				add(Interpreter{Path: p, Kind: "system"})
			}
		}
	}
	return out
}

// walkUp returns start, its parents up to root (inclusive). Outside root: start, root.
func walkUp(start, root string) []string {
	if start == "" {
		start = root
	}
	if start == "" {
		return nil
	}
	start = filepath.Clean(start)
	if root == "" {
		return []string{start}
	}
	root = filepath.Clean(root)
	if !within(start, root) {
		return []string{start, root}
	}
	var dirs []string
	for dir := start; ; {
		dirs = append(dirs, dir)
		if dir == root {
			return dirs
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dirs
		}
		dir = parent
	}
}

func within(path, dir string) bool {
	if path == dir {
		return true
	}
	return strings.HasPrefix(path, strings.TrimRight(dir, string(filepath.Separator))+string(filepath.Separator))
}

func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0)
}

// venvVersion reads the Python version from pyvenv.cfg without running anything.
func venvVersion(venv string) string {
	f, err := os.Open(filepath.Join(venv, "pyvenv.cfg"))
	if err != nil {
		return ""
	}
	defer f.Close()
	var version string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "version_info":
			return strings.TrimSpace(v)
		case "version":
			version = strings.TrimSpace(v)
		}
	}
	return version
}

// --- Poetry ---------------------------------------------------------------------------------

var (
	tomlSection  = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*$`)
	tomlName     = regexp.MustCompile(`^\s*name\s*=\s*["']([^"']+)["']`)
	nameRuns     = regexp.MustCompile(`[-_.]+`)
	poetryUnsafe = regexp.MustCompile("[ $`!*@\"\\\\\r\n\t]")
)

// poetryProjectName returns the package name of a Poetry project in dir ("" if dir is not one).
func poetryProjectName(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, "poetry.lock")); err != nil {
		data, err := os.ReadFile(filepath.Join(dir, "pyproject.toml"))
		if err != nil || !strings.Contains(string(data), "[tool.poetry") {
			return ""
		}
	}
	f, err := os.Open(filepath.Join(dir, "pyproject.toml"))
	if err != nil {
		return ""
	}
	defer f.Close()
	var section, toolPoetry, project string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if m := tomlSection.FindStringSubmatch(line); m != nil {
			section = strings.TrimSpace(m[1])
			continue
		}
		if m := tomlName.FindStringSubmatch(line); m != nil {
			switch section {
			case "tool.poetry":
				toolPoetry = m[1]
			case "project":
				project = m[1]
			}
		}
	}
	if toolPoetry != "" {
		return toolPoetry
	}
	return project
}

// poetryEnvPrefix is the folder name prefix Poetry gives the environment of the project in dir
// named name: "<canonical name>-<first 8 chars of urlsafe base64 sha256(dir)>-py".
func poetryEnvPrefix(name, dir string) string {
	canon := strings.ToLower(nameRuns.ReplaceAllString(name, "-"))
	safe := poetryUnsafe.ReplaceAllString(canon, "_")
	if len(safe) > 42 {
		safe = safe[:42]
	}
	sum := sha256.Sum256([]byte(dir))
	return safe + "-" + base64.URLEncoding.EncodeToString(sum[:])[:8] + "-py"
}

// poetryCacheDirs are where Poetry keeps environments created outside projects.
func poetryCacheDirs(home string) []string {
	var dirs []string
	if d := os.Getenv("POETRY_VIRTUALENVS_PATH"); d != "" {
		dirs = append(dirs, d)
	}
	if d := os.Getenv("POETRY_CACHE_DIR"); d != "" {
		dirs = append(dirs, filepath.Join(d, "virtualenvs"))
	}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, "Library", "Caches", "pypoetry", "virtualenvs"),
			filepath.Join(home, ".cache", "pypoetry", "virtualenvs"),
		)
	}
	return dirs
}

// poetryPython finds the Poetry environment of the project in dir, newest Python first.
func poetryPython(dir, home string) string {
	name := poetryProjectName(dir)
	if name == "" {
		return ""
	}
	cands := []string{dir}
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dir {
		cands = append(cands, real)
	}
	for _, cache := range poetryCacheDirs(home) {
		entries, err := os.ReadDir(cache)
		if err != nil {
			continue
		}
		for _, d := range cands {
			prefix := poetryEnvPrefix(name, d)
			var matches []string
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), prefix) {
					matches = append(matches, e.Name())
				}
			}
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, m := range matches {
				if py := PythonIn(filepath.Join(cache, m)); py != "" {
					return py
				}
			}
		}
	}
	return ""
}

// --- pyenv ----------------------------------------------------------------------------------

// pinnedVersion reads dir/.python-version ("" if missing).
func pinnedVersion(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, ".python-version"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return line
		}
	}
	return ""
}

// pyenvPython returns the pyenv build pinned by dir/.python-version, if installed.
func pyenvPython(dir, home string) string {
	v := pinnedVersion(dir)
	if v == "" || strings.ContainsAny(v, `/\`) || v == "system" {
		return ""
	}
	root := os.Getenv("PYENV_ROOT")
	if root == "" {
		if home == "" {
			return ""
		}
		root = filepath.Join(home, ".pyenv")
	}
	return PythonIn(filepath.Join(root, "versions", v))
}
