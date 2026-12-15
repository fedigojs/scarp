package testrunner

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if strings.Contains(rel, "bin/") {
			mode = 0o755
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
}

// quietService records events instead of emitting them to a (missing) Wails app.
func quietService() (*Service, *[]TestEvent) {
	var mu sync.Mutex
	var evs []TestEvent
	s := NewService()
	s.emitEvt = func(ev TestEvent) {
		mu.Lock()
		evs = append(evs, ev)
		mu.Unlock()
	}
	return s, &evs
}

func caseByID(sum *TestRunSummary, id string) *TestCaseResult {
	for i := range sum.Cases {
		if sum.Cases[i].ID == id {
			return &sum.Cases[i]
		}
	}
	return nil
}

func TestDiscoverFileTestsGoAndPython(t *testing.T) {
	svc := NewService()

	goSrc := "package foo\nimport \"testing\"\nfunc TestAlpha(t *testing.T) {}\nfunc helper() {}\nfunc TestBeta(t *testing.T) {}\nfunc Testify() {}\n"
	goItems := svc.DiscoverFileTests("/tmp/foo_test.go", "go", goSrc)
	if len(goItems) != 2 || goItems[0].Name != "TestAlpha" || goItems[0].Line != 3 || goItems[1].Name != "TestBeta" {
		t.Fatalf("unexpected go tests: %+v", goItems)
	}

	pySrc := "class TestCart:\n    def test_add(self):\n        pass\n    async def test_remove(self):\n        pass\n\ndef test_standalone():\n    def test_inner():\n        pass\n    assert True\n"
	pyItems := svc.DiscoverFileTests("/tmp/test_cart.py", "python", pySrc)
	if len(pyItems) != 4 {
		t.Fatalf("expected 4 python test items (1 class + 3 funcs), got %+v", pyItems)
	}
	if pyItems[1].Suite != "TestCart" || pyItems[1].Name != "test_add" {
		t.Fatalf("unexpected method item: %+v", pyItems[1])
	}
	if pyItems[3].Suite != "" || pyItems[3].Name != "test_standalone" {
		t.Fatalf("unexpected standalone item: %+v", pyItems[3])
	}
}

