package testrunner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"scarp/internal/fsutil"

	"scarp/internal/pyenv"
	"scarp/internal/tools"
)

// TestTarget is one piece of a selection: a whole sub-project (FilePath ""), a whole file
// (Tests empty) or some tests of one file.
type TestTarget struct {
	ProjectID string     `json:"projectId"`
	FilePath  string     `json:"filePath"`
	Tests     []TestItem `json:"tests"`
}

// RunSelectedRequest runs a selection made in the test tree.
type RunSelectedRequest struct {
	WorkspaceRoot string       `json:"workspaceRoot"`
	Targets       []TestTarget `json:"targets"`
}

// runCmd is one process to start. Several sub-projects or targets make several commands, run
// one after another.
type runCmd struct {
	project TestProject
	bin     string
	args    []string
	env     []string
	newOut  func(c *runCmd) outputParser
	// jsonFile receives a machine-readable report (vitest/jest), read after the process exits;
	// jsonArgs makes the arguments that ask the runner to write it.
	jsonFile string
	jsonArgs func(path string) []string
	// preArgs go before the other arguments; tmp is a folder for files the run needs.
	preArgs func(tmp string) ([]string, error)
	// files are the files the command runs (for runners that report per file only).
	files []string
	// only, when set, are the test IDs a name filter selected: a runner that reports the
	// tests it filtered out as skipped (vitest) must not overwrite their last real result.
	only map[string]bool
}

// wants filters out tests a -t filter skipped (not skipped by the test itself).
func (c *runCmd) wants(tc TestCaseResult) bool {
	return c.only == nil || c.only[tc.ID] || tc.Status != "skipped"
}

func (c *runCmd) display() string {
	name := filepath.Base(c.bin)
	parts := append([]string{name}, c.args...)
	for i, p := range parts {
		if p == "" || strings.ContainsAny(p, " \t\"'$|&;()<>*?[]") {
			parts[i] = "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
		}
	}
	return strings.Join(parts, " ")
}

type projectSel struct {
	project TestProject
	whole   bool
	files   []string // whole files
	tests   []TestItem
}

// resolveProject rebuilds a sub-project from its ID, refusing folders outside root.
func resolveProject(root, id string, custom []TestCommand) (TestProject, error) {
	kind, rel, ok := strings.Cut(id, ":")
	if !ok {
		return TestProject{}, fmt.Errorf("bad project id %q", id)
	}
	if kind == KindCustom {
		for _, c := range custom {
			if c.ID == rel {
				return customProject(root, c)
			}
		}
		return TestProject{}, fmt.Errorf("test command %q no longer exists", rel)
	}
	switch kind {
	case KindGo, KindJS, KindPython, KindRust:
	default:
		return TestProject{}, fmt.Errorf("unknown project kind %q", kind)
	}
	dir := filepath.Join(root, filepath.FromSlash(rel))
	if !within(dir, root) {
		return TestProject{}, fmt.Errorf("project folder %q is outside the workspace", rel)
	}
	return newProject(root, kind, dir), nil
}

// groupTargets merges targets by sub-project, keeping first-seen order.
func groupTargets(root string, targets []TestTarget, custom []TestCommand) ([]*projectSel, error) {
	var order []*projectSel
	byID := map[string]*projectSel{}
	for _, t := range targets {
		sel, ok := byID[t.ProjectID]
		if !ok {
			p, err := resolveProject(root, t.ProjectID, custom)
			if err != nil {
				return nil, err
			}
			sel = &projectSel{project: p}
			byID[t.ProjectID] = sel
			order = append(order, sel)
		}
		switch {
		case t.FilePath == "":
			sel.whole = true
		case !within(t.FilePath, sel.project.Dir):
			return nil, fmt.Errorf("%s is outside %s", t.FilePath, sel.project.Name)
		case len(t.Tests) == 0:
			sel.files = append(sel.files, t.FilePath)
		default:
			for _, it := range t.Tests {
				it.FilePath = t.FilePath
				sel.tests = append(sel.tests, it)
			}
		}
	}
	return order, nil
}

