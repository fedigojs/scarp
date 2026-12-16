package testrunner

import (
	"path/filepath"
	"reflect"
	"testing"
)

func relatedByFile(t *testing.T, root string, changed, tests []string) map[string][]string {
	t.Helper()
	abs := func(list []string) []string {
		out := make([]string, len(list))
		for i, p := range list {
			out[i] = filepath.Join(root, filepath.FromSlash(p))
		}
		return out
	}
	got := map[string][]string{}
	for _, r := range relatedTests(root, abs(changed), abs(tests)) {
		rel, _ := filepath.Rel(root, r.File)
		got[filepath.ToSlash(rel)] = r.Reasons
	}
	return got
}

// A Django backend: apps with apps.py, tests both under tests/<app>/ and inside the app.
func TestRelatedTestsDjangoBackend(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"backend/manage.py":                      "",
		"backend/access/__init__.py":             "",
		"backend/access/apps.py":                 "",
		"backend/access/models.py":               "",
		"backend/access/services/__init__.py":    "",
		"backend/access/services/grants.py":      "",
		"backend/budget/__init__.py":             "",
		"backend/budget/apps.py":                 "",
		"backend/budget/models.py":               "",
		"backend/budget/tests/__init__.py":       "",
		"backend/budget/tests/test_models.py":    "from ..models import Budget\n",
		"backend/budget/tests/test_report.py":    "from access.services.grants import grant\n",
		"backend/tests/conftest.py":              "",
		"backend/tests/access/test_admin.py":     "import os\n",
		"backend/tests/access/test_models.py":    "",
		"backend/tests/access/test_grants.py":    "from access.services import (\n    grants,\n    other as x,\n)\n",
		"backend/tests/assets/test_api.py":       "from budget import models\n",
		"backend/tests/assets/test_unrelated.py": "",
	})
	tests := []string{
		"backend/budget/tests/test_models.py",
		"backend/budget/tests/test_report.py",
		"backend/tests/access/test_admin.py",
		"backend/tests/access/test_models.py",
		"backend/tests/access/test_grants.py",
		"backend/tests/assets/test_api.py",
		"backend/tests/assets/test_unrelated.py",
	}

	got := relatedByFile(t, root, []string{"backend/access/services/grants.py"}, tests)
	want := map[string][]string{
		"backend/budget/tests/test_report.py": {"imports access.services.grants"},
		"backend/tests/access/test_admin.py":  {"app access"},
		"backend/tests/access/test_models.py": {"app access"},
		"backend/tests/access/test_grants.py": {"imports access.services.grants", "app access", "named after grants.py"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("grants.py changed:\n got %v\nwant %v", got, want)
	}

	// models.py of budget: the relative import, the `from budget import models` form, and the
	// app; test_models.py of access is named after models.py but lives in another app.
	got = relatedByFile(t, root, []string{"backend/budget/models.py"}, tests)
	want = map[string][]string{
		"backend/budget/tests/test_models.py": {"imports budget.models", "app budget", "named after models.py"},
		"backend/budget/tests/test_report.py": {"app budget"},
		"backend/tests/assets/test_api.py":    {"imports budget.models"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("budget/models.py changed:\n got %v\nwant %v", got, want)
	}

	// A conftest affects the tests below it only; a changed test is related to itself.
	got = relatedByFile(t, root, []string{"backend/tests/conftest.py", "backend/budget/tests/test_report.py"}, tests)
	if len(got) != 6 || got["backend/budget/tests/test_report.py"][0] != "changed" ||
		got["backend/tests/assets/test_unrelated.py"][0] != "conftest backend/tests/conftest.py" {
		t.Fatalf("conftest + changed test: %v", got)
	}
	if _, ok := got["backend/budget/tests/test_models.py"]; ok {
		t.Fatalf("a conftest must not reach tests outside its folder: %v", got)
	}
}

func TestRelatedTestsJSGoAndOutsideFiles(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"web/package.json":             "{}",
		"web/src/lib/tree.ts":          "",
		"web/src/lib/ui/Button.svelte": "",
		"web/tests/tree.test.ts":       "import { build } from \"../src/lib/tree.js\";\n",
		"web/tests/button.test.ts":     "vi.mock('../src/lib/ui/Button.svelte')\n",
		"web/tests/other.test.ts":      "import x from 'tree';\n",
		"svc/go.mod":                   "module svc\n",
		"svc/pkg/a.go":                 "package pkg\n",
		"svc/pkg/a_test.go":            "package pkg\n",
		"svc/other/b_test.go":          "package other\n",
	})
	tests := []string{"web/tests/tree.test.ts", "web/tests/button.test.ts", "web/tests/other.test.ts",
		"svc/pkg/a_test.go", "svc/other/b_test.go"}
	got := relatedByFile(t, root, []string{"web/src/lib/tree.ts", "web/src/lib/ui/Button.svelte", "svc/pkg/a.go", "../elsewhere/x.go"}, tests)
	want := map[string][]string{
		"web/tests/tree.test.ts":   {"imports tree.ts", "named after tree.ts"},
		"web/tests/button.test.ts": {"imports Button.svelte"},
		"svc/pkg/a_test.go":        {"same package"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("\n got %v\nwant %v", got, want)
	}
}

func TestPyImportsResolveRelativeForms(t *testing.T) {
	dir := "/p"
	got := pyImports(dir, "/p/app/tests/test_x.py",
		"from . import helpers\nfrom ..models import A, B as C\nimport app.views, os.path as op\nfrom ... import too_far\n")
	want := []string{"app.tests", "app.tests.helpers", "app.models", "app.models.A", "app.models.B",
		"too_far", "app.views", "os.path"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("\n got %v\nwant %v", got, want)
	}
}
