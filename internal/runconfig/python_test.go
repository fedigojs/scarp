package runconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

// fakeVenv makes dir/.venv whose python prints its arguments and VIRTUAL_ENV, one per line.
func fakeVenv(t *testing.T, dir string) string {
	t.Helper()
	py := filepath.Join(dir, ".venv", "bin", "python")
	writeFile(t, py, "#!/bin/sh\nfor a in \"$@\"; do echo \"arg:$a\"; done\necho \"venv:$VIRTUAL_ENV\"\necho \"pwd:$(pwd)\"\n", 0o755)
	writeFile(t, filepath.Join(dir, ".venv", "pyvenv.cfg"), "version_info = 3.13.6\n", 0o644)
	return py
}

// runResolved runs a resolved configuration the way the terminal does (shell -c, cwd, env).
func runResolved(t *testing.T, r *ResolvedRun) string {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", r.Command)
	cmd.Dir = r.Cwd
	cmd.Env = os.Environ()
	for k, v := range r.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run %q: %v\n%s", r.Command, err, out)
	}
	return string(out)
}

// The layout that failed with `uv run`: pyproject.toml without [project], .venv at the
// repository root, manage.py in src/. A Django configuration must run the root .venv's python
// from src/ with the virtualenv activated.
func TestPythonDjangoUsesNearestVenvAboveCwd(t *testing.T) {
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	fakeVenv(t, root)
	writeFile(t, filepath.Join(root, "pyproject.toml"), "[tool.black]\nline-length = 120\n", 0o644)
	writeFile(t, filepath.Join(root, "src", "manage.py"), "", 0o644)
	writeFile(t, filepath.Join(root, ".env"), "DEBUG=1\n", 0o644)

	s := NewService()
	cfg := s.NewPython(root)
	if cfg.Python.Mode != PyDjango || cfg.Python.Script != "src/manage.py" || cfg.Cwd != "src" || cfg.EnvFile != ".env" {
		t.Fatalf("defaults: %+v %+v", cfg, cfg.Python)
	}
	if err := s.Save(root, []RunConfig{cfg}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.List(root)
	r, err := s.Resolve(root, list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, ".venv", "bin", "python") + " manage.py runserver"; r.Command != want {
		t.Fatalf("command %q, want %q", r.Command, want)
	}
	if r.Env["DEBUG"] != "1" {
		t.Fatalf("env file not loaded: %v", r.Env)
	}
	out := runResolved(t, r)
	for _, want := range []string{"arg:manage.py", "arg:runserver", "venv:" + filepath.Join(root, ".venv"), "pwd:" + filepath.Join(root, "src")} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s", want, out)
		}
	}
}

// Paths with spaces and quotes must reach Python as single arguments; Args keep shell syntax.
func TestPythonCommandQuoting(t *testing.T) {
	root := filepath.Join(t.TempDir(), "my project")
	fakeVenv(t, root)
	writeFile(t, filepath.Join(root, "tools", "it's.py"), "", 0o644)
	s := NewService()
	c := RunConfig{Name: "x", Type: TypePython, Python: &PythonOptions{Mode: PyScript, Script: "tools/it's.py", Args: `--name "a b" plain`}}
	p := s.Preview(root, c)
	if p.Error != "" {
		t.Fatal(p.Error)
	}
	out := runResolved(t, &ResolvedRun{Command: p.Command, Cwd: root})
	for _, want := range []string{"arg:tools/it's.py\n", "arg:--name\n", "arg:a b\n", "arg:plain\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %q:\n%s\ncommand: %s", want, out, p.Command)
		}
	}
}

func TestPythonModesAndErrors(t *testing.T) {
	root := t.TempDir()
	py := fakeVenv(t, root)
	s := NewService()
	cases := []struct {
		opts PythonOptions
		want string
	}{
		{PythonOptions{Mode: PyModule, Module: "celery", Args: "-A app worker"}, py + " -m celery -A app worker"},
		{PythonOptions{Mode: PyFastAPI, Module: "main:app"}, py + " -m uvicorn main:app --reload"},
		{PythonOptions{Mode: PyFastAPI, Module: "main:app", Args: "--port 9000"}, py + " -m uvicorn main:app --port 9000"},
	}
	for _, tc := range cases {
		o := tc.opts
		if p := s.Preview(root, RunConfig{Name: "x", Type: TypePython, Python: &o}); p.Command != tc.want || p.Error != "" {
			t.Errorf("%+v: got %q (%s), want %q", o, p.Command, p.Error, tc.want)
		}
	}
	// A pinned interpreter that is gone must fail loudly instead of running another Python.
	p := s.Preview(root, RunConfig{Name: "x", Type: TypePython, Python: &PythonOptions{Mode: PyModule, Module: "x", Interpreter: "old/.venv/bin/python"}})
	if !strings.Contains(p.Error, "interpreter not found") {
		t.Fatalf("missing interpreter: %+v", p)
	}
	p = s.Preview(root, RunConfig{Name: "x", Type: TypePython, Python: &PythonOptions{Mode: PyScript, Script: "nope.py"}})
	if !strings.Contains(p.Error, "script not found") {
		t.Fatalf("missing script: %+v", p)
	}
	// A module name is put on the command line unquoted, so it must not carry shell syntax.
	if err := s.Save(root, []RunConfig{{Name: "x", Type: TypePython, Python: &PythonOptions{Mode: PyModule, Module: "x; rm -rf ~"}}}); err == nil {
		t.Fatal("module with shell syntax must be rejected")
	}
	if err := s.Save(root, []RunConfig{{Name: "x", Type: TypePython, Python: &PythonOptions{Mode: PyScript, Script: "../../etc/x.py"}}}); err == nil {
		t.Fatal("script outside the project must be rejected")
	}
}

