package runconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"scarp/internal/pyenv"
)

// Configuration types. "" is the original free-form shell command.
const (
	TypeShell  = "shell"
	TypePython = "python"
)

// Python run modes.
const (
	PyScript  = "script"  // python <script> <args>
	PyModule  = "module"  // python -m <module> <args>
	PyDjango  = "django"  // python <manage.py> <args, default runserver>
	PyFastAPI = "fastapi" // python -m uvicorn <app> <args, default --reload>
)

// PythonOptions describe what a Python configuration runs. The command line is built from them,
// so the interpreter can be the project's virtualenv without the user typing its path.
type PythonOptions struct {
	// Interpreter is "" for automatic (nearest virtualenv from the working directory up to the
	// project root, then Poetry / pyenv, then python3 on PATH), or a path: relative to the
	// project, absolute, or starting with ~/.
	Interpreter string `json:"interpreter"`
	Mode        string `json:"mode"`
	// Script is the file to run (script mode) or manage.py (django mode), relative to the project.
	Script string `json:"script"`
	// Module is the module for -m (module mode) or the ASGI app "main:app" (fastapi mode).
	Module string `json:"module"`
	// Args are the parameters, in shell syntax (quotes work, $VARS expand).
	Args string `json:"args"`
}

// Preview is what a configuration would run, for the dialog's "Will run" line.
type Preview struct {
	Command     string `json:"command"`
	Interpreter string `json:"interpreter"` // absolute path, or "python3" when nothing was found
	Error       string `json:"error"`
}

// isPython reports whether c is a Python configuration.
func (c RunConfig) isPython() bool { return c.Type == TypePython }

func validatePython(root string, c RunConfig) error {
	p := c.Python
	if p == nil {
		return errors.New("python settings are missing")
	}
	switch p.Mode {
	case PyScript, PyDjango:
		if strings.TrimSpace(p.Script) == "" {
			if p.Mode == PyDjango {
				return errors.New("choose the project's manage.py")
			}
			return errors.New("choose the script to run")
		}
		if _, err := insideRoot(root, p.Script); err != nil {
			return fmt.Errorf("script: %w", err)
		}
	case PyModule, PyFastAPI:
		if strings.TrimSpace(p.Module) == "" {
			if p.Mode == PyFastAPI {
				return errors.New("enter the app, e.g. main:app")
			}
			return errors.New("enter the module to run")
		}
		if strings.ContainsAny(p.Module, " \t\n;&|$`'\"") {
			return fmt.Errorf("%q is not a module name", p.Module)
		}
	default:
		return fmt.Errorf("unknown Python mode %q", p.Mode)
	}
	return nil
}

// interpreterFor resolves the interpreter of p for a run in cwd.
func interpreterFor(root, cwd string, p *PythonOptions) (string, error) {
	want := strings.TrimSpace(p.Interpreter)
	if want == "" {
		if py := pyenv.ProjectPython(cwd, root); py != "" {
			return py, nil
		}
		return "python3", nil
	}
	path := want
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, path[2:])
	} else if !filepath.IsAbs(path) {
		path = filepath.Join(root, filepath.FromSlash(path))
	}
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return "", fmt.Errorf("python interpreter not found: %s. Pick another one in Run Configurations", want)
	}
	return path, nil
}

// pythonCommand builds the command line and the extra environment of a Python configuration.
func pythonCommand(root, cwd string, c RunConfig) (string, string, map[string]string, error) {
	if err := validatePython(root, c); err != nil {
		return "", "", nil, err
	}
	p := c.Python
	py, err := interpreterFor(root, cwd, p)
	if err != nil {
		return "", "", nil, err
	}
	parts := []string{quote(py)}
	args := strings.TrimSpace(p.Args)
	switch p.Mode {
	case PyScript, PyDjango:
		abs, _ := insideRoot(root, p.Script)
		if _, err := os.Stat(abs); err != nil {
			return "", py, nil, fmt.Errorf("script not found: %s", p.Script)
		}
		rel, err := filepath.Rel(cwd, abs)
		if err != nil {
			rel = abs
		}
		parts = append(parts, quote(filepath.ToSlash(rel)))
		if p.Mode == PyDjango && args == "" {
			args = "runserver"
		}
	case PyModule:
		parts = append(parts, "-m", p.Module)
	case PyFastAPI:
		parts = append(parts, "-m", "uvicorn", p.Module)
		if args == "" {
			args = "--reload"
		}
	}
	if args != "" {
		parts = append(parts, args)
	}
	env := map[string]string{"PYTHONUNBUFFERED": "1"}
	// A virtualenv interpreter: activate it for child processes too (pip, tools the app spawns).
	if bin := filepath.Dir(py); filepath.IsAbs(py) {
		venv := filepath.Dir(bin)
		if _, err := os.Stat(filepath.Join(venv, "pyvenv.cfg")); err == nil {
			env["VIRTUAL_ENV"] = venv
			env["PATH"] = bin + string(os.PathListSeparator) + os.Getenv("PATH")
		}
	}
	return strings.Join(parts, " "), py, env, nil
}

