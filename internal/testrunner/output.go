package testrunner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// outputParser turns one runner's output into test results.
type outputParser interface {
	// line handles one output line; show is what to print in the output pane ("" hides it,
	// e.g. go test's JSON framing) and cases are results learned from it.
	line(l string) (show string, cases []TestCaseResult)
	// finish runs after the process exited and returns final results (overriding earlier ones
	// with the same ID).
	finish(raw string, exitErr error) []TestCaseResult
}

// goParent is the tree test a Go subtest rolls up into: dir::TestA for dir::TestA/case_1.
func goParent(id string) string {
	sep := strings.LastIndex(id, "::")
	if sep < 0 {
		return ""
	}
	if i := strings.Index(id[sep+2:], "/"); i > 0 {
		return id[:sep+2+i]
	}
	return ""
}

// pytestParent is the tree test a parametrized case rolls up into: f::test_x for f::test_x[1].
func pytestParent(id string) string {
	sep := strings.LastIndex(id, "::")
	if sep < 0 || !strings.HasSuffix(id, "]") {
		return ""
	}
	if i := strings.Index(id[sep+2:], "["); i > 0 {
		return id[:sep+2+i]
	}
	return ""
}

// ---------- go test -json ----------

type goParser struct {
	modDir  string
	modPath string
	cases   map[string]*TestCaseResult
}

func newGoParser(modDir string) *goParser {
	return &goParser{modDir: modDir, modPath: goModulePath(modDir), cases: map[string]*TestCaseResult{}}
}

// pkgDir maps an import path reported by go test to its folder in the module.
func (p *goParser) pkgDir(pkg string) string {
	if p.modPath != "" {
		if pkg == p.modPath {
			return p.modDir
		}
		if rest, ok := strings.CutPrefix(pkg, p.modPath+"/"); ok {
			return filepath.Join(p.modDir, filepath.FromSlash(rest))
		}
	}
	return filepath.Join(p.modDir, filepath.FromSlash(pkg))
}

func (p *goParser) line(l string) (string, []TestCaseResult) {
	var ev struct {
		Action  string  `json:"Action"`
		Package string  `json:"Package"`
		Test    string  `json:"Test"`
		Output  string  `json:"Output"`
		Elapsed float64 `json:"Elapsed"`
	}
	if !strings.HasPrefix(l, "{") || json.Unmarshal([]byte(l), &ev) != nil {
		return l, nil // build errors and other plain text
	}
	show := strings.TrimRight(ev.Output, "\r\n")
	if ev.Output == "" {
		show = ""
	}
	if ev.Test == "" {
		return show, nil
	}
	id := p.pkgDir(ev.Package) + "::" + ev.Test
	tc, ok := p.cases[id]
	if !ok {
		tc = &TestCaseResult{ID: id, ParentID: goParent(id), Name: ev.Test, Suite: ev.Package, Status: "running"}
		p.cases[id] = tc
	}
	tc.Output += ev.Output
	switch ev.Action {
	case "pass", "fail", "skip":
		tc.Status = map[string]string{"pass": "passed", "fail": "failed", "skip": "skipped"}[ev.Action]
		tc.DurationMs = int64(ev.Elapsed * 1000)
	case "run":
	default:
		return show, nil
	}
	return show, []TestCaseResult{*tc}
}

func (p *goParser) finish(string, error) []TestCaseResult {
	var out []TestCaseResult
	for _, tc := range p.cases {
		if tc.Status == "running" { // the package binary crashed or timed out mid-test
			tc.Status = "failed"
			out = append(out, *tc)
		}
	}
	return out
}

// ---------- pytest -v ----------

var (
	pytestResultRe   = regexp.MustCompile(`^(.+?::.+?)\s+(PASSED|FAILED|SKIPPED|ERROR|XFAIL|XPASS)\b`)
	pytestRootdirRe  = regexp.MustCompile(`^rootdir:\s*(.+?)(?:,\s+\w+:.*)?$`)
	pytestCollectRe  = regexp.MustCompile(`^ERROR\s+(\S+?\.py)(?:\s+-\s+.*)?$`)
	pytestSectionRe  = regexp.MustCompile(`^_{3,}\s+(.+?)\s+_{3,}$`)
	pytestSectionEnd = regexp.MustCompile(`^={5,}`)
)