// A monorepo: every test lands in the sub-project that owns it, and dependency folders
// (node_modules, virtualenvs under any name, Rust target/) are never scanned.
func TestDiscoverProjectMonorepo(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"Cargo.toml":                       "[workspace]\nmembers = [\"crates/core\"]\n",
		"crates/core/Cargo.toml":           "[package]\nname = \"core\"\n",
		"crates/core/src/lib.rs":           "pub mod net;\n#[cfg(test)]\nmod tests {\n    #[test]\n    fn adds() {}\n}\n",
		"crates/core/src/net/http.rs":      "#[cfg(test)]\nmod tests {\n    use super::*;\n\n    #[tokio::test]\n    async fn parses() {}\n}\n",
		"crates/core/tests/api.rs":         "#[test]\nfn adds() {}\n",
		"crates/core/target/debug/x.rs":    "#[test]\nfn built() {}\n",
		"services/api/go.mod":              "module example.com/api\n\ngo 1.22\n",
		"services/api/handler_test.go":     "package api\nfunc TestHandler(t *testing.T) {}\n",
		"services/api/testdata/x_test.go":  "package x\nfunc TestFixture(t *testing.T) {}\n",
		"backend/pyproject.toml":           "[project]\nname='b'\n",
		"backend/manage.py":                "",
		"backend/.venv/bin/python":         "#!/bin/sh\n",
		"backend/.venv/bin/pytest":         "#!/bin/sh\n",
		"backend/.venv/lib/site/test_x.py": "def test_vendored(): pass\n",
		"backend/pyenv-3/pyvenv.cfg":       "home = /usr\n",
		"backend/pyenv-3/lib/test_y.py":    "def test_vendored(): pass\n",
		"backend/shop/tests/test_cart.py":  "class TestCart:\n    def test_add(self):\n        pass\n",
		"web/package.json":                 `{"devDependencies": {"vitest": "^3"}}`,
		"web/node_modules/dep/a.test.js":   "it('vendored', () => {})\n",
		"web/src/a.test.ts":                "describe('outer', () => {\n  describe('inner', () => {\n    it('works', () => {})\n  })\n  it('after', () => {})\n})\n",
	})
	got, err := discoverProject(root)
	if err != nil {
		t.Fatal(err)
	}
	var projects []string
	for _, p := range got.Projects {
		projects = append(projects, p.ID+"="+p.Runner)
	}
	want := []string{"python:backend=pytest", "rust:crates/core=cargo test", "go:services/api=go test", "js:web=vitest"}
	sort.Strings(projects)
	sort.Strings(want)
	if strings.Join(projects, ",") != strings.Join(want, ",") {
		t.Fatalf("projects = %v, want %v", projects, want)
	}
	ids := map[string]TestItem{}
	for _, it := range got.Items {
		ids[it.ID] = it
	}
	core := filepath.Join(root, "crates/core")
	expect := map[string]string{
		filepath.Join(root, "services/api") + "::TestHandler":                           "go:services/api",
		filepath.Join(root, "backend/shop/tests/test_cart.py") + "::TestCart::test_add": "python:backend",
		filepath.Join(root, "web/src/a.test.ts") + "::outer > inner > works":            "js:web",
		filepath.Join(root, "web/src/a.test.ts") + "::outer > after":                    "js:web",
		rustTestID(core, "lib", "tests::adds"):                                          "rust:crates/core",
		rustTestID(core, "lib", "net::http::tests::parses"):                             "rust:crates/core",
		rustTestID(core, "test:api", "adds"):                                            "rust:crates/core",
	}
	for id, proj := range expect {
		it, ok := ids[id]
		if !ok {
			t.Errorf("missing %s", id)
			continue
		}
		if it.ProjectID != proj {
			t.Errorf("%s in %s, want %s", id, it.ProjectID, proj)
		}
	}
	if len(got.Items) != len(expect) {
		t.Fatalf("found %d tests, want %d (vendored or generated files scanned?): %v", len(got.Items), len(expect), ids)
	}
}