// plan turns a grouped selection into commands.
func plan(root string, sels []*projectSel) ([]*runCmd, error) {
	var cmds []*runCmd
	for _, sel := range sels {
		var (
			cs  []*runCmd
			err error
		)
		switch sel.project.Kind {
		case KindGo:
			cs, err = planGo(sel)
		case KindPython:
			if sel.project.Runner == "django" {
				cs, err = planDjango(root, sel)
			} else {
				cs, err = planPytest(root, sel)
			}
		case KindJS:
			cs, err = planJS(root, sel)
		case KindRust:
			cs, err = planRust(sel)
		case KindCustom:
			cs = []*runCmd{{
				project: sel.project,
				bin:     "/bin/sh",
				args:    []string{"-c", sel.project.Command},
				newOut:  func(c *runCmd) outputParser { return &exitParser{project: c.project} },
			}}
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", sel.project.Name, err)
		}
		for _, c := range cs {
			c.project = sel.project
		}
		cmds = append(cmds, cs...)
	}
	return cmds, nil
}

func relTo(dir, path string) string {
	if r, err := filepath.Rel(dir, path); err == nil {
		return filepath.ToSlash(r)
	}
	return path
}

// expandFiles turns whole-file selections into their tests by parsing the files, for runners
// that select by test name only (go test -run, cargo test filters).
func expandFiles(sel *projectSel, parse func(file, content string) []TestItem) []TestItem {
	tests := append([]TestItem{}, sel.tests...)
	for _, f := range sel.files {
		data, err := readSmall(f)
		if err != nil {
			continue
		}
		for _, it := range parse(f, string(data)) {
			if it.Kind == "func" {
				tests = append(tests, it)
			}
		}
	}
	return tests
}

// anchoredUnion is a regexp matching exactly one of names: ^(?:a|b)$.
func anchoredUnion(names []string) string {
	seen := map[string]bool{}
	var quoted []string
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			quoted = append(quoted, regexp.QuoteMeta(n))
		}
	}
	sort.Strings(quoted)
	return "^(?:" + strings.Join(quoted, "|") + ")$"
}

func goModulePath(dir string) string {
	f, err := os.Open(filepath.Join(dir, "go.mod"))
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if rest, ok := strings.CutPrefix(line, "module"); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return ""
}

// planGo runs go test from the module folder (a nested go.mod is its own module: running from
// the repository root fails with "directory outside main module"), one command per package so
// -run never picks a same-named test in another package.
func planGo(sel *projectSel) ([]*runCmd, error) {
	goBin := tools.FindBinary("go")
	if goBin == "" {
		return nil, errors.New("go binary not found in PATH")
	}
	mk := func(args ...string) *runCmd {
		return &runCmd{
			bin:    goBin,
			args:   append([]string{"test", "-json", "-count=1"}, args...),
			newOut: func(c *runCmd) outputParser { return newGoParser(c.project.Dir) },
		}
	}
	if sel.whole {
		return []*runCmd{mk("./...")}, nil
	}
	tests := expandFiles(sel, func(f, c string) []TestItem { return parseGo(f, c, false) })
	byPkg := map[string][]string{}
	var pkgs []string
	for _, t := range tests {
		dir := filepath.Dir(t.FilePath)
		if _, ok := byPkg[dir]; !ok {
			pkgs = append(pkgs, dir)
		}
		byPkg[dir] = append(byPkg[dir], t.Name)
	}
	if len(pkgs) == 0 {
		return nil, errors.New("no Go tests found in the selection")
	}
	var cmds []*runCmd
	for _, dir := range pkgs {
		pkg := "./" + relTo(sel.project.Dir, dir)
		if pkg == "./." {
			pkg = "."
		}
		cmds = append(cmds, mk("-run", anchoredUnion(byPkg[dir]), pkg))
	}
	return cmds, nil
}