// Configurations saved before types existed (no "type") must keep running exactly as before.
func TestOldShellConfigUnchanged(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".scarp", "run.json"), `{"version":1,"configurations":[{"id":"run-1","name":"Dev","command":"npm run dev","cwd":"","env":{},"envFile":""}]}`, 0o644)
	s := NewService()
	r, err := s.Resolve(root, "run-1")
	if err != nil || r.Command != "npm run dev" || r.Cwd != root {
		t.Fatalf("%+v %v", r, err)
	}
	list, _ := s.List(root)
	if err := s.Save(root, list); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(root, ".scarp", "run.json"))
	if strings.Contains(string(data), `"type"`) || strings.Contains(string(data), `"python"`) {
		t.Fatalf("shell configs must not grow new keys:\n%s", data)
	}
}

func TestToPython(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		cmd, cwd          string
		ok                bool
		mode, script, mod string
		args              string
	}{
		{"uv run python manage.py runserver", "src", true, PyDjango, "src/manage.py", "", "runserver"},
		{"poetry run python3 -m uvicorn app.main:app --reload --port 8001", "", true, PyFastAPI, "", "app.main:app", "--reload --port 8001"},
		{"python -m celery -A proj worker", "", true, PyModule, "", "celery", "-A proj worker"},
		{"uv run 'my script.py' --x \"a b\"", "", true, PyScript, "my script.py", "", "--x 'a b'"},
		{"npm run dev", "", false, "", "", "", ""},
		{"uv run python manage.py migrate && uv run python manage.py runserver", "", false, "", "", "", ""},
		{"python -c 'print(1)'", "", false, "", "", "", ""},
		{"python ../outside.py", "", false, "", "", "", ""},
	}
	for _, tc := range cases {
		got, ok := ToPython(root, RunConfig{Name: "n", Command: tc.cmd, Cwd: tc.cwd, EnvFile: ".env"})
		if ok != tc.ok {
			t.Errorf("%q: ok=%v", tc.cmd, ok)
			continue
		}
		if !ok {
			continue
		}
		p := got.Python
		if got.Type != TypePython || got.Command != "" || got.EnvFile != ".env" || got.Cwd != tc.cwd ||
			p.Mode != tc.mode || p.Script != tc.script || p.Module != tc.mod || p.Args != tc.args || p.Interpreter != "" {
			t.Errorf("%q: %+v %+v", tc.cmd, got, p)
		}
	}
}

func TestExplain(t *testing.T) {
	shell := RunConfig{Command: "uv run python manage.py runserver"}
	py := RunConfig{Type: TypePython, Python: &PythonOptions{Mode: PyDjango}}

	uv := "\x1b[1m\x1b[31merror\x1b[0m: No `project` table found in: `/x/pyproject.toml`\r\n"
	if h := Explain(shell, uv); h == nil || h.Action != "convert-python" {
		t.Fatalf("uv error: %+v", h)
	}
	if h := Explain(py, uv); h != nil {
		t.Fatalf("a Python configuration can't be converted again: %+v", h)
	}
	if h := Explain(py, "Traceback...\nModuleNotFoundError: No module named 'django'\n"); h == nil || h.Action != "edit" || !strings.Contains(h.Message, "'django'") {
		t.Fatalf("module: %+v", h)
	}
	if h := Explain(shell, "zsh:1: command not found: uv\n"); h == nil || !strings.Contains(h.Message, "'uv'") {
		t.Fatalf("command not found: %+v", h)
	}
	if h := Explain(shell, "bash: uvx: command not found\n"); h == nil || !strings.Contains(h.Message, "'uvx'") {
		t.Fatalf("bash command not found: %+v", h)
	}
	// The last recognized error is the cause: an import error after a stale port message.
	both := "Error: That port is already in use.\n...\nModuleNotFoundError: No module named 'x'\n"
	if h := Explain(py, both); h == nil || !strings.Contains(h.Message, "'x'") {
		t.Fatalf("last error should win: %+v", h)
	}
	if h := Explain(py, "Segmentation fault\n"); h != nil {
		t.Fatalf("unknown output: %+v", h)
	}
}