// Regression: go test ran from the repository root, so a test in a nested module failed with
// "directory outside main module". It must run from the module, and -run must not also pick
// TestAddAll when TestAdd was asked for.
func TestRunGoTestsInNestedModule(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"README.md":        "monorepo\n",
		"svc/go.mod":       "module example.com/svc\n\ngo 1.22\n",
		"svc/calc/calc.go": "package calc\n\nfunc Add(a, b int) int { return a + b }\n",
		"svc/calc/calc_test.go": `package calc

import "testing"

func TestAdd(t *testing.T) {
	t.Run("small", func(t *testing.T) {
		if Add(1, 2) != 3 {
			t.Fatal("bad")
		}
	})
}

func TestAddAll(t *testing.T) { t.Fatal("must not run") }
`,
	})
	file := filepath.Join(root, "svc/calc/calc_test.go")
	svc, _ := quietService()
	sum, err := svc.RunTests(TestRunRequest{WorkspaceRoot: root, FilePath: file, Language: "go", TestName: "TestAdd"})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Status != "passed" || sum.Passed != 1 || sum.Failed != 0 {
		t.Fatalf("summary %+v\n%s", sum, sum.RawOutput)
	}
	dir := filepath.Join(root, "svc/calc")
	if c := caseByID(sum, dir+"::TestAdd"); c == nil || c.Status != "passed" {
		t.Fatalf("TestAdd result missing or not passed: %+v", sum.Cases)
	}
	if c := caseByID(sum, dir+"::TestAdd/small"); c == nil || c.ParentID != dir+"::TestAdd" {
		t.Fatalf("subtest must roll up into TestAdd: %+v", c)
	}

	// The whole file through the tree: both tests run, the failing one is reported.
	sum, err = svc.RunSelected(RunSelectedRequest{WorkspaceRoot: root, Targets: []TestTarget{{ProjectID: "go:svc", FilePath: file}}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Passed != 1 || sum.Failed != 1 || sum.Status != "failed" {
		t.Fatalf("summary %+v", sum)
	}
}

// Results must carry the same IDs as the tree items, or statuses never reach the tree.
func TestPytestResultsMatchTreeIDs(t *testing.T) {
	if _, err := exec.LookPath("pytest"); err != nil {
		t.Skip("pytest not installed")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"backend/pytest.ini": "[pytest]\n",
		"backend/tests/test_cart.py": `import pytest

class TestCart:
    def test_add(self):
        assert 1 == 2

    def test_keep(self):
        pass

@pytest.mark.parametrize("x", [1, 2])
def test_param(x):
    assert x
`,
	})
	found, err := discoverProject(root)
	if err != nil {
		t.Fatal(err)
	}
	var sel []TestItem
	for _, it := range found.Items {
		if it.Name == "test_add" || it.Name == "test_param" {
			sel = append(sel, it)
		}
	}
	if len(sel) != 2 {
		t.Fatalf("discovered %+v", found.Items)
	}
	file := filepath.Join(root, "backend/tests/test_cart.py")
	svc, _ := quietService()
	sum, err := svc.RunSelected(RunSelectedRequest{WorkspaceRoot: root, Targets: []TestTarget{{ProjectID: "python:backend", FilePath: file, Tests: sel}}})
	if err != nil {
		t.Fatal(err)
	}
	add := caseByID(sum, file+"::TestCart::test_add")
	if add == nil || add.Status != "failed" || !strings.Contains(add.Output, "assert 1 == 2") {
		t.Fatalf("test_add result %+v\n%s", add, sum.RawOutput)
	}
	if p := caseByID(sum, file+"::test_param[1]"); p == nil || p.ParentID != file+"::test_param" {
		t.Fatalf("parametrized case must roll up into test_param: %+v", p)
	}
	if caseByID(sum, file+"::TestCart::test_keep") != nil {
		t.Fatal("unselected test ran")
	}
	if sum.Failed != 1 || sum.Passed != 0 {
		t.Fatalf("parameter sets must count through their parent only once: %+v", sum)
	}
}

func TestPytestParserCollectionErrorAndOldRootdirIDs(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"api/tests/test_bad.py": "import nope\n"})
	p := newPytestParser(root) // started at the repository root…
	raw := strings.Join([]string{
		"rootdir: " + filepath.Join(root, "api") + ", configfile: pytest.ini", // …rootdir is api/
		"tests/test_ok.py::test_one PASSED  [100%]",                           // old pytest: rootdir-relative
		"______ ERROR collecting tests/test_bad.py ______",
		"E   ModuleNotFoundError: No module named 'nope'",
		"=========================== short test summary info ============================",
		"ERROR api/tests/test_bad.py",
	}, "\n")
	var cases []TestCaseResult
	for _, l := range strings.Split(raw, "\n") {
		_, cs := p.line(l)
		cases = append(cases, cs...)
	}
	cases = append(cases, p.finish(raw, nil)...)
	if cases[0].ID != filepath.Join(root, "api/tests/test_ok.py")+"::test_one" {
		t.Fatalf("id %q", cases[0].ID)
	}
	bad := cases[len(cases)-1]
	if bad.ID != filepath.Join(root, "api/tests/test_bad.py") || bad.Status != "failed" || !strings.Contains(bad.Output, "No module named") {
		t.Fatalf("collection error %+v", bad)
	}
}

