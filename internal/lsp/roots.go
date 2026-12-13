package lsp

// Server roots: in a repository that holds several projects (each with its own
// pyproject.toml and .venv, say) a server runs once per sub-project, rooted at
// the nearest folder that has one of the server's root markers.

import (
	"os"
	"path/filepath"
	"strings"
)

// pythonRootMarkers mark the folder a Python server should treat as its project.
var pythonRootMarkers = []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "Pipfile", ".venv", "venv"}

// isWithin reports whether path is dir or inside it.
func isWithin(path, dir string) bool {
	if path == dir {
		return true
	}
	return strings.HasPrefix(path, strings.TrimRight(dir, string(filepath.Separator))+string(filepath.Separator))
}

// serverRootFor returns the folder a server with markers runs in for filePath:
// the nearest ancestor inside workspaceRoot that holds a marker, else workspaceRoot.
func serverRootFor(workspaceRoot, filePath string, markers []string) string {
	if len(markers) == 0 || filePath == "" || workspaceRoot == "" || strings.HasPrefix(workspaceRoot, "ssh://") {
		return workspaceRoot
	}
	root := filepath.Clean(workspaceRoot)
	dir := filepath.Dir(filepath.Clean(filePath))
	if !isWithin(dir, root) {
		return workspaceRoot
	}
	for {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
				if dir == root {
					return workspaceRoot
				}
				return dir
			}
		}
		if dir == root {
			return workspaceRoot
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return workspaceRoot
		}
		dir = parent
	}
}

// findVenv returns the virtualenv folder of serverRoot (or of workspaceRoot), "" if none.
func findVenv(serverRoot, workspaceRoot string) string {
	for _, base := range []string{serverRoot, workspaceRoot} {
		if base == "" {
			continue
		}
		for _, name := range []string{".venv", "venv", "env"} {
			dir := filepath.Join(base, name)
			if isExecutable(filepath.Join(dir, "bin", "python")) {
				return dir
			}
		}
	}
	return ""
}

func handlesPython(srv resolvedServer) bool {
	for _, l := range srv.Languages {
		if l == "python" {
			return true
		}
	}
	return false
}

// withPythonEnv points a Python server at the project's virtualenv: the venv's
// bin first on PATH, VIRTUAL_ENV, and python.pythonPath in its settings unless
// the user set their own.
func withPythonEnv(env map[string]string, settings any, venv string) (map[string]string, any) {
	out := make(map[string]string, len(env)+2)
	for k, v := range env {
		out[k] = v
	}
	if _, ok := out["VIRTUAL_ENV"]; !ok {
		out["VIRTUAL_ENV"] = venv
	}
	if _, ok := out["PATH"]; !ok {
		out["PATH"] = filepath.Join(venv, "bin") + string(os.PathListSeparator) + "$PATH"
	}
	pythonPath := filepath.Join(venv, "bin", "python")
	switch s := settings.(type) {
	case nil:
		settings = map[string]any{"python": map[string]any{"pythonPath": pythonPath}}
	case map[string]any:
		py, _ := s["python"].(map[string]any)
		if py == nil || py["pythonPath"] == nil {
			merged := make(map[string]any, len(s)+1)
			for k, v := range s {
				merged[k] = v
			}
			next := map[string]any{"pythonPath": pythonPath}
			for k, v := range py {
				next[k] = v
			}
			merged["python"] = next
			settings = merged
		}
	}
	return out, settings
}