type pytestParser struct {
	dir     string
	rootdir string
	cases   map[string]*TestCaseResult
}

func newPytestParser(dir string) *pytestParser {
	return &pytestParser{dir: dir, rootdir: dir, cases: map[string]*TestCaseResult{}}
}

// abs resolves a path pytest printed. Recent pytest prints node ids relative to the folder it
// was started in, older versions relative to its rootdir (where pytest.ini is).
func (p *pytestParser) abs(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	if f := filepath.Join(p.dir, filepath.FromSlash(rel)); isFile(f) {
		return f
	}
	return filepath.Join(p.rootdir, filepath.FromSlash(rel))
}

func (p *pytestParser) line(l string) (string, []TestCaseResult) {
	t := strings.TrimSpace(l)
	if m := pytestRootdirRe.FindStringSubmatch(t); m != nil {
		p.rootdir = m[1]
		return l, nil
	}
	m := pytestResultRe.FindStringSubmatch(t)
	if m == nil {
		return l, nil
	}
	parts := strings.Split(m[1], "::")
	file := p.abs(parts[0])
	id := file + "::" + strings.Join(parts[1:], "::")
	status := "passed"
	switch m[2] {
	case "FAILED", "ERROR":
		status = "failed"
	case "SKIPPED", "XFAIL":
		status = "skipped"
	}
	suite := ""
	if len(parts) >= 3 {
		suite = parts[len(parts)-2]
	}
	tc := &TestCaseResult{
		ID: id, ParentID: pytestParent(id), Name: parts[len(parts)-1], Suite: suite,
		FilePath: file, Status: status, Output: l + "\n",
	}
	// "ERROR" after "PASSED" is a teardown error of the same test: keep the worse status.
	if prev, ok := p.cases[id]; ok && prev.Status == "failed" {
		tc.Status = "failed"
	}
	p.cases[id] = tc
	return l, []TestCaseResult{*tc}
}

// finish attaches each "____ TestX.test_y ____" failure section to its test and reports files
// that failed to import ("ERROR tests/test_x.py") as failed file-level results.
func (p *pytestParser) finish(raw string, _ error) []TestCaseResult {
	sections := map[string]string{}
	var cur string
	var buf strings.Builder
	flush := func() {
		if cur != "" {
			sections[cur] += buf.String()
		}
		buf.Reset()
	}
	var collect []TestCaseResult
	for _, l := range strings.Split(raw, "\n") {
		if m := pytestSectionRe.FindStringSubmatch(l); m != nil {
			flush()
			cur = m[1]
		} else if pytestSectionEnd.MatchString(l) {
			flush()
			cur = ""
		}
		if cur != "" {
			buf.WriteString(l + "\n")
		}
		if m := pytestCollectRe.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			file := p.abs(m[1])
			collect = append(collect, TestCaseResult{
				ID: file, Name: filepath.Base(file), FilePath: file, Status: "failed", Output: l + "\n",
			})
		}
	}
	flush()
	var out []TestCaseResult
	for _, tc := range p.cases {
		if tc.Status != "failed" {
			continue
		}
		key := tc.Name
		if tc.Suite != "" {
			key = tc.Suite + "." + tc.Name
		}
		for _, k := range []string{key, tc.Name, "ERROR at setup of " + tc.Name, "ERROR at teardown of " + tc.Name} {
			if s, ok := sections[k]; ok {
				tc.Output += s
				break
			}
		}
		out = append(out, *tc)
	}
	for i := range collect {
		if s, ok := sections["ERROR collecting "+relTo(p.rootdir, collect[i].FilePath)]; ok {
			collect[i].Output += s
		}
	}
	return append(out, collect...)
}

// ---------- manage.py test -v 2 ----------