// vitest/jest JSON results must map to the IDs the static parser gives the same tests.
func TestJSONReportMatchesParsedIDs(t *testing.T) {
	file := "/w/web/src/a.test.ts"
	items := parseJS(file, "describe('outer', () => {\n  describe('in \\'q\\'', () => {\n    it('works', () => {})\n  })\n  test.skip('after', () => {})\n})\nit('top', () => {})\n", "vitest")
	report := `{"testResults":[{"name":"/w/web/src/a.test.ts","status":"failed","assertionResults":[
		{"ancestorTitles":["outer","in 'q'"],"title":"works","status":"failed","duration":3.2,"failureMessages":["boom"]},
		{"ancestorTitles":["outer"],"title":"after","status":"skipped"},
		{"ancestorTitles":[],"title":"top","status":"passed"}]},
		{"name":"/w/web/src/broken.test.ts","status":"failed","message":"SyntaxError","assertionResults":[]}]}`
	cases := parseJSONReport([]byte(report))
	tree := map[string]bool{}
	for _, it := range items {
		if it.Kind == "func" {
			tree[it.ID] = true
		}
	}
	if len(tree) != 3 {
		t.Fatalf("parsed %+v", items)
	}
	for _, c := range cases[:3] {
		if !tree[c.ID] {
			t.Errorf("result %q has no tree item (tree: %v)", c.ID, tree)
		}
	}
	if cases[0].Status != "failed" || cases[0].Output != "boom" || cases[1].Status != "skipped" {
		t.Fatalf("statuses %+v", cases)
	}
	if cases[3].ID != "/w/web/src/broken.test.ts" || cases[3].Status != "failed" {
		t.Fatalf("a file that fails to load must be reported: %+v", cases[3])
	}
}

// -t must match only the chosen tests: names are regexp-escaped and anchored, and both the
// jest ("a b") and vitest ("a > b") full-name forms match.
func TestJSNamePatternIsExact(t *testing.T) {
	pat := regexp.MustCompile(jsNamePattern([]TestItem{
		{Suite: "math > add", Name: "1 + 1 (int)"},
		{Name: "top [x]"},
	}))
	for _, s := range []string{"math add 1 + 1 (int)", "math > add > 1 + 1 (int)", "top [x]"} {
		if !pat.MatchString(s) {
			t.Errorf("%q should match %s", s, pat)
		}
	}
	for _, s := range []string{"math add 11 (int)", "math add 1 + 1 (int) more", "top x", "xtop [x]"} {
		if pat.MatchString(s) {
			t.Errorf("%q must not match %s", s, pat)
		}
	}
}