// pytestNodeID is the pytest node id of a test, relative to the folder pytest runs in.
func pytestNodeID(dir string, t TestItem) string {
	id := relTo(dir, t.FilePath)
	if t.Suite != "" {
		id += "::" + t.Suite
	}
	return id + "::" + t.Name
}

// planPytest runs pytest in the sub-project folder (its pytest.ini/pyproject/conftest and Django
// settings apply) with the sub-project's own virtualenv.
func planPytest(root string, sel *projectSel) ([]*runCmd, error) {
	bin, base := findPytestCommand(root, sel.project.Dir)
	if bin == "" {
		return nil, errors.New("pytest not found (install pytest in the project's .venv or globally)")
	}
	args := append(append([]string{}, base...), "-v", "--tb=short", "--color=no", "-p", "no:cacheprovider")
	if !sel.whole {
		for _, f := range sel.files {
			args = append(args, relTo(sel.project.Dir, f))
		}
		for _, t := range sel.tests {
			args = append(args, pytestNodeID(sel.project.Dir, t))
		}
	}
	return []*runCmd{{
		bin:    bin,
		args:   args,
		newOut: func(c *runCmd) outputParser { return newPytestParser(c.project.Dir) },
	}}, nil
}

// djangoModule is the dotted module path of a test file relative to manage.py's folder.
func djangoModule(dir, file string) string {
	rel := strings.TrimSuffix(relTo(dir, file), ".py")
	rel = strings.TrimSuffix(rel, "/__init__")
	return strings.ReplaceAll(rel, "/", ".")
}

// planDjango runs manage.py test (Django's unittest runner) when pytest is not installed.
// The runner can only address class methods; a bare test function selects its whole module.
func planDjango(root string, sel *projectSel) ([]*runCmd, error) {
	py := pyenv.ProjectPython(sel.project.Dir, root)
	if py == "" {
		py = tools.FindBinary("python3")
	}
	if py == "" {
		return nil, errors.New("python3 not found")
	}
	args := []string{"manage.py", "test", "--noinput", "-v", "2"}
	if !sel.whole {
		seen := map[string]bool{}
		add := func(label string) {
			if !seen[label] {
				seen[label] = true
				args = append(args, label)
			}
		}
		for _, f := range sel.files {
			add(djangoModule(sel.project.Dir, f))
		}
		for _, t := range sel.tests {
			mod := djangoModule(sel.project.Dir, t.FilePath)
			if t.Suite == "" {
				add(mod)
			} else {
				add(mod + "." + t.Suite + "." + t.Name)
			}
		}
	}
	return []*runCmd{{
		bin:    py,
		args:   args,
		newOut: func(c *runCmd) outputParser { return newDjangoParser(c.project.Dir) },
	}}, nil
}

// jsNamePattern is a regexp for -t matching exactly the given tests by full name: their
// describe titles and title. Jest joins them with spaces, recent vitest with " > ", so both are
// accepted.
func jsNamePattern(tests []TestItem) string {
	seen := map[string]bool{}
	var alts []string
	for _, t := range tests {
		parts := []string{}
		if t.Suite != "" {
			parts = strings.Split(t.Suite, jsSuiteSep)
		}
		parts = append(parts, t.Name)
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		alt := strings.Join(parts, "(?: | > )")
		if !seen[alt] {
			seen[alt] = true
			alts = append(alts, alt)
		}
	}
	sort.Strings(alts)
	return "^(?:" + strings.Join(alts, "|") + ")$"
}