var (
	djangoResultRe = regexp.MustCompile(`^(\w+) \(([\w.]+)\)(?:\s.*?)? \.\.\. (ok|FAIL|ERROR|skipped.*|expected failure|unexpected success)$`)
	djangoFailRe   = regexp.MustCompile(`^(?:FAIL|ERROR): (\w+) \(([\w.]+)\)`)
)

type djangoParser struct {
	dir   string
	cases map[string]*TestCaseResult
}

func newDjangoParser(dir string) *djangoParser {
	return &djangoParser{dir: dir, cases: map[string]*TestCaseResult{}}
}

// djangoID maps "test_x (app.tests.TestA.test_x)" back to the file and class it came from.
func (p *djangoParser) djangoID(name, dotted string) (id, file, suite string) {
	parts := strings.Split(dotted, ".")
	if len(parts) > 0 && parts[len(parts)-1] == name {
		parts = parts[:len(parts)-1]
	}
	if len(parts) < 2 {
		return dotted + "::" + name, "", ""
	}
	suite = parts[len(parts)-1]
	modPath := filepath.Join(append([]string{p.dir}, parts[:len(parts)-1]...)...)
	file = modPath + ".py"
	if !isFile(file) && isFile(filepath.Join(modPath, "__init__.py")) {
		file = filepath.Join(modPath, "__init__.py")
	}
	return file + "::" + suite + "::" + name, file, suite
}

func (p *djangoParser) line(l string) (string, []TestCaseResult) {
	m := djangoResultRe.FindStringSubmatch(strings.TrimSpace(l))
	if m == nil {
		return l, nil
	}
	id, file, suite := p.djangoID(m[1], m[2])
	status := "passed"
	switch {
	case m[3] == "FAIL" || m[3] == "ERROR" || m[3] == "unexpected success":
		status = "failed"
	case strings.HasPrefix(m[3], "skipped") || m[3] == "expected failure":
		status = "skipped"
	}
	tc := &TestCaseResult{ID: id, Name: m[1], Suite: suite, FilePath: file, Status: status, Output: l + "\n"}
	p.cases[id] = tc
	return l, []TestCaseResult{*tc}
}

func (p *djangoParser) finish(raw string, _ error) []TestCaseResult {
	var out []TestCaseResult
	lines := strings.Split(raw, "\n")
	for i := 0; i < len(lines); i++ {
		m := djangoFailRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		id, _, _ := p.djangoID(m[1], m[2])
		var b strings.Builder
		for j := i; j < len(lines); j++ {
			if j > i && (strings.HasPrefix(lines[j], "=====") || djangoFailRe.MatchString(lines[j])) {
				break
			}
			b.WriteString(lines[j] + "\n")
		}
		if tc, ok := p.cases[id]; ok {
			tc.Output += b.String()
			out = append(out, *tc)
		}
	}
	return out
}

// ---------- vitest / jest JSON report ----------

// jsonReportParser reads live per-test results (vitest's verbose reporter lines, the
// "##scarp-test" lines of Scarp's jest reporter) and the JSON report, which is authoritative,
// at the end.
type jsonReportParser struct {
	file   string
	dir    string // folder the runner ran in: vitest names files relative to it
	runner string
}

var vitestLineRe = regexp.MustCompile(`^\s*([✓×↓])\s+(\S.*?)(?:\s+(\d+)ms)?(?:\s+\[.*\])?$`)

// jestLivePrefix starts a line printed by jestReporterJS for each finished test.
const jestLivePrefix = "##scarp-test "

// jestReporterJS is a jest reporter that prints each test result as soon as the test ends
// (jest's own reporters print a file's results only after the whole file).
const jestReporterJS = `class ScarpReporter {
  onTestCaseResult(test, r) {
    process.stderr.write("` + jestLivePrefix + `" + JSON.stringify({ file: test.path, ancestors: r.ancestorTitles, title: r.title, status: r.status, duration: r.duration || 0 }) + "\n");
  }
}
module.exports = ScarpReporter;
`