func TestPlanJSSplitsWholeFilesFromSingleTests(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"web/package.json":       `{"devDependencies":{"jest":"^29"}}`,
		"node_modules/.bin/jest": "#!/bin/sh\n", // hoisted to the workspace root
		"web/a.test.js":          "it('a', () => {})\n",
		"web/b.test.js":          "it('b', () => {})\n",
	})
	sels, err := groupTargets(root, []TestTarget{
		{ProjectID: "js:web", FilePath: filepath.Join(root, "web/a.test.js")},
		{ProjectID: "js:web", FilePath: filepath.Join(root, "web/b.test.js"), Tests: []TestItem{{Name: "b"}}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cmds, err := plan(root, sels)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 2 {
		t.Fatalf("want a whole-file run and a filtered run, got %d", len(cmds))
	}
	whole, filtered := strings.Join(cmds[0].args, " "), strings.Join(cmds[1].args, " ")
	if strings.Contains(whole, "-t") || !strings.HasSuffix(whole, "--runTestsByPath a.test.js") {
		t.Fatalf("whole-file command: %s", whole)
	}
	if !strings.Contains(filtered, "-t ^(?:b)$") || !strings.HasSuffix(filtered, "b.test.js") || strings.Contains(filtered, "a.test.js") {
		t.Fatalf("filtered command: %s", filtered)
	}
	if cmds[0].project.Dir != filepath.Join(root, "web") {
		t.Fatalf("must run from the package folder, got %s", cmds[0].project.Dir)
	}
}

// Project IDs and test commands come from the frontend and from a committed tests.json: they
// must not point a run outside the workspace.
func TestProjectsOutsideWorkspaceAreRefused(t *testing.T) {
	root := t.TempDir()
	if _, err := resolveProject(root, "go:../elsewhere", nil); err == nil {
		t.Fatal("go:../elsewhere accepted")
	}
	svc := NewService()
	if err := svc.SaveTestCommands(root, []TestCommand{{Name: "x", Dir: "../", Command: "true"}}); err == nil {
		t.Fatal("test command outside the project accepted")
	}
	if _, err := groupTargets(root, []TestTarget{{ProjectID: "go:.", FilePath: "/etc/passwd"}}, nil); err == nil {
		t.Fatal("file outside the project accepted")
	}
}

func TestCustomTestCommandRunsInItsFolder(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"tools/elixir/mix.exs": ""})
	svc, _ := quietService()
	if err := svc.SaveTestCommands(root, []TestCommand{
		{Name: "Elixir", Dir: "tools/elixir", Command: "test -f mix.exs && echo ran-in-folder"},
		{Name: "Broken", Command: "exit 3"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.DiscoverProjectTests(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Projects) != 2 || got.Projects[0].Kind != KindCustom {
		t.Fatalf("projects %+v", got.Projects)
	}
	sum, err := svc.RunSelected(RunSelectedRequest{WorkspaceRoot: root, Targets: []TestTarget{
		{ProjectID: got.Projects[0].ID}, {ProjectID: got.Projects[1].ID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Passed != 1 || sum.Failed != 1 || !strings.Contains(sum.RawOutput, "ran-in-folder") {
		t.Fatalf("summary %+v\n%s", sum, sum.RawOutput)
	}
}

// Cargo prints the same test path for different targets (lib tests::adds and tests/api.rs
// adds): results must land on the right tree item and only the selected target must run.
func TestCargoSelectedTargetOnly(t *testing.T) {
	if _, err := exec.LookPath("cargo"); err != nil {
		t.Skip("cargo not installed")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"Cargo.toml":               "[workspace]\nmembers = [\"crates/core\"]\nresolver = \"2\"\n",
		"crates/core/Cargo.toml":   "[package]\nname = \"core_x\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"crates/core/src/lib.rs":   "#[cfg(test)]\nmod tests {\n    #[test]\n    fn adds() {}\n\n    #[test]\n    fn adds_more() { panic!(\"must not run\") }\n}\n",
		"crates/core/tests/api.rs": "#[test]\nfn adds() { panic!(\"integration must not run\") }\n",
	})
	found, err := discoverProject(root)
	if err != nil {
		t.Fatal(err)
	}
	core := filepath.Join(root, "crates/core")
	libID := rustTestID(core, "lib", "tests::adds")
	var pick []TestItem
	for _, it := range found.Items {
		if it.ID == libID {
			pick = append(pick, it)
		}
	}
	if len(pick) != 1 {
		t.Fatalf("discovered %+v", found.Items)
	}
	svc, _ := quietService()
	sum, err := svc.RunSelected(RunSelectedRequest{WorkspaceRoot: root, Targets: []TestTarget{
		{ProjectID: "rust:crates/core", FilePath: pick[0].FilePath, Tests: pick},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if c := caseByID(sum, libID); c == nil || c.Status != "passed" {
		t.Fatalf("lib test result %+v\n%s", sum.Cases, sum.RawOutput)
	}
	if sum.Failed != 0 || len(sum.Cases) != 1 {
		t.Fatalf("other tests ran: %+v\n%s", sum.Cases, sum.RawOutput)
	}
}

func TestDjangoParserMapsLabelsToFiles(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"shop/tests.py": "", "shop/api/__init__.py": ""})
	p := newDjangoParser(root)
	_, c1 := p.line("test_add (shop.tests.CartTests.test_add) ... ok")
	_, c2 := p.line("test_list (shop.api.ApiTests) ... FAIL")
	raw := "FAIL: test_list (shop.api.ApiTests)\n----\nAssertionError: 1 != 2\n======\n"
	fin := p.finish(raw, nil)
	if len(c1) != 1 || c1[0].ID != filepath.Join(root, "shop/tests.py")+"::CartTests::test_add" || c1[0].Status != "passed" {
		t.Fatalf("c1 %+v", c1)
	}
	if len(c2) != 1 || c2[0].ID != filepath.Join(root, "shop/api/__init__.py")+"::ApiTests::test_list" {
		t.Fatalf("c2 %+v", c2)
	}
	if len(fin) != 1 || !strings.Contains(fin[0].Output, "1 != 2") {
		t.Fatalf("failure output not attached: %+v", fin)
	}
}

// In a monorepo, tests of a sub-project must run with that sub-project's .venv, not the
// root's (which may not exist or lack the sub-project's packages), nor a global pytest.
func TestFindPytestUsesSubprojectVenv(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		".venv/bin/python":     "#!/bin/sh\n",
		".venv/bin/pytest":     "#!/bin/sh\n",
		"api/.venv/bin/python": "#!/bin/sh\n",
		"api/.venv/bin/pytest": "#!/bin/sh\n",
		"web/.venv/bin/python": "#!/bin/sh\n",
	})
	if bin, _ := findPytestCommand(root, filepath.Join(root, "api", "tests")); bin != filepath.Join(root, "api", ".venv", "bin", "pytest") {
		t.Fatalf("got %q", bin)
	}
	if bin, _ := findPytestCommand(root, filepath.Join(root, "lib")); bin != filepath.Join(root, ".venv", "bin", "pytest") {
		t.Fatalf("outside sub-projects: %q", bin)
	}
	if bin, args := findPytestCommand(root, filepath.Join(root, "web")); bin != filepath.Join(root, "web", ".venv", "bin", "python") || strings.Join(args, " ") != "-m pytest" {
		t.Fatalf("venv without a pytest script must use its python -m pytest, got %q %v", bin, args)
	}
}

// vitest reports tests that -t filtered out as skipped: they must not show up as results
// (overwriting their last real status in the tree), while a selected test.skip still does.
func TestJSFilteredOutTestsAreNotReported(t *testing.T) {
	root := t.TempDir()
	report := `{"testResults":[{"name":"` + filepath.Join(root, "web/a.test.js") + `","status":"passed","assertionResults":[
		{"ancestorTitles":["s"],"title":"picked","status":"passed"},
		{"ancestorTitles":["s"],"title":"other","status":"skipped"},
		{"ancestorTitles":["s"],"title":"picked skip","status":"skipped"}]}]}`
	writeFiles(t, root, map[string]string{
		"web/package.json":             `{"devDependencies":{"vitest":"^5"}}`,
		"web/node_modules/.bin/vitest": "#!/bin/sh\nfor a in \"$@\"; do case $a in --outputFile.json=*) printf '%s' '" + report + "' > \"${a#--outputFile.json=}\";; esac; done\n",
		"web/a.test.js":                "describe('s', () => {\n  it('picked', () => {})\n  it('other', () => {})\n  it.skip('picked skip', () => {})\n})\n",
	})
	file := filepath.Join(root, "web/a.test.js")
	svc, _ := quietService()
	sum, err := svc.RunSelected(RunSelectedRequest{WorkspaceRoot: root, Targets: []TestTarget{{
		ProjectID: "js:web", FilePath: file,
		Tests: []TestItem{{Name: "picked", Suite: "s"}, {Name: "picked skip", Suite: "s"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if caseByID(sum, file+"::s > other") != nil {
		t.Fatalf("filtered-out test reported: %+v", sum.Cases)
	}
	if c := caseByID(sum, file+"::s > picked skip"); c == nil || c.Status != "skipped" {
		t.Fatalf("selected skipped test lost: %+v\n%s", sum.Cases, sum.RawOutput)
	}
	if c := caseByID(sum, file+"::s > picked"); c == nil || c.Status != "passed" {
		t.Fatalf("picked: %+v\n%s", sum.Cases, sum.RawOutput)
	}
}

// Results of a long jest/vitest run must reach the tree while it runs, not only from the JSON
// report at the end. The fake runner reports one test and then waits until the test saw that
// result as an event: parsing only at the end would hang here.
func TestJSResultsAreLive(t *testing.T) {
	for _, runner := range []string{"jest", "vitest"} {
		t.Run(runner, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, "web/src/a.test.js")
			gate := filepath.Join(root, "gate")
			live := `echo ' ✓ src/a.test.js > outer > works 3ms'`
			if runner == "jest" {
				// Scarp's reporter must be installed before the other flags and exist.
				live = `case "$1" in --reporters=default) ;; *) echo "bad args: $*"; exit 2;; esac
rep="${2#--reporters=}"; [ -f "$rep" ] || { echo "no reporter $rep"; exit 2; }
echo '##scarp-test {"file":"` + file + `","ancestors":["outer"],"title":"works","status":"passed","duration":3}' >&2`
			}
			writeFiles(t, root, map[string]string{
				"web/package.json":                `{"devDependencies":{"` + runner + `":"*"}}`,
				"web/node_modules/.bin/" + runner: "#!/bin/sh\n" + live + "\nfor i in $(seq 100); do [ -f " + gate + " ] && exit 0; sleep 0.05; done\necho timeout; exit 1\n",
				"web/src/a.test.js":               "describe('outer', () => {\n  it('works', () => {})\n})\n",
			})
			svc := NewService()
			var mu sync.Mutex
			var got []TestEvent
			svc.emitEvt = func(ev TestEvent) {
				mu.Lock()
				got = append(got, ev)
				mu.Unlock()
				if ev.Type == "case" && ev.Case.ID == file+"::outer > works" && ev.Case.Status == "passed" {
					_ = os.WriteFile(gate, nil, 0o644)
				}
				if ev.Type == "output" && strings.HasPrefix(ev.Line, "##scarp-test") {
					t.Errorf("reporter line shown in the output: %s", ev.Line)
				}
			}
			sum, err := svc.RunSelected(RunSelectedRequest{WorkspaceRoot: root, Targets: []TestTarget{{ProjectID: "js:web", FilePath: file}}})
			if err != nil {
				t.Fatal(err)
			}
			if c := caseByID(sum, file+"::outer > works"); c == nil || c.Status != "passed" || sum.Status != "passed" {
				t.Fatalf("summary %+v\n%s", sum, sum.RawOutput)
			}
		})
	}
}

// Debugging one JS test: the runner of the test's own package (hoisted to the workspace root
// here), started from that package, filtered to exactly that test, or to every test of a
// describe block when the gutter ▶ of the block was used.
func TestJSTestDebugPlan(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"package.json":                   `{"workspaces":["apps/*"],"devDependencies":{"vitest":"*"}}`,
		"node_modules/vitest/vitest.mjs": "",
		"apps/web/package.json":          `{"name":"web"}`,
		"apps/web/src/a.test.ts":         "",
	})
	file := filepath.Join(root, "apps/web/src/a.test.ts")
	plan, err := JSTestDebug(root, file, "adds (int)", "math > add", "127.0.0.1:9229")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Runner != "vitest" || plan.Dir != filepath.Join(root, "apps/web") || !plan.SourceMapped {
		t.Fatalf("plan %+v", plan)
	}
	args := strings.Join(plan.Args, " ")
	if !strings.HasPrefix(args, filepath.Join(root, "node_modules/vitest/vitest.mjs")+" run --inspect-brk=127.0.0.1:9229") ||
		!strings.Contains(args, " src/a.test.ts -t ") {
		t.Fatalf("args %s", args)
	}
	test := regexp.MustCompile(plan.Args[len(plan.Args)-1])
	if !test.MatchString("math > add > adds (int)") || test.MatchString("math > add > adds (int) twice") {
		t.Fatalf("test pattern %s", test)
	}
	plan, err = JSTestDebug(root, file, "add", "math > add", "127.0.0.1:9229")
	if err != nil {
		t.Fatal(err)
	}
	group := regexp.MustCompile(plan.Args[len(plan.Args)-1])
	if !group.MatchString("math > add > adds (int)") || !group.MatchString("math add other") || group.MatchString("math > addition > x") {
		t.Fatalf("describe pattern %s", group)
	}
}