// planJS runs the package's own vitest/jest (found in its node_modules or a workspace root
// above it) from the package folder, with a JSON report for per-test results.
func planJS(root string, sel *projectSel) ([]*runCmd, error) {
	p := sel.project
	var testFiles []string
	seenFile := map[string]bool{}
	for _, t := range sel.tests {
		if !seenFile[t.FilePath] {
			seenFile[t.FilePath] = true
			testFiles = append(testFiles, t.FilePath)
		}
	}
	rels := func(files []string) []string {
		out := make([]string, len(files))
		for i, f := range files {
			out[i] = relTo(p.Dir, f)
		}
		return out
	}

	switch p.Runner {
	case "vitest", "jest":
		bin := findNodeBin(root, p.Dir, p.Runner)
		if bin == "" {
			return nil, fmt.Errorf("%s is not installed in %s (run your package manager's install first)", p.Runner, p.RelDir)
		}
		mk := func(files []string, pattern string) *runCmd {
			var args []string
			if p.Runner == "vitest" {
				args = []string{"run", "--reporter=verbose", "--reporter=json"}
			} else {
				args = []string{"--json"}
				if len(files) > 0 {
					args = append(args, "--runTestsByPath")
				}
			}
			if pattern != "" {
				args = append(args, "-t", pattern)
			}
			args = append(args, rels(files)...)
			jsonArgs := func(path string) []string { return []string{"--outputFile.json=" + path} }
			if p.Runner == "jest" {
				jsonArgs = func(path string) []string { return []string{"--outputFile=" + path} }
			}
			var preArgs func(string) ([]string, error)
			if p.Runner == "jest" {
				preArgs = func(tmp string) ([]string, error) {
					rep := filepath.Join(tmp, "scarp-reporter.js")
					if err := os.WriteFile(rep, []byte(jestReporterJS), 0o600); err != nil {
						return nil, err
					}
					// Must be followed by another flag: jest's array options swallow paths.
					return []string{"--reporters=default", "--reporters=" + rep}, nil
				}
			}
			return &runCmd{
				bin:      bin,
				args:     args,
				files:    files,
				jsonArgs: jsonArgs,
				preArgs:  preArgs,
				newOut: func(c *runCmd) outputParser {
					return &jsonReportParser{file: c.jsonFile, dir: c.project.Dir, runner: c.project.Runner}
				},
			}
		}
		if sel.whole {
			return []*runCmd{mk(nil, "")}, nil
		}
		var cmds []*runCmd
		if len(sel.files) > 0 {
			cmds = append(cmds, mk(sel.files, ""))
		}
		if len(testFiles) > 0 {
			c := mk(testFiles, jsNamePattern(sel.tests))
			c.only = map[string]bool{}
			for _, t := range sel.tests {
				c.only[jsTestID(t.FilePath, splitSuite(t.Suite), t.Name)] = true
			}
			cmds = append(cmds, c)
		}
		return cmds, nil
	default:
		node := tools.FindBinary("node")
		if node == "" {
			return nil, errors.New("node not found in PATH")
		}
		mk := func(files []string, pattern string) *runCmd {
			args := []string{"--test"}
			if pattern != "" {
				args = append(args, "--test-name-pattern", pattern)
			}
			args = append(args, rels(files)...)
			return &runCmd{
				bin:    node,
				args:   args,
				files:  files,
				newOut: func(c *runCmd) outputParser { return &exitParser{project: c.project, files: c.files} },
			}
		}
		if sel.whole {
			return []*runCmd{mk(nil, "")}, nil
		}
		var cmds []*runCmd
		if len(sel.files) > 0 {
			cmds = append(cmds, mk(sel.files, ""))
		}
		if len(testFiles) > 0 {
			cmds = append(cmds, mk(testFiles, anchoredUnion(namesOnly(sel.tests))))
		}
		return cmds, nil
	}
}

func splitSuite(suite string) []string {
	if suite == "" {
		return nil
	}
	return strings.Split(suite, jsSuiteSep)
}

func namesOnly(tests []TestItem) []string {
	out := make([]string, len(tests))
	for i, t := range tests {
		out[i] = t.Name
	}
	return out
}