func (p *jsonReportParser) abs(rel string) string {
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel)
	}
	return filepath.Join(p.dir, filepath.FromSlash(rel))
}

func liveStatus(s string) string {
	switch s {
	case "✓", "passed":
		return "passed"
	case "×", "failed":
		return "failed"
	}
	return "skipped"
}

func (p *jsonReportParser) line(l string) (string, []TestCaseResult) {
	if rest, ok := strings.CutPrefix(l, jestLivePrefix); ok {
		var ev struct {
			File      string   `json:"file"`
			Ancestors []string `json:"ancestors"`
			Title     string   `json:"title"`
			Status    string   `json:"status"`
			Duration  float64  `json:"duration"`
		}
		if json.Unmarshal([]byte(rest), &ev) != nil || ev.File == "" {
			return "", nil
		}
		file := p.abs(ev.File)
		return "", []TestCaseResult{{
			ID: jsTestID(file, ev.Ancestors, ev.Title), Name: ev.Title,
			Suite: strings.Join(ev.Ancestors, jsSuiteSep), FilePath: file,
			Status: liveStatus(ev.Status), DurationMs: int64(ev.Duration),
		}}
	}
	m := vitestLineRe.FindStringSubmatch(l)
	if m == nil {
		return l, nil
	}
	parts := strings.Split(m[2], jsSuiteSep)
	if len(parts) < 2 {
		return l, nil
	}
	file := p.abs(parts[0])
	if !isFile(file) {
		return l, nil
	}
	suites, title := parts[1:len(parts)-1], parts[len(parts)-1]
	tc := TestCaseResult{
		ID: jsTestID(file, suites, title), Name: title, Suite: strings.Join(suites, jsSuiteSep),
		FilePath: file, Status: liveStatus(m[1]),
	}
	if m[3] != "" {
		tc.DurationMs, _ = strconv.ParseInt(m[3], 10, 64)
	}
	return l, []TestCaseResult{tc}
}

func (p *jsonReportParser) finish(string, error) []TestCaseResult {
	data, err := os.ReadFile(p.file)
	if err != nil || len(data) == 0 {
		return nil
	}
	return parseJSONReport(data)
}

// parseJSONReport reads the report format vitest's json reporter and jest --json share.
func parseJSONReport(data []byte) []TestCaseResult {
	var rep struct {
		TestResults []struct {
			Name             string `json:"name"`
			Status           string `json:"status"`
			Message          string `json:"message"`
			AssertionResults []struct {
				AncestorTitles  []string `json:"ancestorTitles"`
				Title           string   `json:"title"`
				Status          string   `json:"status"`
				Duration        *float64 `json:"duration"`
				FailureMessages []string `json:"failureMessages"`
			} `json:"assertionResults"`
		} `json:"testResults"`
	}
	if json.Unmarshal(data, &rep) != nil {
		return nil
	}
	var out []TestCaseResult
	for _, f := range rep.TestResults {
		file := filepath.Clean(f.Name)
		if len(f.AssertionResults) == 0 && f.Status == "failed" {
			// The file itself failed (syntax error, failing import): no test ran.
			out = append(out, TestCaseResult{ID: file, Name: filepath.Base(file), FilePath: file, Status: "failed", Output: f.Message})
			continue
		}
		for _, a := range f.AssertionResults {
			status := "passed"
			switch a.Status {
			case "passed":
			case "failed":
				status = "failed"
			default: // pending, skipped, todo, disabled
				status = "skipped"
			}
			tc := TestCaseResult{
				ID:       jsTestID(file, a.AncestorTitles, a.Title),
				Name:     a.Title,
				Suite:    strings.Join(a.AncestorTitles, jsSuiteSep),
				FilePath: file,
				Status:   status,
				Output:   strings.Join(a.FailureMessages, "\n"),
			}
			if a.Duration != nil {
				tc.DurationMs = int64(*a.Duration)
			}
			out = append(out, tc)
		}
	}
	return out
}

// ---------- cargo test ----------

