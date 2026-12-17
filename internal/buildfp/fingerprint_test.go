package buildfp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fingerprint decides whether a release may be applied to a running app without a restart.
// A backend change it misses pairs a new UI with Go code it was not built for; these tests pin
// what must and must not change it.

const lockWith = `{"packages":{"node_modules/@wailsio/runtime":{"version":"%s"},"node_modules/left-pad":{"version":"%s"}}}`

func writeRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func baseRepo() map[string]string {
	return map[string]string{
		"main.go":                       "package main\n",
		"go.mod":                        "module scarp\n",
		"internal/git/git.go":           "package git\n",
		"internal/git/git_test.go":      "package git\n",
		"internal/git/testdata/a.txt":   "fixture\n",
		"frontend/src/App.svelte":       "<main/>\n",
		"frontend/bindings/x.ts":        "export {}\n",
		"frontend/package-lock.json":    strings.ReplaceAll(strings.Replace(lockWith, "%s", "3.1.0", 1), "%s", "1.0.0"),
		"docs/FEATURES.md":              "# Features\n",
		"README.md":                     "# Scarp\n",
		"VERSION":                       "1.12.3\n",
		"build/darwin/Info.plist":       "<string>1.12.3</string>\n",
		".github/workflows/ci.yml":      "name: CI\n",
		".github/workflows/release.yml": "name: Release\n",
	}
}

func fingerprint(t *testing.T, files map[string]string) string {
	t.Helper()
	root := writeRepo(t, files)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	fp, err := Compute(root, names)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	return fp
}

func TestFingerprintIgnoresWhatIsNotInTheBinary(t *testing.T) {
	want := fingerprint(t, baseRepo())
	for name, body := range map[string]string{
		"frontend/src/App.svelte":     "<main>new</main>\n",
		"frontend/bindings/x.ts":      "export const x = 1\n",
		"docs/FEATURES.md":            "# Features\n- more\n",
		"README.md":                   "# Scarp!\n",
		"VERSION":                     "1.12.4\n",
		"build/darwin/Info.plist":     "<string>1.12.4</string>\n",
		"internal/git/git_test.go":    "package git\n// more\n",
		"internal/git/testdata/a.txt": "changed\n",
		".github/workflows/ci.yml":    "name: CI2\n",
		// Other npm packages are bundled into the frontend, not the binary.
		"frontend/package-lock.json": strings.ReplaceAll(strings.Replace(lockWith, "%s", "3.1.0", 1), "%s", "2.0.0"),
	} {
		files := baseRepo()
		files[name] = body
		if got := fingerprint(t, files); got != want {
			t.Errorf("changing %s changed the fingerprint", name)
		}
	}
}

func TestFingerprintChangesWithTheBackend(t *testing.T) {
	base := fingerprint(t, baseRepo())
	for name, body := range map[string]string{
		"internal/git/git.go":           "package git\nfunc X() {}\n",
		"main.go":                       "package main\n// changed\n",
		"go.mod":                        "module scarp\ngo 1.27\n",
		".github/workflows/release.yml": "name: Release v2\n",
		// The JS half of the Wails runtime must match the Go half in the binary.
		"frontend/package-lock.json": strings.ReplaceAll(strings.Replace(lockWith, "%s", "3.2.0", 1), "%s", "1.0.0"),
	} {
		files := baseRepo()
		files[name] = body
		if got := fingerprint(t, files); got == base {
			t.Errorf("changing %s did not change the fingerprint", name)
		}
	}

	// A new Go file counts too, not only edits of known ones.
	files := baseRepo()
	files["internal/git/extra.go"] = "package git\n"
	if fingerprint(t, files) == base {
		t.Error("adding a Go file did not change the fingerprint")
	}
}

func TestFingerprintNeedsTheWailsRuntimeVersion(t *testing.T) {
	files := baseRepo()
	files["frontend/package-lock.json"] = `{"packages":{}}`
	root := writeRepo(t, files)
	if _, err := Compute(root, []string{"main.go", "frontend/package-lock.json"}); err == nil {
		t.Fatal("a lock file without @wailsio/runtime must fail the release build, not give a fingerprint")
	}
}