// planRust runs cargo test in the crate folder (inside a workspace that selects the member
// crate), one command per test target, with exact test paths as filters.
func planRust(sel *projectSel) ([]*runCmd, error) {
	cargo := tools.FindBinary("cargo")
	if cargo == "" {
		return nil, errors.New("cargo not found in PATH")
	}
	mk := func(args ...string) *runCmd {
		return &runCmd{
			bin:    cargo,
			args:   append([]string{"test", "--no-fail-fast"}, args...),
			newOut: func(c *runCmd) outputParser { return newCargoParser(c.project.Dir) },
		}
	}
	if sel.whole {
		return []*runCmd{mk()}, nil
	}
	tests := expandFiles(sel, func(f, c string) []TestItem { return parseRust(sel.project.Dir, f, c) })
	byTarget := map[string][]string{}
	var targets []string
	for _, t := range tests {
		target, _, ok := rustTarget(sel.project.Dir, t.FilePath)
		if !ok {
			continue
		}
		if _, seen := byTarget[target]; !seen {
			targets = append(targets, target)
		}
		full := t.Name
		if t.Suite != "" {
			full = t.Suite + "::" + t.Name
		}
		byTarget[target] = append(byTarget[target], full)
	}
	if len(targets) == 0 {
		return nil, errors.New("no Rust tests found in the selection")
	}
	var cmds []*runCmd
	for _, target := range targets {
		var flags []string
		switch {
		case target == "lib":
			flags = []string{"--lib"}
		case target == "bin":
			flags = []string{"--bins"}
		case strings.HasPrefix(target, "bin:"):
			flags = []string{"--bin", strings.TrimPrefix(target, "bin:")}
		case strings.HasPrefix(target, "test:"):
			flags = []string{"--test", strings.TrimPrefix(target, "test:")}
		}
		args := append(flags, "--", "--exact")
		args = append(args, byTarget[target]...)
		cmds = append(cmds, mk(args...))
	}
	return cmds, nil
}

// JSDebugLaunch is how the debugger starts one JS/TS test under the Node inspector.
type JSDebugLaunch struct {
	Runner string   // vitest | jest | node --test
	Dir    string   // the package folder to run in
	Args   []string // arguments for node (vitest/jest); nil for node --test
	// SourceMapped: the runner executes transformed code with inline source maps, so
	// breakpoints and paused locations must be mapped.
	SourceMapped bool
}

// JSTestDebug plans a debug run of one test (name inside the suite path suite, "a > b") or a
// whole file (name ""), with the inspector on inspect ("127.0.0.1:port"). vitest runs the test
// file in a worker, so the inspector goes to vitest's own --inspect-brk; jest runs in band
// inside the node process Scarp starts.
func JSTestDebug(root, file, name, suite, inspect string) (*JSDebugLaunch, error) {
	root = filepath.Clean(root)
	p := projectFor(root, KindJS, file)
	plan := &JSDebugLaunch{Runner: p.Runner, Dir: p.Dir}
	rel := relTo(p.Dir, file)
	pattern := ""
	switch {
	case name == "":
	case suite == name || strings.HasSuffix(suite, jsSuiteSep+name):
		// A describe block (the gutter ▶ on its line): every test inside it.
		parts := strings.Split(suite, jsSuiteSep)
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		pattern = "^" + strings.Join(parts, "(?: | > )") + "(?: | > )"
	default:
		pattern = jsNamePattern([]TestItem{{Name: name, Suite: suite}})
	}
	switch p.Runner {
	case "vitest":
		entry := findNodeModuleFile(root, p.Dir, "vitest", "vitest.mjs")
		if entry == "" {
			return nil, fmt.Errorf("vitest is not installed in %s", p.RelDir)
		}
		plan.Args = []string{entry, "run", "--inspect-brk=" + inspect, "--no-file-parallelism", "--test-timeout=0", "--hook-timeout=0", rel}
	case "jest":
		entry := findNodeModuleFile(root, p.Dir, "jest", "bin", "jest.js")
		if entry == "" {
			return nil, fmt.Errorf("jest is not installed in %s", p.RelDir)
		}
		plan.Args = []string{"--inspect-brk=" + inspect, entry, "--runInBand", "--testTimeout=2147483647", "--runTestsByPath", rel}
	default:
		return plan, nil
	}
	if pattern != "" {
		plan.Args = append(plan.Args, "-t", pattern)
	}
	plan.SourceMapped = true
	return plan, nil
}