var (
	cargoRunningRe = regexp.MustCompile(`^\s*Running (?:unittests )?(\S+)`)
	cargoDocRe     = regexp.MustCompile(`^\s*Doc-tests `)
	cargoResultRe  = regexp.MustCompile(`^test (\S+) \.\.\. (ok|FAILED|ignored)`)
	cargoStdoutRe  = regexp.MustCompile(`^---- (\S+) stdout ----$`)
)

type cargoParser struct {
	crateDir string
	target   string
	cases    map[string]*TestCaseResult
	capture  *TestCaseResult
}

func newCargoParser(crateDir string) *cargoParser {
	return &cargoParser{crateDir: crateDir, cases: map[string]*TestCaseResult{}}
}

// cargoTargetOf maps the source path cargo prints in "Running unittests src/lib.rs (…)" to the
// target name rustTarget uses.
func cargoTargetOf(src string) string {
	src = filepath.ToSlash(src)
	switch {
	case src == "src/lib.rs":
		return "lib"
	case src == "src/main.rs":
		return "bin"
	case strings.HasPrefix(src, "src/bin/"):
		name := strings.TrimSuffix(strings.TrimPrefix(src, "src/bin/"), ".rs")
		return "bin:" + strings.TrimSuffix(name, "/main")
	case strings.HasPrefix(src, "tests/"):
		name := strings.TrimSuffix(strings.TrimPrefix(src, "tests/"), ".rs")
		return "test:" + strings.TrimSuffix(name, "/main")
	}
	return "other:" + src
}

func (p *cargoParser) line(l string) (string, []TestCaseResult) {
	if m := cargoRunningRe.FindStringSubmatch(l); m != nil {
		p.target = cargoTargetOf(m[1])
		p.capture = nil
		return l, nil
	}
	if cargoDocRe.MatchString(l) {
		p.target = "doc"
		p.capture = nil
		return l, nil
	}
	if m := cargoStdoutRe.FindStringSubmatch(l); m != nil {
		p.capture = p.cases[rustTestID(p.crateDir, p.target, m[1])]
		return l, nil
	}
	if p.capture != nil {
		if l == "failures:" || strings.HasPrefix(l, "test result:") {
			p.capture = nil
		} else {
			p.capture.Output += l + "\n"
			return l, nil
		}
	}
	m := cargoResultRe.FindStringSubmatch(l)
	if m == nil || p.target == "doc" {
		return l, nil
	}
	id := rustTestID(p.crateDir, p.target, m[1])
	status := map[string]string{"ok": "passed", "FAILED": "failed", "ignored": "skipped"}[m[2]]
	name, suite := m[1], ""
	if i := strings.LastIndex(m[1], "::"); i >= 0 {
		name, suite = m[1][i+2:], m[1][:i]
	}
	tc := &TestCaseResult{ID: id, Name: name, Suite: suite, Status: status, Output: l + "\n"}
	p.cases[id] = tc
	return l, []TestCaseResult{*tc}
}

func (p *cargoParser) finish(string, error) []TestCaseResult {
	var out []TestCaseResult
	for _, tc := range p.cases {
		if tc.Status == "failed" {
			out = append(out, *tc)
		}
	}
	return out
}

// ---------- exit code only (custom commands, node --test) ----------

// exitParser reports one result for the whole command (or one per file it ran): the runner gives
// no per-test results Scarp can read.
type exitParser struct {
	project TestProject
	files   []string
}

func (p *exitParser) line(l string) (string, []TestCaseResult) { return l, nil }

func (p *exitParser) finish(raw string, exitErr error) []TestCaseResult {
	status := "passed"
	if exitErr != nil {
		status = "failed"
	}
	if len(p.files) == 0 {
		return []TestCaseResult{{ID: p.project.ID, Name: p.project.Name, FilePath: p.project.Dir, Status: status, Output: raw}}
	}
	out := make([]TestCaseResult, 0, len(p.files))
	for _, f := range p.files {
		out = append(out, TestCaseResult{ID: f, Name: filepath.Base(f), FilePath: f, Status: status, Output: raw})
	}
	return out
}
