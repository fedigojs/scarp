//go:build windows

package lsp

import (
	"path/filepath"
	"strings"
	"testing"
)

// A Windows virtualenv keeps python.exe in Scripts\, not bin/.
func TestPythonVenvSettingsWindows(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "backend")
	touch(t, filepath.Join(sub, ".venv", "Scripts", "python.exe"), 0o755)
	venv := findVenv(sub, root)
	if venv != filepath.Join(sub, ".venv") {
		t.Fatalf("venv = %q", venv)
	}
	env, settings := withPythonEnv(nil, nil, venv)
	want := filepath.Join(venv, "Scripts", "python.exe")
	if got := settings.(map[string]any)["python"].(map[string]any)["pythonPath"]; got != want {
		t.Fatalf("pythonPath = %v, want %s", got, want)
	}
	if !strings.HasPrefix(env["PATH"], filepath.Join(venv, "Scripts")+";") {
		t.Fatalf("PATH = %q, want the venv's Scripts folder first", env["PATH"])
	}
}