// findNodeModuleFile finds node_modules/<pkg>/<path…> in dir or a folder above it, up to root
// (a package manager may hoist dependencies to a workspace root).
func findNodeModuleFile(root, dir, pkg string, path ...string) string {
	d := dir
	for within(d, root) {
		p := filepath.Join(append([]string{d, "node_modules", pkg}, path...)...)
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

// RustTestDebug is a built Rust test binary ready to run one test under a debugger.
type RustTestDebug struct {
	Executable string
	Dir        string   // crate folder (cargo runs tests there)
	Args       []string // libtest arguments selecting the test
}

// rustTargetRoot is the source file cargo builds target from (matches cargo's src_path).
func rustTargetRoot(crateDir, target string) string {
	switch {
	case target == "lib":
		return filepath.Join(crateDir, "src", "lib.rs")
	case target == "bin":
		return filepath.Join(crateDir, "src", "main.rs")
	case strings.HasPrefix(target, "bin:"):
		name := strings.TrimPrefix(target, "bin:")
		if p := filepath.Join(crateDir, "src", "bin", name+".rs"); isFile(p) {
			return p
		}
		return filepath.Join(crateDir, "src", "bin", name, "main.rs")
	case strings.HasPrefix(target, "test:"):
		name := strings.TrimPrefix(target, "test:")
		if p := filepath.Join(crateDir, "tests", name+".rs"); isFile(p) {
			return p
		}
		return filepath.Join(crateDir, "tests", name, "main.rs")
	}
	return ""
}

// BuildRustTest compiles the test binary that holds test name (module path suite) of file
// with `cargo test --no-run` in the file's crate, streaming cargo's progress to progress.
func BuildRustTest(ctx context.Context, root, file, name, suite string, progress func(string)) (*RustTestDebug, error) {
	cargo := tools.FindBinary("cargo")
	if cargo == "" {
		return nil, errors.New("cargo not found in PATH")
	}
	p := projectFor(filepath.Clean(root), KindRust, file)
	target, _, ok := rustTarget(p.Dir, file)
	if !ok {
		return nil, fmt.Errorf("%s is not part of a cargo test target", filepath.Base(file))
	}
	args := []string{"test", "--no-run", "--message-format=json-render-diagnostics"}
	switch {
	case target == "lib":
		args = append(args, "--lib")
	case target == "bin":
		args = append(args, "--bins")
	case strings.HasPrefix(target, "bin:"):
		args = append(args, "--bin", strings.TrimPrefix(target, "bin:"))
	case strings.HasPrefix(target, "test:"):
		args = append(args, "--test", strings.TrimPrefix(target, "test:"))
	}
	cmd := exec.CommandContext(ctx, cargo, args...)
	cmd.Dir = p.Dir
	cmd.Env = append(tools.AugmentedEnv(), "CARGO_TERM_COLOR=never")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// Wait closes the pipes, so stderr must be read to its end before it: otherwise progress
	// could still be called after BuildRustTest returned (a data race with the caller).
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if progress != nil {
				progress(sc.Text())
			}
		}
	}()
	want := rustTargetRoot(p.Dir, target)
	exe := ""
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var msg struct {
			Reason string `json:"reason"`
			Target struct {
				SrcPath string `json:"src_path"`
			} `json:"target"`
			Profile struct {
				Test bool `json:"test"`
			} `json:"profile"`
			Executable *string `json:"executable"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil || msg.Reason != "compiler-artifact" {
			continue
		}
		if msg.Profile.Test && msg.Executable != nil && fsutil.SamePath(msg.Target.SrcPath, want) {
			exe = *msg.Executable
		}
	}
	<-stderrDone
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("cargo test --no-run failed: %w", err)
	}
	if exe == "" {
		return nil, fmt.Errorf("cargo built no test binary for %s", target)
	}
	path := name
	if suite != "" {
		path = suite + "::" + name
	}
	return &RustTestDebug{
		Executable: exe,
		Dir:        p.Dir,
		Args:       []string{path, "--exact", "--nocapture", "--test-threads=1"},
	}, nil
}