// quote returns s as one POSIX shell word, unquoted when that is already safe.
func quote(s string) string {
	if s != "" && safeWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

var safeWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./~-]+$`)

// --- Defaults for a new Python configuration --------------------------------------------------

// skipDirs are never searched for manage.py / app entry points.
var skipDirs = map[string]bool{
	"node_modules": true, "venv": true, "env": true, "site-packages": true, "__pycache__": true,
	"dist": true, "build": true,
}

var fastAPIApp = regexp.MustCompile(`(?m)^(\w+)\s*=\s*FastAPI\(`)

// NewPython returns a Python configuration prefilled from the project: a Django project
// (manage.py) or a FastAPI app (main.py / app.py that creates FastAPI()) within a few
// levels, nearest first, else an empty script configuration.
func (s *Service) NewPython(root string) RunConfig {
	c := RunConfig{Type: TypePython, Name: "Python", Env: map[string]string{}, Python: &PythonOptions{Mode: PyScript}}
	if _, err := configPath(root); err != nil {
		return c
	}
	var manage, fastapiFile, fastapiVar string
	// Files are read through os.Root so a symlink can't point the scan outside the project.
	proot, err := os.OpenRoot(root)
	if err != nil {
		return c
	}
	defer proot.Close()
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		depth := strings.Count(rel, string(filepath.Separator))
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || skipDirs[d.Name()] || depth >= 3) {
				return filepath.SkipDir
			}
			return nil
		}
		switch d.Name() {
		case "manage.py":
			if manage == "" || depth < strings.Count(manage, "/") {
				manage = filepath.ToSlash(rel)
			}
		case "main.py", "app.py", "asgi.py":
			if fastapiFile != "" {
				return nil
			}
			if data, err := proot.ReadFile(rel); err == nil && len(data) < 1<<20 {
				if m := fastAPIApp.FindSubmatch(data); m != nil {
					fastapiFile, fastapiVar = filepath.ToSlash(rel), string(m[1])
				}
			}
		}
		return nil
	})
	switch {
	case manage != "":
		c.Name = "Django server"
		c.Python.Mode = PyDjango
		c.Python.Script = manage
		c.Cwd = dirOf(manage)
	case fastapiFile != "":
		c.Name = "FastAPI server"
		c.Python.Mode = PyFastAPI
		c.Cwd = dirOf(fastapiFile)
		c.Python.Module = strings.TrimSuffix(filepath.Base(fastapiFile), ".py") + ":" + fastapiVar
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(c.Cwd), ".env")); err == nil {
		c.EnvFile = joinRel(c.Cwd, ".env")
	} else if _, err := os.Stat(filepath.Join(root, ".env")); err == nil {
		c.EnvFile = ".env"
	}
	return c
}

func dirOf(rel string) string {
	d := filepath.ToSlash(filepath.Dir(rel))
	if d == "." {
		return ""
	}
	return d
}

func joinRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// --- Converting a shell command to a Python configuration -------------------------------------

// runnerPrefixes start commands that only pick an environment and then run Python.
var runnerPrefixes = [][]string{{"uv", "run"}, {"poetry", "run"}, {"pipenv", "run"}, {"pdm", "run"}, {"hatch", "run"}, {"rye", "run"}}

var pythonExe = regexp.MustCompile(`^python(3(\.\d+)?)?$`)

// ToPython turns a shell configuration like "uv run python manage.py runserver" into the
// equivalent Python configuration (automatic interpreter). ok is false when the command does
// more than start Python (pipes, &&, variables…) and has to stay a shell command.
func ToPython(root string, c RunConfig) (RunConfig, bool) {
	if c.isPython() {
		return c, false
	}
	words, ok := splitWords(c.Command)
	if !ok || len(words) == 0 {
		return c, false
	}
	for _, pre := range runnerPrefixes {
		if len(words) > len(pre) && words[0] == pre[0] && words[1] == pre[1] {
			words = words[len(pre):]
			break
		}
	}
	if len(words) > 0 && pythonExe.MatchString(words[0]) {
		words = words[1:]
	}
	if len(words) == 0 || strings.HasPrefix(words[0], "-") && words[0] != "-m" {
		return c, false
	}
	out := c
	out.Type = TypePython
	out.Command = ""
	opts := &PythonOptions{}
	rest := func(from int) string {
		var q []string
		for _, w := range words[from:] {
			q = append(q, quote(w))
		}
		return strings.Join(q, " ")
	}
	switch {
	case words[0] == "-m":
		if len(words) < 2 {
			return c, false
		}
		opts.Mode, opts.Module, opts.Args = PyModule, words[1], rest(2)
		if words[1] == "uvicorn" && len(words) >= 3 && !strings.HasPrefix(words[2], "-") {
			opts.Mode, opts.Module, opts.Args = PyFastAPI, words[2], rest(3)
		}
	case strings.HasSuffix(words[0], ".py"):
		cwdAbs, err := insideRoot(root, c.Cwd)
		if err != nil {
			return c, false
		}
		script := filepath.Join(cwdAbs, filepath.FromSlash(words[0]))
		rel, err := filepath.Rel(root, script)
		if err != nil || strings.HasPrefix(rel, "..") {
			return c, false
		}
		opts.Mode, opts.Script, opts.Args = PyScript, filepath.ToSlash(rel), rest(1)
		if filepath.Base(words[0]) == "manage.py" {
			opts.Mode = PyDjango
		}
	default:
		return c, false
	}
	out.Python = opts
	return out, true
}

// splitWords splits a simple command line into words, honoring quotes. ok is false for
// anything a shell would treat specially (operators, variables, globs, subshells).
func splitWords(cmd string) ([]string, bool) {
	var words []string
	var cur strings.Builder
	inWord := false
	var q rune
	for _, r := range cmd {
		switch {
		case q != 0:
			if r == q {
				q = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			q, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case strings.ContainsRune("|&;<>()$`\\*?\n", r):
			return nil, false
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if q != 0 {
		return nil, false
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, true
}
