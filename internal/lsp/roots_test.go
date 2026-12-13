package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func touch(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), mode); err != nil {
		t.Fatal(err)
	}
}

func TestServerRootForMonorepo(t *testing.T) {
	root := t.TempDir()
	touch(t, filepath.Join(root, "backend", "pyproject.toml"), 0o644)
	touch(t, filepath.Join(root, "backend", "src", "app", "x.py"), 0o644)
	touch(t, filepath.Join(root, "tools", "y.py"), 0o644)

	if got := serverRootFor(root, filepath.Join(root, "backend", "src", "app", "x.py"), pythonRootMarkers); got != filepath.Join(root, "backend") {
		t.Fatalf("sub-project root = %q", got)
	}
	if got := serverRootFor(root, filepath.Join(root, "tools", "y.py"), pythonRootMarkers); got != root {
		t.Fatalf("file outside sub-projects should use the project root, got %q", got)
	}
	if got := serverRootFor(root, "/elsewhere/z.py", pythonRootMarkers); got != root {
		t.Fatalf("file outside the project should use the project root, got %q", got)
	}
	if got := serverRootFor(root, filepath.Join(root, "backend", "x.py"), nil); got != root {
		t.Fatalf("no markers = project root, got %q", got)
	}
}

func TestPythonVenvSettings(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "backend")
	touch(t, filepath.Join(sub, ".venv", "bin", "python"), 0o755)
	venv := findVenv(sub, root)
	if venv != filepath.Join(sub, ".venv") {
		t.Fatalf("venv = %q", venv)
	}
	env, settings := withPythonEnv(nil, map[string]any{"python": map[string]any{"analysis": map[string]any{"x": 1}}}, venv)
	py := settings.(map[string]any)["python"].(map[string]any)
	if py["pythonPath"] != filepath.Join(venv, "bin", "python") || py["analysis"] == nil {
		t.Fatalf("settings = %#v", settings)
	}
	if env["VIRTUAL_ENV"] != venv {
		t.Fatalf("env = %#v", env)
	}
	_, kept := withPythonEnv(nil, map[string]any{"python": map[string]any{"pythonPath": "/usr/bin/python3"}}, venv)
	if kept.(map[string]any)["python"].(map[string]any)["pythonPath"] != "/usr/bin/python3" {
		t.Fatal("a pythonPath set by the user must win")
	}
}

func TestGetClientPicksDeepestServerRoot(t *testing.T) {
	s := NewService()
	root := "/ws"
	top := &client{workspaceRoot: root, serverRoot: root, languages: []string{"python"}}
	sub := &client{workspaceRoot: root, serverRoot: "/ws/backend", languages: []string{"python"}}
	s.clients[clientKey(root, "python")] = top
	s.clients[clientKey("/ws/backend", "python")] = sub
	if got := s.getClient(root, "python", "/ws/backend/src/a.py"); got != sub {
		t.Fatal("file in a sub-project should go to its server")
	}
	if got := s.getClient(root, "python", "/ws/tools/b.py"); got != top {
		t.Fatal("other files should go to the project server")
	}
	if !keyMatches(clientKey("/ws/backend", "python"), root, "python") || keyMatches(clientKey("/other", "python"), root, "") {
		t.Fatal("keyMatches")
	}
}

func TestEnsureServerRunsPerSubProject(t *testing.T) {
	cfg := strings.Replace(mockServerConfig(t, "ok"), `"id":"mock"`, `"id":"mock","rootMarkers":["mock.toml"]`, 1)
	s := newTestService(t, cfg, true)
	root := t.TempDir()
	touch(t, filepath.Join(root, "a", "mock.toml"), 0o644)
	touch(t, filepath.Join(root, "b", "mock.toml"), 0o644)
	stA := s.EnsureServer(root, "mocklang", filepath.Join(root, "a", "x.mock"))
	stB := s.EnsureServer(root, "mocklang", filepath.Join(root, "b", "y.mock"))
	if !stA.Running || !stB.Running || stA.ServerRoot == stB.ServerRoot {
		t.Fatalf("a=%+v b=%+v", stA, stB)
	}
	if got := s.ListServers(root); func() int {
		for _, e := range got.Servers {
			if e.Config.ID == "mock" {
				return len(e.Runtime.Roots)
			}
		}
		return 0
	}() != 2 {
		t.Fatal("list should show both sub-project servers")
	}
	s.RestartServer(root, "mock")
	if s.getClient(root, "mocklang", "") != nil {
		t.Fatal("restart should stop every sub-project server")
	}
}
